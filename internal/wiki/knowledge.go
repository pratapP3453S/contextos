package wiki

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/pratapP3453S/contextos/internal/store"
)

// WorkspaceEntry captures a detected workspace inside a repo or monorepo.
type WorkspaceEntry struct {
	Path       string   `json:"path"`
	Frameworks []string `json:"frameworks,omitempty"`
}

// ModuleKnowledge summarizes one logical module/feature deterministically.
type ModuleKnowledge struct {
	Name        string   `json:"name"`
	Slug        string   `json:"slug"`
	Description string   `json:"description,omitempty"`
	FileCount   int      `json:"file_count"`
	KeyFiles    []string `json:"key_files,omitempty"`
	Roles       []string `json:"roles,omitempty"`
	TopSymbols  []string `json:"top_symbols,omitempty"`
	DependsOn   []string `json:"depends_on,omitempty"`
	UsedBy      []string `json:"used_by,omitempty"`
	Docs        []string `json:"docs,omitempty"`
}

// FlowEdge captures a cross-module dependency link for terminal diagrams.
type FlowEdge struct {
	From  string `json:"from"`
	To    string `json:"to"`
	Count int    `json:"count"`
}

// ProjectKnowledge is the compact, zero-token project manager knowledge base
// stored at .cos/wiki/knowledge.json and refreshed on init, sync, and commit.
type ProjectKnowledge struct {
	Version     string            `json:"version"`
	Name        string            `json:"name"`
	Summary     string            `json:"summary,omitempty"`
	Patterns    []string          `json:"patterns,omitempty"`
	Frameworks  []string          `json:"frameworks,omitempty"`
	Workspaces  []WorkspaceEntry  `json:"workspaces,omitempty"`
	Entrypoints []string          `json:"entrypoints,omitempty"`
	Scripts     map[string]string `json:"scripts,omitempty"`
	TotalFiles  int               `json:"total_files"`
	Modules     []ModuleKnowledge `json:"modules,omitempty"`
	FlowEdges   []FlowEdge        `json:"flow_edges,omitempty"`
	UpdatedAt   int64             `json:"updated_at"`
}

// LoadKnowledge reads .cos/wiki/knowledge.json (returns zero struct if missing).
func LoadKnowledge(repoRoot string) (ProjectKnowledge, bool) {
	var pk ProjectKnowledge
	data, err := os.ReadFile(filepath.Join(repoRoot, ".cos", "wiki", "knowledge.json"))
	if err != nil {
		return pk, false
	}
	if err := json.Unmarshal(data, &pk); err != nil {
		return pk, false
	}
	return pk, pk.Name != "" || len(pk.Modules) > 0
}

