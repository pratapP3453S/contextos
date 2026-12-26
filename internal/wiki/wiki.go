// Package wiki imports existing human LLM-wiki docs (e.g. context/) into
// memory_fts without modifying them, and deterministically builds/updates
// compact .cos/wiki/ Markdown pages with ZERO AI tokens.
package wiki

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/pratapP3453S/contextos/internal/store"
)

// Stats summarizes one wiki import + generation pass.
type Stats struct {
	ImportedDocs int
	Generated    int
	Skipped      int
	Modules      int
}

// ImportContextDocs scans human-written Markdown inside context/ (if present)
// and indexes each doc into memory_notes + memory_fts (note_kind = "wiki_doc").
// Human files are NEVER modified or deleted.
func ImportContextDocs(ctx context.Context, db *store.DB, repoRoot string) (int, error) {
	ctxDir := filepath.Join(repoRoot, "context")
	fi, err := os.Stat(ctxDir)
	if err != nil || !fi.IsDir() {
		return 0, nil
	}
	count := 0
	err = filepath.WalkDir(ctxDir, func(path string, d fs.DirEntry, werr error) error {
		if werr != nil || d.IsDir() {
			return nil
		}
		if strings.ToLower(filepath.Ext(d.Name())) != ".md" {
			return nil
		}
		raw, rerr := os.ReadFile(path)
		if rerr != nil {
			return nil
		}
		rel, _ := filepath.Rel(repoRoot, path)
		rel = filepath.ToSlash(rel)
		body := strings.TrimSpace(string(raw))
		if body == "" {
			return nil
		}
		title := firstHeadingOrName(body, d.Name())
		// Cap indexed body at 16 KB so memory_fts stays fast and clean.
		if len(body) > 16*1024 {
			body = body[:16*1024] + "\n... [trimmed]"
		}
		target := inferWikiTarget(rel)
		now := time.Now().UnixMilli()
		_, uerr := db.UpsertMemoryNote(ctx, store.MemoryNote{
			NoteKind:   "wiki_doc",
			Title:      title,
			Body:       body,
			FilePath:   rel,
			TargetPath: target,
			Source:     "human",
			Status:     "active",
			CreatedAt:  now,
			UpdatedAt:  now,
		})
		if uerr != nil {
			return uerr
		}
		count++
		return nil
	})
	return count, err
}

type sitemapSnapshot struct {
	Patterns   []string `json:"patterns"`
	Frameworks []string `json:"frameworks"`
	Workspaces []struct {
		Path       string   `json:"path"`
		Frameworks []string `json:"frameworks"`
	} `json:"workspaces"`
	RoleMap map[string]string `json:"role_map"`
}

