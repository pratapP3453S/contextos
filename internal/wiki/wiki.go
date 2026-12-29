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
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/pratapP3453S/contextos/internal/store"
)

// Stats summarizes one wiki import + generation pass.
type Stats struct {
	ImportedDocs int
	Generated    int
	Skipped      int
	Modules      int
}

const (
	singleDocLimitBytes = 16 * 1024  // docs <= 16 KB stay as one memory_notes row
	contextChunkBytes   = 12 * 1024  // target max size per heading chunk for large docs
	maxContextDocBytes  = 256 * 1024 // hard read cap per doc to keep .cos lean like .git
)

// baseWikiFilePath strips an optional "#section" chunk suffix from a wiki_doc file_path.
func baseWikiFilePath(fp string) string {
	if i := strings.IndexByte(fp, '#'); i >= 0 {
		return fp[:i]
	}
	return fp
}

func sectionSlug(s string) string {
	var b strings.Builder
	prevDash := false
	for _, r := range strings.ToLower(s) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
			prevDash = false
		} else if !prevDash && b.Len() > 0 {
			b.WriteByte('-')
			prevDash = true
		}
	}
	return strings.Trim(b.String(), "-")
}

func docLinkLabel(n store.MemoryNote, base string) string {
	if strings.Contains(n.FilePath, "#") {
		return filepath.Base(base)
	}
	return n.Title
}

type docChunk struct {
	filePath string
	title    string
	body     string
}

func readFileBounded(path string, maxBytes int64) (string, bool, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", false, err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, maxBytes+1))
	if err != nil {
		return "", false, err
	}
	truncated := int64(len(data)) > maxBytes
	if truncated {
		data = data[:maxBytes]
		// Trim any trailing incomplete UTF-8 sequence before cutting on a line break.
		for len(data) > 0 && !utf8.Valid(data) {
			data = data[:len(data)-1]
		}
		if i := strings.LastIndex(string(data), "\n"); i > len(data)/2 {
			data = data[:i]
		}
	}
	return strings.ReplaceAll(string(data), "\r\n", "\n"), truncated, nil
}