func buildAndWriteKnowledge(
	repoRoot string,
	sm sitemapSnapshot,
	gd store.GraphData,
	fileByID map[int64]store.GraphFile,
	modFiles map[string][]store.GraphFile,
	symsByFile map[int64][]store.GraphSymbol,
	modDeps map[string]map[string]int,
	notes []store.MemoryNote,
) (bool, error) {
	usedBy := map[string]map[string]int{}
	var edges []FlowEdge
	for from, targets := range modDeps {
		for to, count := range targets {
			edges = append(edges, FlowEdge{From: from, To: to, Count: count})
			if usedBy[to] == nil {
				usedBy[to] = map[string]int{}
			}
			usedBy[to][from] += count
		}
	}
	sort.Slice(edges, func(i, j int) bool {
		if edges[i].Count != edges[j].Count {
			return edges[i].Count > edges[j].Count
		}
		if edges[i].From != edges[j].From {
			return edges[i].From < edges[j].From
		}
		return edges[i].To < edges[j].To
	})
	if len(edges) > 24 {
		edges = edges[:24]
	}

	modNames := make([]string, 0, len(modFiles))
	for m := range modFiles {
		modNames = append(modNames, m)
	}
	sort.Strings(modNames)

	modules := make([]ModuleKnowledge, 0, len(modNames))
	var entrypoints []string
	for _, m := range modNames {
		files := modFiles[m]
		// Prioritize production entry/controller/service/domain files ahead of tests & __qa__.
		sort.Slice(files, func(i, j int) bool {
			ri, rj := knowledgeFileRank(files[i].Path), knowledgeFileRank(files[j].Path)
			if ri != rj {
				return ri < rj
			}
			return files[i].Path < files[j].Path
		})

		roleSet := map[string]bool{}
		var keyFiles []string
		var topSyms []string
		seenSym := map[string]bool{}
		hasProdFiles := false
		for _, f := range files {
			if !isTestOrQAFile(f.Path) {
				hasProdFiles = true
				break
			}
		}
		for _, f := range files {
			isTest := isTestOrQAFile(f.Path)
			if isEntrypoint(f.Path) && len(entrypoints) < 8 {
				entrypoints = append(entrypoints, f.Path)
			}
			if len(keyFiles) < 6 && (!hasProdFiles || !isTest) {
				keyFiles = append(keyFiles, f.Path)
			}
			roleSet[dirRole(sm.RoleMap, f.Path)] = true
			if hasProdFiles && isTest {
				continue
			}
			for _, s := range symsByFile[f.ID] {
				if s.Kind == "function" || s.Kind == "method" || s.Kind == "class" || s.Kind == "struct" || s.Kind == "interface" {
					if !seenSym[s.QualifiedName] && len(topSyms) < 8 {
						seenSym[s.QualifiedName] = true
						topSyms = append(topSyms, s.QualifiedName)
					}
				}
			}
		}

		var docs []string
		seenDocBase := map[string]bool{}
		ml := strings.ToLower(m)
		for _, n := range notes {
			// Skip generated .cos/wiki/ notes (e.g. module summaries) so saving a summary never invalidates its own hash.
			if strings.HasPrefix(strings.ToLower(n.FilePath), ".cos/wiki/") {
				continue
			}
			if n.NoteKind == "wiki_doc" && ml != "." && strings.Contains(strings.ToLower(n.TargetPath), ml) {
				base := baseWikiFilePath(n.FilePath)
				if seenDocBase[base] {
					continue
				}
				seenDocBase[base] = true
				docs = append(docs, base)
			} else if n.TargetPath != "" && strings.HasPrefix(strings.ToLower(n.TargetPath), ml) && n.NoteKind != "qa_note" {
				docs = append(docs, n.Title)
			}
			if len(docs) >= 5 {
				break
			}
		}

		modules = append(modules, ModuleKnowledge{
			Name:        m,
			Slug:        safeSlug(m),
			Description: extractModuleDescription(repoRoot, m),
			FileCount:   len(files),
			KeyFiles:    keyFiles,
			Roles:       sortedBoolKeys(roleSet),
			TopSymbols:  topSyms,
			DependsOn:   topMapKeys(modDeps[m], 6),
			UsedBy:      topMapKeys(usedBy[m], 6),
			Docs:        docs,
		})
	}

	ws := make([]WorkspaceEntry, 0, len(sm.Workspaces))
	for _, w := range sm.Workspaces {
		ws = append(ws, WorkspaceEntry{Path: w.Path, Frameworks: w.Frameworks})
	}

	pk := ProjectKnowledge{
		Version:     "1",
		Name:        filepath.Base(repoRoot),
		Summary:     extractProjectSummary(repoRoot),
		Patterns:    sm.Patterns,
		Frameworks:  sm.Frameworks,
		Workspaces:  ws,
		Entrypoints: entrypoints,
		Scripts:     extractProjectScripts(repoRoot),
		TotalFiles:  len(gd.Files),
		Modules:     modules,
		FlowEdges:   edges,
	}

	// Marshal without timestamp first so SHA-256 skip avoids noisy rewrites.
	data, err := json.MarshalIndent(pk, "", "  ")
	if err != nil {
		return false, err
	}
	_ = fileByID
	return writeIfChanged(filepath.Join(repoRoot, ".cos", "wiki", "knowledge.json"), string(data)+"\n")
}