// SyncWiki deterministically generates and incrementally updates .cos/wiki/
// Markdown pages from SQLite files, symbols, edges, commits, and memory notes.
// Zero LLM tokens are consumed; unchanged pages are skipped via SHA-256.
func SyncWiki(ctx context.Context, db *store.DB, repoRoot, branchID string) (Stats, error) {
	var stats Stats
	imported, err := ImportContextDocs(ctx, db, repoRoot)
	if err != nil {
		return stats, err
	}
	stats.ImportedDocs = imported

	wikiDir := filepath.Join(repoRoot, ".cos", "wiki")
	modDir := filepath.Join(wikiDir, "modules")
	if err := os.MkdirAll(modDir, 0o755); err != nil {
		return stats, err
	}

	sm := loadSitemap(repoRoot)
	gd, err := db.LoadBranchGraph(ctx, branchID)
	if err != nil {
		return stats, err
	}
	notes, _ := db.ListMemoryNotes(ctx, 200)

	// Group files by logical module.
	fileByID := map[int64]store.GraphFile{}
	modFiles := map[string][]store.GraphFile{}
	for _, f := range gd.Files {
		fileByID[f.ID] = f
		m := moduleKey(f.Path)
		modFiles[m] = append(modFiles[m], f)
	}
	symsByFile := map[int64][]store.GraphSymbol{}
	for _, s := range gd.Symbols {
		symsByFile[s.FileID] = append(symsByFile[s.FileID], s)
	}
	// Module-to-module import counts and file callers count.
	modDeps := map[string]map[string]int{}
	callersByFile := map[int64]int{}
	for _, e := range gd.Edges {
		if e.DstFileID > 0 && e.DstFileID != e.SrcFileID {
			callersByFile[e.DstFileID]++
		}
		if e.Kind == "imports" && e.SrcFileID > 0 && e.DstFileID > 0 {
			sf, ok1 := fileByID[e.SrcFileID]
			df, ok2 := fileByID[e.DstFileID]
			if ok1 && ok2 {
				smName, dmName := moduleKey(sf.Path), moduleKey(df.Path)
				if smName != dmName {
					if modDeps[smName] == nil {
						modDeps[smName] = map[string]int{}
					}
					modDeps[smName][dmName]++
				}
			}
		}
	}

	modNames := make([]string, 0, len(modFiles))
	for m := range modFiles {
		modNames = append(modNames, m)
	}
	sort.Strings(modNames)
	stats.Modules = len(modNames)

	// Check if human context/README.md exists so router links to it!
	hasHumanContext := false
	if _, serr := os.Stat(filepath.Join(repoRoot, "context", "README.md")); serr == nil {
		hasHumanContext = true
	}

	writePage := func(path, content string) error {
		changed, werr := writeIfChanged(path, content)
		if werr != nil {
			return werr
		}
		if changed {
			stats.Generated++
		} else {
			stats.Skipped++
		}
		return nil
	}

	// 1. Module pages.
	keepMods := map[string]bool{}
	for _, m := range modNames {
		files := modFiles[m]
		sort.Slice(files, func(i, j int) bool { return files[i].Path < files[j].Path })
		slug := safeSlug(m)
		keepMods[slug+".md"] = true

		var sb strings.Builder
		sb.WriteString("<!-- cos:generated -->\n")
		fmt.Fprintf(&sb, "# Module: `%s`\n\n", m)
		sb.WriteString("## Files & Roles\n")
		for _, f := range files {
			role := dirRole(sm.RoleMap, f.Path)
			callers := callersByFile[f.ID]
			fmt.Fprintf(&sb, "- `%s` (%s · %d caller(s))\n", f.Path, role, callers)
		}

		// Top exported/key symbols (capped to keep wiki pages compact!).
		var sigLines []string
		for _, f := range files {
			for _, s := range symsByFile[f.ID] {
				if s.Kind == "function" || s.Kind == "method" || s.Kind == "class" || s.Kind == "struct" || s.Kind == "interface" {
					sigLines = append(sigLines, fmt.Sprintf("- `%s` (%s · `%s`)", s.QualifiedName, s.Kind, f.Path))
				}
			}
		}
		if len(sigLines) > 30 {
			sigLines = append(sigLines[:30], fmt.Sprintf("- ... (+%d more)", len(sigLines)-30))
		}
		if len(sigLines) > 0 {
			sb.WriteString("\n## Key Symbols\n")
			sb.WriteString(strings.Join(sigLines, "\n") + "\n")
		}

		if deps := modDeps[m]; len(deps) > 0 {
			sb.WriteString("\n## Depends On\n")
			depNames := sortedKeys(deps)
			for _, d := range depNames {
				fmt.Fprintf(&sb, "- `%s` (%d import(s))\n", d, deps[d])
			}
		}

		// Related intent notes / ADRs / human context docs.
		var relNotes []string
		ml := strings.ToLower(m)
		for _, n := range notes {
			if n.NoteKind == "wiki_doc" && strings.Contains(strings.ToLower(n.TargetPath), ml) {
				relNotes = append(relNotes, fmt.Sprintf("- [%s](../../%s) (human doc)", n.Title, n.FilePath))
			} else if n.TargetPath != "" && strings.HasPrefix(strings.ToLower(n.TargetPath), ml) {
				relNotes = append(relNotes, fmt.Sprintf("- **%s** (%s)", n.Title, n.NoteKind))
			}
			if len(relNotes) >= 8 {
				break
			}
		}
		if len(relNotes) > 0 {
			sb.WriteString("\n## Decisions & Context\n")
			sb.WriteString(strings.Join(relNotes, "\n") + "\n")
		}

		if err := writePage(filepath.Join(modDir, slug+".md"), sb.String()); err != nil {
			return stats, err
		}
	}

	// Remove stale generated module pages.
	if entries, rerr := os.ReadDir(modDir); rerr == nil {
		for _, e := range entries {
			if !e.IsDir() && strings.HasSuffix(e.Name(), ".md") && !keepMods[e.Name()] {
				_ = os.Remove(filepath.Join(modDir, e.Name()))
			}
		}
	}

	// 2. file-map.md grouped by role.
	byRole := map[string][]string{}
	for _, f := range gd.Files {
		role := dirRole(sm.RoleMap, f.Path)
		byRole[role] = append(byRole[role], f.Path)
	}
	var fm strings.Builder
	fm.WriteString("<!-- cos:generated -->\n# File Map (By Responsibility)\n\n")
	roles := make([]string, 0, len(byRole))
	for r := range byRole {
		roles = append(roles, r)
	}
	sort.Strings(roles)
	for _, r := range roles {
		paths := byRole[r]
		sort.Strings(paths)
		fmt.Fprintf(&fm, "## %s (%d)\n", r, len(paths))
		for i, p := range paths {
			if i >= 40 {
				fmt.Fprintf(&fm, "- ... (+%d more)\n", len(paths)-40)
				break
			}
			fmt.Fprintf(&fm, "- `%s`\n", p)
		}
		fm.WriteString("\n")
	}
	if err := writePage(filepath.Join(wikiDir, "file-map.md"), fm.String()); err != nil {
		return stats, err
	}

	// 3. dependencies.md
	var dep strings.Builder
	dep.WriteString("<!-- cos:generated -->\n# Module Dependencies\n\n")
	if len(modDeps) == 0 {
		dep.WriteString("(no cross-module imports resolved yet)\n")
	} else {
		srcs := make([]string, 0, len(modDeps))
		for s := range modDeps {
			srcs = append(srcs, s)
		}
		sort.Strings(srcs)
		dep.WriteString("| Module | Imports | Count |\n| :--- | :--- | ---: |\n")
		for _, s := range srcs {
			for _, d := range sortedKeys(modDeps[s]) {
				fmt.Fprintf(&dep, "| `%s` | `%s` | %d |\n", s, d, modDeps[s][d])
			}
		}
	}
	if err := writePage(filepath.Join(wikiDir, "dependencies.md"), dep.String()); err != nil {
		return stats, err
	}

	// 4. README.md — compact LLM Wiki bootstrap & quick router.
	var rd strings.Builder
	rd.WriteString("<!-- cos:generated -->\n# ContextOS Wiki Router (Auto-Synced)\n\n")
	rd.WriteString("> Read this first, then load ONLY the module page needed for your task.\n\n")
	if hasHumanContext {
		rd.WriteString("**Authoritative human wiki found:** [context/README.md](../../context/README.md) (indexed into `.cos` FTS5, never modified).\n\n")
	}
	if len(sm.Patterns) > 0 {
		fmt.Fprintf(&rd, "- **Architecture:** %s\n", strings.Join(sm.Patterns, ", "))
	}
	if len(sm.Frameworks) > 0 {
		fmt.Fprintf(&rd, "- **Frameworks:** %s\n", strings.Join(sm.Frameworks, ", "))
	}
	if len(sm.Workspaces) > 1 {
		rd.WriteString("- **Workspaces:** ")
		parts := make([]string, 0, len(sm.Workspaces))
		for _, ws := range sm.Workspaces {
			if len(ws.Frameworks) > 0 {
				parts = append(parts, fmt.Sprintf("`%s` (%s)", ws.Path, strings.Join(ws.Frameworks, ", ")))
			} else {
				parts = append(parts, fmt.Sprintf("`%s`", ws.Path))
			}
		}
		rd.WriteString(strings.Join(parts, " · ") + "\n")
	}
	rd.WriteString("\n## Quick Route\n")
	rd.WriteString("| Task | Read |\n| :--- | :--- |\n")
	rd.WriteString("| Find where something lives | [file-map.md](file-map.md) |\n")
	rd.WriteString("| Check module imports | [dependencies.md](dependencies.md) |\n")
	rd.WriteString("| Team decisions & commit \"why\" | `../memory/` (or `cos why <file>`) |\n")
	if hasHumanContext {
		rd.WriteString("| Domain/business rules | [context/README.md](../../context/README.md) |\n")
	}
	rd.WriteString("\n## Modules\n")
	for _, m := range modNames {
		slug := safeSlug(m)
		fmt.Fprintf(&rd, "- [%s](modules/%s.md) (%d file(s))\n", m, slug, len(modFiles[m]))
	}
	if err := writePage(filepath.Join(wikiDir, "README.md"), rd.String()); err != nil {
		return stats, err
	}
	// 5. knowledge.json — compact project manager graph & module card index (0 AI tokens).
	if changed, kerr := buildAndWriteKnowledge(repoRoot, sm, gd, fileByID, modFiles, symsByFile, modDeps, notes); kerr == nil {
		if changed {
			stats.Generated++
		} else {
			stats.Skipped++
		}
	}
	return stats, nil
}