// chunkContextDoc keeps docs <= 16 KB as a single row, and splits larger docs
// on # / ## headings (outside code fences) into bounded chunks keyed as rel#slug.
func chunkContextDoc(rel, fallbackName, body string, capped bool) []docChunk {
	docTitle := firstHeadingOrName(body, fallbackName)
	const capNote = "\n\n... [capped at 256 KB; open source file directly]"
	if len(body) <= singleDocLimitBytes {
		if capped {
			body += capNote
		}
		return []docChunk{{filePath: rel, title: docTitle, body: body}}
	}

	type section struct {
		heading string
		text    string
	}
	var sections []section
	var curHeading string
	var curLines []string
	fence := ""
	flush := func() {
		t := strings.TrimSpace(strings.Join(curLines, "\n"))
		if t != "" {
			sections = append(sections, section{heading: curHeading, text: t})
		}
		curLines = nil
	}
	for _, line := range strings.Split(body, "\n") {
		trim := strings.TrimSpace(line)
		if strings.HasPrefix(trim, "```") || strings.HasPrefix(trim, "~~~") {
			marker := trim[:3]
			if fence == "" {
				fence = marker
			} else if fence == marker {
				fence = ""
			}
		} else if fence == "" && (strings.HasPrefix(line, "# ") || strings.HasPrefix(line, "## ")) {
			flush()
			curHeading = strings.TrimSpace(strings.TrimLeft(line, "#"))
		}
		curLines = append(curLines, line)
	}
	flush()

	var chunks []docChunk
	usedSlugs := map[string]int{}
	addChunk := func(heading, text string) {
		baseSlug := sectionSlug(heading)
		if baseSlug == "" {
			baseSlug = fmt.Sprintf("part-%d", len(chunks)+1)
		}
		slug := baseSlug
		if n := usedSlugs[baseSlug]; n > 0 {
			slug = fmt.Sprintf("%s-%d", baseSlug, n+1)
		}
		usedSlugs[baseSlug]++
		title := docTitle
		if heading != "" && !strings.EqualFold(heading, docTitle) {
			title = docTitle + " — " + heading
		}
		chunks = append(chunks, docChunk{
			filePath: rel + "#" + slug,
			title:    title,
			body:     text,
		})
	}
	splitOversized := func(heading, text string) {
		var buf strings.Builder
		part := 0
		emit := func() {
			s := strings.TrimSpace(buf.String())
			buf.Reset()
			if s == "" {
				return
			}
			part++
			h := heading
			if part > 1 {
				if h != "" {
					h = fmt.Sprintf("%s (part %d)", h, part)
				} else {
					h = fmt.Sprintf("part %d", part)
				}
			}
			addChunk(h, s)
		}
		for _, line := range strings.Split(text, "\n") {
			for len(line) > contextChunkBytes {
				if buf.Len() > 0 {
					emit()
				}
				cut := contextChunkBytes
				for cut > 0 && !utf8.RuneStart(line[cut]) {
					cut--
				}
				if cut == 0 {
					cut = len(line)
				}
				buf.WriteString(line[:cut])
				emit()
				line = line[cut:]
			}
			if buf.Len() > 0 && buf.Len()+1+len(line) > contextChunkBytes {
				emit()
			}
			if buf.Len() > 0 {
				buf.WriteByte('\n')
			}
			buf.WriteString(line)
		}
		emit()
	}

	var accHeading, accText string
	flushAcc := func() {
		if accText == "" {
			return
		}
		if len(accText) > contextChunkBytes {
			splitOversized(accHeading, accText)
		} else {
			addChunk(accHeading, accText)
		}
		accHeading, accText = "", ""
	}
	for _, sec := range sections {
		if accText == "" {
			accHeading, accText = sec.heading, sec.text
			continue
		}
		if len(accText)+2+len(sec.text) <= contextChunkBytes {
			accText += "\n\n" + sec.text
			continue
		}
		flushAcc()
		accHeading, accText = sec.heading, sec.text
	}
	flushAcc()
	if capped && len(chunks) > 0 {
		chunks[len(chunks)-1].body += capNote
	}
	return chunks
}