func isTestOrQAFile(relPath string) bool {
	l := strings.ToLower(filepath.ToSlash(relPath))
	if strings.Contains(l, "/__qa__/") || strings.Contains(l, "/__tests__/") ||
		strings.Contains(l, "/test/") || strings.Contains(l, "/tests/") ||
		strings.HasPrefix(l, "test/") || strings.HasPrefix(l, "tests/") {
		return true
	}
	base := filepath.Base(l)
	return strings.HasSuffix(base, ".spec.ts") || strings.HasSuffix(base, ".spec.js") ||
		strings.HasSuffix(base, ".test.ts") || strings.HasSuffix(base, ".test.js") ||
		strings.HasSuffix(base, ".spec.tsx") || strings.HasSuffix(base, ".test.tsx") ||
		strings.HasSuffix(base, "_test.go") || strings.HasPrefix(base, "test_") ||
		strings.HasSuffix(base, "test.java") || strings.HasSuffix(base, "tests.cs")
}

func knowledgeFileRank(relPath string) int {
	if isTestOrQAFile(relPath) {
		return 9
	}
	l := strings.ToLower(filepath.ToSlash(relPath))
	switch {
	case isEntrypoint(relPath):
		return 0
	case strings.Contains(l, "controller") || strings.Contains(l, "route") || strings.Contains(l, "/api/"):
		return 1
	case strings.Contains(l, "service") || strings.Contains(l, "use-case") || strings.Contains(l, "usecase"):
		return 2
	case strings.Contains(l, ".module.") || strings.Contains(l, "/domain/"):
		return 3
	case strings.Contains(l, "dto") || strings.Contains(l, "entity") || strings.Contains(l, "schema"):
		return 4
	default:
		return 5
	}
}

func isEntrypoint(relPath string) bool {
	base := strings.ToLower(filepath.Base(relPath))
	switch base {
	case "main.go", "main.ts", "main.js", "main.py", "manage.py", "main.rs", "program.cs", "app.module.ts", "server.ts", "server.js", "index.ts", "index.js":
		return strings.Count(relPath, "/") <= 2
	}
	return false
}

func isBoilerplateLine(t string) bool {
	l := strings.ToLower(strings.TrimSpace(t))
	if l == "" {
		return true
	}
	if strings.HasPrefix(l, "#") || strings.HasPrefix(l, "![") || strings.HasPrefix(l, "---") ||
		strings.HasPrefix(l, "```") || strings.HasPrefix(l, "<") || strings.HasPrefix(l, "|") {
		return true
	}
	for _, skip := range []string{
		"read this file first", "read this first", "table of contents",
		"auto-generated", "generated by", "see also", "quick navigation",
	} {
		if strings.Contains(l, skip) {
			return true
		}
	}
	return false
}

func firstMeaningfulParagraph(data []byte) string {
	var para []string
	for _, ln := range strings.Split(string(data), "\n") {
		t := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(ln), "> "))
		if t == "" {
			if len(para) > 0 {
				break
			}
			continue
		}
		if isBoilerplateLine(t) || strings.HasPrefix(t, "- ") || strings.HasPrefix(t, "* ") {
			if len(para) > 0 {
				break
			}
			continue
		}
		para = append(para, t)
		if len(strings.Join(para, " ")) > 240 {
			break
		}
	}
	if len(para) == 0 {
		return ""
	}
	s := strings.Join(para, " ")
	if len(s) > 280 {
		s = s[:277] + "…"
	}
	return s
}

func extractModuleDescription(repoRoot, modName string) string {
	base := strings.ToLower(filepath.Base(filepath.FromSlash(modName)))
	candidates := []string{
		filepath.Join(repoRoot, "context", "modules", base+".md"),
		filepath.Join(repoRoot, modName, "README.md"),
	}
	for _, p := range candidates {
		if data, err := os.ReadFile(p); err == nil {
			if desc := firstMeaningfulParagraph(data); desc != "" {
				return desc
			}
		}
	}
	return ""
}