func loadSitemap(repoRoot string) sitemapSnapshot {
	var sm sitemapSnapshot
	b, err := os.ReadFile(filepath.Join(repoRoot, ".cos", "sitemap.json"))
	if err != nil {
		return sm
	}
	_ = json.Unmarshal(b, &sm)
	return sm
}

// moduleKey groups a file path into a logical module/package name.
func moduleKey(relPath string) string {
	dir := "."
	if i := strings.LastIndex(relPath, "/"); i >= 0 {
		dir = relPath[:i]
	}
	parts := strings.Split(dir, "/")
	for i := 0; i < len(parts)-1; i++ {
		if parts[i] == "modules" || parts[i] == "features" || parts[i] == "internal" || parts[i] == "pkg" || parts[i] == "packages" || parts[i] == "apps" {
			return strings.Join(parts[:i+2], "/")
		}
	}
	if len(parts) > 2 {
		return strings.Join(parts[:2], "/")
	}
	return dir
}

func dirRole(roleMap map[string]string, relPath string) string {
	dir := "."
	if i := strings.LastIndex(relPath, "/"); i >= 0 {
		dir = relPath[:i]
	}
	if r, ok := roleMap[dir]; ok && r != "" {
		return r
	}
	return "module"
}

func safeSlug(s string) string {
	s = strings.ToLower(s)
	repl := strings.NewReplacer("/", "-", "\\", "-", " ", "-", ".", "root", ":", "-")
	out := strings.Trim(repl.Replace(s), "-")
	if out == "" {
		return "root"
	}
	return out
}