// ImportContextDocs scans human-written Markdown inside context/ (if present)
// and indexes each doc into memory_notes + memory_fts (note_kind = "wiki_doc").
// Large docs (>16 KB) are split into bounded heading chunks so content past 16 KB
// stays searchable without bloating memory or prompts. Unchanged docs are skipped
// and deleted docs/chunks are cleaned up. Human files are NEVER modified or deleted.
func ImportContextDocs(ctx context.Context, db *store.DB, repoRoot string) (int, error) {
	existingNotes, err := db.ListMemoryNotesByKind(ctx, "wiki_doc")
	if err != nil {
		return 0, err
	}
	existingByBase := map[string]map[string]store.MemoryNote{}
	for _, n := range existingNotes {
		base := baseWikiFilePath(n.FilePath)
		if existingByBase[base] == nil {
			existingByBase[base] = map[string]store.MemoryNote{}
		}
		existingByBase[base][n.FilePath] = n
	}

	ctxDir := filepath.Join(repoRoot, "context")
	fi, err := os.Stat(ctxDir)
	if err != nil || !fi.IsDir() {
		if os.IsNotExist(err) {
			for _, n := range existingNotes {
				_ = db.DeleteMemoryNote(ctx, n.ID)
			}
		}
		return 0, nil
	}

	seenDocs := map[string]bool{}
	docCount := 0
	err = filepath.WalkDir(ctxDir, func(path string, d fs.DirEntry, werr error) error {
		if werr != nil || d.IsDir() {
			return nil
		}
		if strings.ToLower(filepath.Ext(d.Name())) != ".md" {
			return nil
		}
		rel, _ := filepath.Rel(repoRoot, path)
		rel = filepath.ToSlash(rel)
		seenDocs[rel] = true

		raw, capped, rerr := readFileBounded(path, maxContextDocBytes)
		if rerr != nil {
			return nil
		}
		body := strings.TrimSpace(raw)
		if body == "" {
			for _, old := range existingByBase[rel] {
				if derr := db.DeleteMemoryNote(ctx, old.ID); derr != nil {
					return derr
				}
			}
			return nil
		}
		target := inferWikiTarget(rel)
		chunks := chunkContextDoc(rel, d.Name(), body, capped)
		oldChunks := existingByBase[rel]
		keep := make(map[string]bool, len(chunks))
		now := time.Now().UnixMilli()
		for _, ch := range chunks {
			keep[ch.filePath] = true
			if old, ok := oldChunks[ch.filePath]; ok &&
				old.Title == ch.title && old.Body == ch.body && old.TargetPath == target {
				continue
			}
			if _, uerr := db.UpsertMemoryNote(ctx, store.MemoryNote{
				NoteKind:   "wiki_doc",
				Title:      ch.title,
				Body:       ch.body,
				FilePath:   ch.filePath,
				TargetPath: target,
				Source:     "human",
				Status:     "active",
				CreatedAt:  now,
				UpdatedAt:  now,
			}); uerr != nil {
				return uerr
			}
		}
		for fp, old := range oldChunks {
			if !keep[fp] {
				if derr := db.DeleteMemoryNote(ctx, old.ID); derr != nil {
					return derr
				}
			}
		}
		docCount++
		return nil
	})
	if err != nil {
		return docCount, err
	}
	for base, oldChunks := range existingByBase {
		if seenDocs[base] {
			continue
		}
		for _, old := range oldChunks {
			if derr := db.DeleteMemoryNote(ctx, old.ID); derr != nil {
				return docCount, derr
			}
		}
	}
	return docCount, nil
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
		seenDocLinks := map[string]bool{}
		ml := strings.ToLower(m)
		for _, n := range notes {
			if n.NoteKind == "wiki_doc" && strings.Contains(strings.ToLower(n.TargetPath), ml) {
				base := baseWikiFilePath(n.FilePath)
				if seenDocLinks[base] {
					continue
				}
				seenDocLinks[base] = true
				relNotes = append(relNotes, fmt.Sprintf("- [%s](../../%s) (human doc)", docLinkLabel(n, base), base))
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

	// 4. decisions.md — auto-rolled-up ADR + commit intent index (preserves AI-authored page).
	decPath := filepath.Join(wikiDir, "decisions.md")
	if !isAIPage(decPath) {
		var dc strings.Builder
		dc.WriteString("<!-- cos:generated -->\n# Decisions & Commit Intent\n\n")
		dc.WriteString("> Rolled up automatically from `.cos/memory/` and indexed human `context/` docs.\n\n")
		rejected := make([]string, 0)
		adrs := make([]string, 0)
		intents := make([]string, 0)
		docs := make([]string, 0)
		seenDocs := map[string]bool{}
		for _, n := range notes {
			if n.Status == "superseded" {
				continue
			}
			target := ""
			if n.TargetPath != "" {
				target = fmt.Sprintf(" (`%s`)", n.TargetPath)
			}
			line := fmt.Sprintf("- **%s**%s — %s", n.Title, target, oneLineWikiText(n.Body, 160))
			switch n.NoteKind {
			case "rejected":
				if len(rejected) < 10 {
					rejected = append(rejected, line)
				}
			case "adr":
				adrs = append(adrs, line)
			case "commit_intent":
				if len(intents) < 25 {
					intents = append(intents, line)
				}
			case "wiki_doc":
				base := baseWikiFilePath(n.FilePath)
				if !seenDocs[base] && len(docs) < 20 {
					seenDocs[base] = true
					docs = append(docs, fmt.Sprintf("- [%s](../../%s)", docLinkLabel(n, base), base))
				}
			}
		}
		if len(rejected) == 0 && len(adrs) == 0 && len(intents) == 0 && len(docs) == 0 {
			dc.WriteString("(no decisions or commit intents recorded yet — use `cos_save_decision` or commit with `/commit`)\n")
		} else {
			if len(rejected) > 0 {
				dc.WriteString("## Avoid / Rejected Approaches\n" + strings.Join(rejected, "\n") + "\n\n")
			}
			if len(adrs) > 0 {
				dc.WriteString("## Architecture Decisions (ADRs)\n" + strings.Join(adrs, "\n") + "\n\n")
			}
			if len(intents) > 0 {
				dc.WriteString("## Recent Commit Intents\n" + strings.Join(intents, "\n") + "\n\n")
			}
			if len(docs) > 0 {
				dc.WriteString("## Human Context Docs\n" + strings.Join(docs, "\n") + "\n")
			}
		}
		if err := writePage(decPath, dc.String()); err != nil {
			return stats, err
		}
	}

	// 5. README.md — compact LLM Wiki bootstrap & router modeled on context/README.md.
	var rd strings.Builder
	rd.WriteString("<!-- cos:generated -->\n# ContextOS Wiki Router (Auto-Synced)\n\n")
	rd.WriteString("> **Read this first. Then read ONLY the page you need.**\n")
	rd.WriteString("> You are reading a persistent LLM Wiki — not scanning the whole repo from scratch.\n\n")
	if hasHumanContext {
		rd.WriteString("**Authoritative human wiki found:** [context/README.md](../../context/README.md) (indexed into `.cos` FTS5, never modified).\n\n")
	}
	if len(sm.Patterns) > 0 || len(sm.Frameworks) > 0 {
		if len(sm.Patterns) > 0 {
			fmt.Fprintf(&rd, "- **Architecture:** %s\n", strings.Join(sm.Patterns, ", "))
		}
		if len(sm.Frameworks) > 0 {
			fmt.Fprintf(&rd, "- **Frameworks:** %s\n", strings.Join(sm.Frameworks, ", "))
		}
		if len(sm.Workspaces) > 1 {
			parts := make([]string, 0, len(sm.Workspaces))
			for _, ws := range sm.Workspaces {
				if len(ws.Frameworks) > 0 {
					parts = append(parts, fmt.Sprintf("`%s` (%s)", ws.Path, strings.Join(ws.Frameworks, ", ")))
				} else {
					parts = append(parts, fmt.Sprintf("`%s`", ws.Path))
				}
			}
			rd.WriteString("- **Workspaces:** " + strings.Join(parts, " · ") + "\n")
		}
		rd.WriteString("\n")
	}
	rd.WriteString("## Quick Route\n\n")
	rd.WriteString("| Task | Read |\n| :--- | :--- |\n")
	rd.WriteString("| Full wiki catalog | [index.md](index.md) |\n")
	rd.WriteString("| System architecture & request flows | [architecture.md](architecture.md) |\n")
	rd.WriteString("| Engineering conventions & patterns | [conventions.md](conventions.md) |\n")
	rd.WriteString("| Decisions & commit \"why\" | [decisions.md](decisions.md) (or `cos why <file>`) |\n")
	rd.WriteString("| Module plain-English summaries | [summaries/_overview.md](summaries/_overview.md) |\n")
	rd.WriteString("| Find where something lives | [file-map.md](file-map.md) |\n")
	rd.WriteString("| Check cross-module imports | [dependencies.md](dependencies.md) |\n")
	rd.WriteString("| Wiki change log | [log.md](log.md) |\n")
	if hasHumanContext {
		rd.WriteString("| Human domain/business rules | [context/README.md](../../context/README.md) |\n")
	}
	rd.WriteString("\n## Rules for This Knowledge System\n\n")
	rd.WriteString("1. **Load minimum context** — read only the page needed for the task.\n")
	rd.WriteString("2. **Update incrementally** — refresh only changed modules/pages via hash checks.\n")
	rd.WriteString("3. **Capture intent** — keep ADRs, commit \"why\", and flows next to structure.\n")
	rd.WriteString("4. **Preserve human docs** — never overwrite `context/`; link to it.\n")
	rd.WriteString("5. **Audit trail** — record sync, bootstrap, and AI updates in [log.md](log.md).\n")

	if scripts := extractProjectScripts(repoRoot); len(scripts) > 0 {
		rd.WriteString("\n## Common Commands\n\n")
		rd.WriteString("| Task | Command |\n| :--- | :--- |\n")
		sKeys := make([]string, 0, len(scripts))
		for k := range scripts {
			sKeys = append(sKeys, k)
		}
		sort.Strings(sKeys)
		for i, k := range sKeys {
			if i >= 12 {
				break
			}
			cmdTxt := strings.ReplaceAll(scripts[k], "|", "/")
			if len(cmdTxt) > 80 {
				cmdTxt = cmdTxt[:77] + "…"
			}
			fmt.Fprintf(&rd, "| `%s` | `%s` |\n", k, cmdTxt)
		}
	}

	if linked := detectLinkedRepos(repoRoot, sm); len(linked) > 0 {
		rd.WriteString("\n## Linked Repositories\n\n")
		for _, lr := range linked {
			fmt.Fprintf(&rd, "- [%s](%s) *(ContextOS wiki)*\n", lr.name, lr.relLink)
		}
	}

	rd.WriteString("\n## Modules\n\n")
	rd.WriteString("| Module | Files | Role | Summary |\n| :--- | ---: | :--- | :--- |\n")
	for _, m := range modNames {
		slug := safeSlug(m)
		role := "module"
		if len(modFiles[m]) > 0 {
			role = dirRole(sm.RoleMap, modFiles[m][0].Path)
		}
		oneLine := "_(pending AI/MCP summary)_"
		if s, _, ok := LoadModuleSummary(repoRoot, slug); ok {
			oneLine = firstSentence(s)
		}
		oneLine = strings.ReplaceAll(strings.ReplaceAll(oneLine, "|", "/"), "\n", " ")
		if len(oneLine) > 90 {
			oneLine = oneLine[:87] + "…"
		}
		fmt.Fprintf(&rd, "| [%s](modules/%s.md) | %d | %s | %s |\n", m, slug, len(modFiles[m]), role, oneLine)
	}
	if err := writePage(filepath.Join(wikiDir, "README.md"), rd.String()); err != nil {
		return stats, err
	}

	// 6. knowledge.json — compact project manager graph & module card index (0 AI tokens).
	if changed, kerr := buildAndWriteKnowledge(repoRoot, sm, gd, fileByID, modFiles, symsByFile, modDeps, notes); kerr == nil {
		if changed {
			stats.Generated++
		} else {
			stats.Skipped++
		}
	}

	// 6b. Auto-prune orphan AI summaries only when we have a valid non-empty module set.
	if len(modNames) > 0 {
		_, _ = PruneWiki(repoRoot)
	}

	// 6c. Hydrate team-shared .cos/wiki/summaries.json into local summaries/*.md + index.db (0 AI tokens).
	if h := HydrateSharedSummaries(ctx, db, repoRoot); h > 0 {
		stats.Generated += h
	}

	// 7. log.md — append-only audit trail (written before index.md so status stays stable on rerun).
	logPath := filepath.Join(wikiDir, "log.md")
	if stats.Generated > 0 {
		_ = AppendWikiLog(repoRoot, "sync", fmt.Sprintf("modules=%d updated=%d skipped=%d imported_docs=%d", stats.Modules, stats.Generated, stats.Skipped, stats.ImportedDocs))
	} else if _, err := os.Stat(logPath); os.IsNotExist(err) {
		_ = AppendWikiLog(repoRoot, "init", fmt.Sprintf("modules=%d structural wiki initialized", stats.Modules))
	}

	// 8. index.md — central Karpathy catalog listing all wiki pages.
	if changed, ierr := rebuildWikiIndex(repoRoot, modNames, modFiles); ierr == nil {
		if changed {
			stats.Generated++
		} else {
			stats.Skipped++
		}
	}
	return stats, nil
}

type linkedRepo struct {
	name    string
	relLink string
}

// detectLinkedRepos discovers sibling or nested workspace repos that also have
// a ContextOS wiki so monorepos and backend/frontend pairs cross-link cleanly.
func detectLinkedRepos(repoRoot string, sm sitemapSnapshot) []linkedRepo {
	absRoot, err := filepath.Abs(repoRoot)
	if err != nil {
		return nil
	}
	wikiDir := filepath.Join(absRoot, ".cos", "wiki")
	seen := map[string]bool{}
	var out []linkedRepo
	add := func(label, targetReadme string) {
		absTarget, err := filepath.Abs(targetReadme)
		if err != nil || seen[absTarget] {
			return
		}
		if fi, serr := os.Stat(absTarget); serr != nil || fi.IsDir() {
			return
		}
		rel, rerr := filepath.Rel(wikiDir, absTarget)
		if rerr != nil {
			return
		}
		seen[absTarget] = true
		out = append(out, linkedRepo{name: label, relLink: filepath.ToSlash(rel)})
	}

	// 1. Sibling repos one level up (e.g. ../frontend alongside ../backend).
	parent := filepath.Dir(absRoot)
	if entries, err := os.ReadDir(parent); err == nil {
		for _, e := range entries {
			if !e.IsDir() || strings.HasPrefix(e.Name(), ".") {
				continue
			}
			sib := filepath.Join(parent, e.Name())
			if strings.EqualFold(sib, absRoot) {
				continue
			}
			add(e.Name(), filepath.Join(sib, ".cos", "wiki", "README.md"))
		}
	}
	// 2. Nested workspaces declared in sitemap.json.
	for _, ws := range sm.Workspaces {
		if ws.Path == "" || ws.Path == "." {
			continue
		}
		add(ws.Path, filepath.Join(absRoot, filepath.FromSlash(ws.Path), ".cos", "wiki", "README.md"))
	}
	sort.Slice(out, func(i, j int) bool { return out[i].name < out[j].name })
	return out
}

func isAIPage(path string) bool {
	b, err := os.ReadFile(path)
	if err != nil {
		return false
	}
	return strings.HasPrefix(strings.TrimSpace(string(b)), "<!-- cos:ai-page")
}

func oneLineWikiText(s string, maxLen int) string {
	s = strings.ReplaceAll(strings.ReplaceAll(strings.ReplaceAll(s, "\r\n", " "), "\n", " "), "|", "/")
	s = strings.TrimSpace(s)
	if maxLen > 0 && len(s) > maxLen {
		return s[:maxLen-1] + "…"
	}
	return s
}

// AppendWikiLog appends a single timestamped line to .cos/wiki/log.md (Karpathy log pattern).
func AppendWikiLog(repoRoot, op, detail string) error {
	logPath := filepath.Join(repoRoot, ".cos", "wiki", "log.md")
	if err := os.MkdirAll(filepath.Dir(logPath), 0o755); err != nil {
		return err
	}
	existing, err := os.ReadFile(logPath)
	var sb strings.Builder
	if err != nil || len(existing) == 0 {
		sb.WriteString("# ContextOS Wiki Log\n\n> Append-only history of sync, bootstrap, AI enrichment, MCP writes, and lint checks.\n\n")
	} else {
		sb.Write(existing)
		if !strings.HasSuffix(string(existing), "\n") {
			sb.WriteByte('\n')
		}
	}
	ts := time.Now().Local().Format("2006-01-02 15:04:05")
	fmt.Fprintf(&sb, "- [%s] **%s** — %s\n", ts, op, oneLineWikiText(detail, 240))
	return os.WriteFile(logPath, []byte(sb.String()), 0o644)
}

// rebuildWikiIndex regenerates .cos/wiki/index.md with 1-line descriptions for every wiki page.
func rebuildWikiIndex(repoRoot string, modNames []string, modFiles map[string][]store.GraphFile) (bool, error) {
	wikiDir := filepath.Join(repoRoot, ".cos", "wiki")
	var sb strings.Builder
	sb.WriteString("<!-- cos:generated -->\n# ContextOS Wiki Index\n\n")

	sb.WriteString("## Core Knowledge\n")
	corePages := []struct {
		file string
		desc string
	}{
		{"README.md", "Router, module table, and commands"},
		{"architecture.md", "Architecture and data flows"},
		{"conventions.md", "Repo coding conventions"},
		{"decisions.md", "ADRs and commit intent"},
		{"NOW.md", "Current task, progress, blockers, next steps"},
		{"summaries/_overview.md", "Module domain overview"},
		{"file-map.md", "Files by architectural role"},
		{"dependencies.md", "Cross-module imports"},
		{"log.md", "Wiki change audit log"},
	}
	for _, cp := range corePages {
		full := filepath.Join(wikiDir, filepath.FromSlash(cp.file))
		if cp.file == "NOW.md" {
			// Only advertise NOW.md once a handoff state file actually exists.
			if _, err := os.Stat(full); err != nil {
				continue
			}
		}
		fmt.Fprintf(&sb, "- [%s](%s) — %s\n", cp.file, cp.file, cp.desc)
	}

	if entries, err := os.ReadDir(filepath.Join(wikiDir, "concepts")); err == nil {
		var concepts []string
		for _, e := range entries {
			if !e.IsDir() && strings.HasSuffix(e.Name(), ".md") {
				concepts = append(concepts, e.Name())
			}
		}
		sort.Strings(concepts)
		if len(concepts) > 0 {
			sb.WriteString("\n## Concepts\n")
			for _, name := range concepts {
				fmt.Fprintf(&sb, "- [%s](concepts/%s)\n", strings.TrimSuffix(name, ".md"), name)
			}
		}
	}

	if len(modNames) > 0 {
		sb.WriteString("\n## Modules\n")
		for _, m := range modNames {
			slug := safeSlug(m)
			// Link-only by default: compact router lines keep full index.md small
			// enough to inject alongside NOW.md and top decisions.
			if s, _, ok := LoadModuleSummary(repoRoot, slug); ok {
				if fs := firstSentence(s); fs != "" {
					fmt.Fprintf(&sb, "- [%s](modules/%s.md) — %s\n", m, slug, oneLineWikiText(fs, 48))
					continue
				}
			}
			fmt.Fprintf(&sb, "- [%s](modules/%s.md)\n", m, slug)
		}
	}

	return writeIfChanged(filepath.Join(wikiDir, "index.md"), sb.String())
}

// RefreshWikiIndex rebuilds index.md from knowledge.json + on-disk pages (0 tokens).
func RefreshWikiIndex(repoRoot string) {
	pk, ok := LoadKnowledge(repoRoot)
	if !ok {
		return
	}
	var modNames []string
	modFiles := map[string][]store.GraphFile{}
	for _, m := range pk.Modules {
		modNames = append(modNames, m.Name)
		modFiles[m.Name] = make([]store.GraphFile, m.FileCount)
	}
	sort.Strings(modNames)
	_, _ = rebuildWikiIndex(repoRoot, modNames, modFiles)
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