func extractProjectSummary(repoRoot string) string {
	// 1. Check README.md / context/README.md first meaningful non-boilerplate paragraph.
	for _, rel := range []string{"README.md", filepath.Join("context", "README.md")} {
		data, err := os.ReadFile(filepath.Join(repoRoot, rel))
		if err != nil {
			continue
		}
		if s := firstMeaningfulParagraph(data); s != "" {
			return s
		}
	}
	// 2. Fallback to package.json description.
	if raw, err := os.ReadFile(filepath.Join(repoRoot, "package.json")); err == nil {
		var pkg struct {
			Description string `json:"description"`
		}
		if json.Unmarshal(raw, &pkg) == nil && strings.TrimSpace(pkg.Description) != "" {
			return strings.TrimSpace(pkg.Description)
		}
	}
	return ""
}

func extractProjectScripts(repoRoot string) map[string]string {
	out := map[string]string{}
	if raw, err := os.ReadFile(filepath.Join(repoRoot, "package.json")); err == nil {
		var pkg struct {
			Scripts map[string]string `json:"scripts"`
		}
		if json.Unmarshal(raw, &pkg) == nil {
			keys := make([]string, 0, len(pkg.Scripts))
			for k := range pkg.Scripts {
				keys = append(keys, k)
			}
			sort.Strings(keys)
			for _, k := range keys {
				if len(out) >= 10 {
					break
				}
				out[k] = pkg.Scripts[k]
			}
		}
	}
	if len(out) == 0 {
		if _, err := os.Stat(filepath.Join(repoRoot, "go.mod")); err == nil {
			out["build"] = "go build ./..."
			out["test"] = "go test ./..."
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func sortedBoolKeys(m map[string]bool) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		if k != "" {
			keys = append(keys, k)
		}
	}
	sort.Strings(keys)
	return keys
}

func topMapKeys(m map[string]int, max int) []string {
	if len(m) == 0 {
		return nil
	}
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool {
		if m[keys[i]] != m[keys[j]] {
			return m[keys[i]] > m[keys[j]]
		}
		return keys[i] < keys[j]
	})
	if len(keys) > max {
		keys = keys[:max]
	}
	return keys
}

var nonAlnumRe = regexp.MustCompile(`[^a-z0-9]+`)

// SaveQANote stores a compact, provider-agnostic AI-answered general Q&A inside
// .cos/memory/qa/<slug>.md and indexes it into memory_notes + memory_fts so
// future offline questions reuse it at 0 tokens — even if the original AI
// provider changes pricing or is discontinued. Never overwrites existing ADRs.
func SaveQANote(ctx context.Context, db *store.DB, repoRoot, question, answer, targetModule string, provider ...string) error {
	q := strings.TrimSpace(question)
	a := strings.TrimSpace(answer)
	if len(q) < 6 || len(a) < 20 {
		return nil
	}
	// Cap stored answer body cleanly so Q&A memory never bloats.
	if len(a) > 1200 {
		a = a[:1197] + "…"
	}
	slug := strings.Trim(nonAlnumRe.ReplaceAllString(strings.ToLower(q), "-"), "-")
	if len(slug) > 48 {
		slug = strings.Trim(slug[:48], "-")
	}
	if slug == "" {
		return nil
	}
	qaDir := filepath.Join(repoRoot, ".cos", "memory", "qa")
	if err := os.MkdirAll(qaDir, 0o755); err != nil {
		return err
	}
	src := "unknown"
	if len(provider) > 0 && strings.TrimSpace(provider[0]) != "" {
		src = strings.TrimSpace(provider[0])
	}
	relPath := filepath.ToSlash(filepath.Join(".cos", "memory", "qa", slug+".md"))
	content := fmt.Sprintf("<!-- cos:qa saved=%s provider=%s -->\n# %s\n\n%s\n",
		time.Now().UTC().Format("2006-01-02"), src, q, a)
	if _, err := writeIfChanged(filepath.Join(repoRoot, filepath.FromSlash(relPath)), content); err != nil {
		return err
	}
	if db == nil {
		return nil
	}
	now := time.Now().UnixMilli()
	_, err := db.UpsertMemoryNote(ctx, store.MemoryNote{
		NoteKind:   "qa_note",
		Title:      q,
		Body:       a,
		FilePath:   relPath,
		TargetPath: targetModule,
		Source:     "ai_learned",
		Status:     "active",
		CreatedAt:  now,
		UpdatedAt:  now,
	})
	// Hard cap so .cos/memory/qa/ never grows unbounded (max 100 notes x <= 1.2KB ~ 120KB).
	pruneOldQANotes(qaDir, MaxQANotes)
	return err
}