func firstHeadingOrName(body, filename string) string {
	for _, line := range strings.Split(body, "\n") {
		t := strings.TrimSpace(line)
		if strings.HasPrefix(t, "#") {
			return strings.TrimSpace(strings.TrimLeft(t, "#"))
		}
	}
	return strings.TrimSuffix(filename, filepath.Ext(filename))
}

func inferWikiTarget(rel string) string {
	base := strings.TrimSuffix(filepath.Base(rel), filepath.Ext(rel))
	if strings.EqualFold(base, "README") {
		return filepath.ToSlash(filepath.Dir(rel))
	}
	if strings.Contains(rel, "/modules/") {
		return base
	}
	return ""
}

func sortedKeys(m map[string]int) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

func writeIfChanged(path, content string) (bool, error) {
	sum := sha256.Sum256([]byte(content))
	newHash := hex.EncodeToString(sum[:])
	if old, err := os.ReadFile(path); err == nil {
		oldSum := sha256.Sum256(old)
		if hex.EncodeToString(oldSum[:]) == newHash {
			return false, nil
		}
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return false, err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".cos-wiki-*")
	if err != nil {
		return false, err
	}
	tmpName := tmp.Name()
	if _, err := tmp.WriteString(content); err != nil {
		tmp.Close()
		_ = os.Remove(tmpName)
		return false, err
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpName)
		return false, err
	}
	if err := os.Rename(tmpName, path); err != nil {
		_ = os.Remove(tmpName)
		return false, err
	}
	return true, nil
}