// MaxQANotes bounds saved Q&A memory so total repo size stays tiny forever.
const MaxQANotes = 100

func pruneOldQANotes(qaDir string, max int) {
	entries, err := os.ReadDir(qaDir)
	if err != nil || len(entries) <= max {
		return
	}
	type item struct {
		path string
		mod  time.Time
	}
	var items []item
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".md") {
			continue
		}
		info, err := e.Info()
		if err != nil {
			continue
		}
		items = append(items, item{path: filepath.Join(qaDir, e.Name()), mod: info.ModTime()})
	}
	if len(items) <= max {
		return
	}
	sort.Slice(items, func(i, j int) bool { return items[i].mod.Before(items[j].mod) })
	for i := 0; i < len(items)-max; i++ {
		_ = os.Remove(items[i].path)
	}
}

// FindQANote matches a local question against saved .cos/memory/qa/ notes using
// normalized word overlap (no LLM calls, no network).
func FindQANote(repoRoot, query string) (title, body string, ok bool) {
	qaDir := filepath.Join(repoRoot, ".cos", "memory", "qa")
	entries, err := os.ReadDir(qaDir)
	if err != nil {
		return "", "", false
	}
	qTokens := qaWords(query)
	if len(qTokens) == 0 {
		return "", "", false
	}
	bestScore := 0.0
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".md") {
			continue
		}
		raw, err := os.ReadFile(filepath.Join(qaDir, e.Name()))
		if err != nil {
			continue
		}
		text := strings.TrimSpace(string(raw))
		if strings.HasPrefix(text, "<!--") {
			if nl := strings.IndexByte(text, '\n'); nl >= 0 {
				text = strings.TrimSpace(text[nl+1:])
			}
		}
		parts := strings.SplitN(text, "\n\n", 2)
		if len(parts) < 2 {
			continue
		}
		t := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(parts[0]), "#"))
		b := strings.TrimSpace(parts[1])
		if t == "" || b == "" {
			continue
		}
		tTokens := qaWords(t)
		if len(tTokens) == 0 {
			continue
		}
		hits := 0
		for w := range qTokens {
			if tTokens[w] {
				hits++
			}
		}
		score := float64(hits) / float64(len(qTokens))
		if len(tTokens) > len(qTokens) {
			score = float64(hits) / float64(len(tTokens))
		}
		if hits >= 2 && score >= 0.6 && score > bestScore {
			bestScore = score
			title = t
			body = b
		}
	}
	return title, body, bestScore >= 0.6
}

var qaStop = map[string]bool{
	"the": true, "a": true, "an": true, "is": true, "are": true, "this": true, "that": true,
	"of": true, "in": true, "to": true, "for": true, "and": true, "or": true, "me": true, "please": true,
}

func qaWords(s string) map[string]bool {
	out := map[string]bool{}
	cleaned := nonAlnumRe.ReplaceAllString(strings.ToLower(s), " ")
	for _, w := range strings.Fields(cleaned) {
		if len(w) <= 1 || qaStop[w] {
			continue
		}
		out[w] = true
	}
	return out
}
