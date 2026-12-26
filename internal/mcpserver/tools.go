package mcpserver

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/pratapP3453S/contextos/internal/compiler"
	"github.com/pratapP3453S/contextos/internal/graph"
	"github.com/pratapP3453S/contextos/internal/store"
	"github.com/pratapP3453S/contextos/internal/verify"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// ----- Input types -----

type contextInput struct {
	Query  string   `json:"query" jsonschema:"task or question to build context for"`
	Budget int      `json:"budget,omitempty" jsonschema:"token budget (default from config)"`
	Files  []string `json:"files,omitempty" jsonschema:"optional file paths to prioritize"`
}

type blastInput struct {
	Target string `json:"target" jsonschema:"file path or symbol name"`
	Depth  int    `json:"depth,omitempty" jsonschema:"maximum BFS depth (default 3)"`
}

type whyInput struct {
	Target string `json:"target" jsonschema:"file path or symbol name"`
	Limit  int    `json:"limit,omitempty" jsonschema:"maximum commits to show (default 10)"`
}

type searchInput struct {
	Query string `json:"query" jsonschema:"symbol or memory search text"`
	Scope string `json:"scope,omitempty" jsonschema:"search scope: symbols, memory or all (default all)"`
	Limit int    `json:"limit,omitempty" jsonschema:"maximum matches per scope (default 15)"`
}

type verifyPatchInput struct {
	Diff         string `json:"diff" jsonschema:"unified diff to verify in memory"`
	RunTypecheck bool   `json:"run_typecheck,omitempty" jsonschema:"run configured language type checkers"`
}

type saveDecisionInput struct {
	Title      string `json:"title" jsonschema:"short decision title"`
	Body       string `json:"body" jsonschema:"decision text: context, choice and consequence"`
	TargetPath string `json:"target_path,omitempty" jsonschema:"optional related repository file path"`
}

type statusInput struct{}

type wikiInput struct {
	Page string `json:"page,omitempty" jsonschema:"relative wiki page under .cos/wiki/ (default README.md), e.g. file-map.md or modules/auth.md"`
}

// registerTools adds the ContextOS tools to the MCP server.
func registerTools(srv *mcp.Server, e *engine) {
	mcp.AddTool(srv, &mcp.Tool{
		Name:        "cos_context",
		Title:       "ContextOS context",
		Description: "Compile a small, topo-ordered Markdown context (code, symbols, ADRs) for a task under a token budget. Prefer this over reading many files directly.",
		Annotations: readOnlyAnnotations("ContextOS context"),
	}, e.toolContext)

	mcp.AddTool(srv, &mcp.Tool{
		Name:        "cos_blast_radius",
		Title:       "ContextOS blast radius",
		Description: "Show direct callers, transitive callers and related tests affected by changing a file or symbol. Call before editing shared code.",
		Annotations: readOnlyAnnotations("ContextOS blast radius"),
	}, e.toolBlastRadius)

	mcp.AddTool(srv, &mcp.Tool{
		Name:        "cos_why",
		Title:       "ContextOS why",
		Description: "Show commit timeline, intent notes and ADRs for a file or symbol. Call before refactoring old code.",
		Annotations: readOnlyAnnotations("ContextOS why"),
	}, e.toolWhy)

	mcp.AddTool(srv, &mcp.Tool{
		Name:        "cos_search",
		Title:       "ContextOS search",
		Description: "Search indexed symbols (Trie prefix + FTS5) and memory notes (FTS5). Returns file:line, signatures and snippets.",
		Annotations: readOnlyAnnotations("ContextOS search"),
	}, e.toolSearch)

	mcp.AddTool(srv, &mcp.Tool{
		Name:        "cos_verify_patch",
		Title:       "ContextOS verify patch",
		Description: "Run in-memory syntax, local import, optional typecheck and doc link checks on a unified diff. Never writes to disk.",
		Annotations: readOnlyAnnotations("ContextOS verify patch"),
	}, e.toolVerifyPatch)

	mcp.AddTool(srv, &mcp.Tool{
		Name:        "cos_save_decision",
		Title:       "ContextOS save decision",
		Description: "Save a short architecture decision record to .cos/memory/decisions and update memory search. Non-destructive and idempotent.",
		Annotations: writeAnnotations("ContextOS save decision"),
	}, e.toolSaveDecision)

	mcp.AddTool(srv, &mcp.Tool{
		Name:        "cos_status",
		Title:       "ContextOS status",
		Description: "Show repository branch, architecture patterns, workspaces, frameworks, indexed counts, memory notes and wiki docs.",
		Annotations: readOnlyAnnotations("ContextOS status"),
	}, e.toolStatus)

	mcp.AddTool(srv, &mcp.Tool{
		Name:        "cos_wiki",
		Title:       "ContextOS wiki",
		Description: "Read the auto-synced .cos/wiki/ router (README.md), file-map.md, dependencies.md, or a module page (modules/<name>.md).",
		Annotations: readOnlyAnnotations("ContextOS wiki"),
	}, e.toolWiki)
}

// ----- cos_context -----

func (e *engine) toolContext(ctx context.Context, req *mcp.CallToolRequest, in contextInput) (*mcp.CallToolResult, any, error) {
	unlock, err := e.lockReady(ctx)
	if err != nil {
		return errorResult(err.Error()), nil, nil
	}
	defer unlock()
	query := strings.TrimSpace(in.Query)
	if query == "" {
		return errorResult("query is required"), nil, nil
	}
	budget := in.Budget
	if budget <= 0 {
		budget = e.cfg.TokenBudget
	}
	compileQuery := query
	if len(in.Files) > 0 {
		compileQuery = query + " " + strings.Join(in.Files, " ")
	}
	built, err := compiler.BuildContext(ctx, e.db, e.repoRoot, e.branch.ID, compileQuery, budget)
	if err != nil {
		return errorResult(err.Error()), nil, nil
	}
	totalFiles, _ := e.db.CountFiles(ctx, e.branch.ID)
	includedFiles := map[int64]bool{}
	for _, p := range built.Packed {
		if p.Candidate.FileID != 0 {
			includedFiles[p.Candidate.FileID] = true
		}
	}
	skipped := totalFiles - len(includedFiles)
	if skipped < 0 {
		skipped = 0
	}
	var sb strings.Builder
	fmt.Fprintf(&sb, "used_tokens: %d\n", built.UsedTokens)
	fmt.Fprintf(&sb, "budget: %d\n", built.Budget)
	fmt.Fprintf(&sb, "baseline_tokens: %d\n", built.BaselineTokens)
	fmt.Fprintf(&sb, "saved_pct: %.1f\n", built.SavedPercent)
	fmt.Fprintf(&sb, "skipped_count: %d\n", skipped)
	fmt.Fprintf(&sb, "context_items: %d\n\n", len(built.Packed))
	sb.WriteString(built.Prompt)
	return textResult(sb.String()), nil, nil
}

// ----- cos_blast_radius -----

func (e *engine) toolBlastRadius(ctx context.Context, req *mcp.CallToolRequest, in blastInput) (*mcp.CallToolResult, any, error) {
	unlock, err := e.lockReady(ctx)
	if err != nil {
		return errorResult(err.Error()), nil, nil
	}
	defer unlock()
	target := strings.TrimSpace(in.Target)
	if target == "" {
		return errorResult("target is required"), nil, nil
	}
	depth := in.Depth
	if depth <= 0 {
		depth = 3
	}
	if e.cg == nil {
		return errorResult("graph is not ready (run 'cos sync')"), nil, nil
	}
	fid, resolved := resolveTargetFile(e.cg, target)
	if fid == 0 {
		return errorResult(fmt.Sprintf("target %q not found in index", target)), nil, nil
	}
	impact := e.cg.BlastRadius(fid, depth)
	var direct, transitive, tests []graph.ImpactNode
	for _, n := range impact {
		if n.IsTest {
			tests = append(tests, n)
		}
		if n.Depth == 1 {
			direct = append(direct, n)
		} else {
			transitive = append(transitive, n)
		}
	}
	var sb strings.Builder
	fmt.Fprintf(&sb, "Blast radius for %s (depth %d)\n", resolved, depth)
	writeImpactSection(&sb, "Direct callers (depth 1)", direct)
	writeImpactSection(&sb, "Transitive callers (depth 2+)", transitive)
	writeImpactSection(&sb, "Related test files", tests)
	return textResult(sb.String()), nil, nil
}

func writeImpactSection(sb *strings.Builder, title string, nodes []graph.ImpactNode) {
	fmt.Fprintf(sb, "\n%s:\n", title)
	if len(nodes) == 0 {
		sb.WriteString("  (none)\n")
		return
	}
	for _, n := range nodes {
		fmt.Fprintf(sb, "  [%d] %s\n", n.Depth, n.Path)
	}
}

// resolveTargetFile matches a file path, path suffix, qualified symbol name or
// short symbol name against the graph.
func resolveTargetFile(cg *graph.CodeGraph, target string) (int64, string) {
	t := filepath.ToSlash(strings.TrimSpace(target))
	if id, ok := cg.FileIDByPath[t]; ok {
		return id, t
	}
	for p, id := range cg.FileIDByPath {
		if strings.HasSuffix(p, "/"+t) || (filepath.Base(p) == filepath.Base(t) && !strings.Contains(t, "/")) {
			return id, p
		}
	}
	if sid, ok := cg.SymbolsByQName[t]; ok {
		if s, ok := cg.SymbolsByID[sid]; ok {
			if f, ok := cg.FilesByID[s.FileID]; ok {
				return s.FileID, f.Path
			}
		}
	}
	if ids, ok := cg.SymbolsByName[t]; ok && len(ids) > 0 {
		if s, ok := cg.SymbolsByID[ids[0]]; ok {
			if f, ok := cg.FilesByID[s.FileID]; ok {
				return s.FileID, f.Path
			}
		}
	}
	return 0, ""
}

// ----- cos_why -----

func (e *engine) toolWhy(ctx context.Context, req *mcp.CallToolRequest, in whyInput) (*mcp.CallToolResult, any, error) {
	unlock, err := e.lockReady(ctx)
	if err != nil {
		return errorResult(err.Error()), nil, nil
	}
	defer unlock()
	target := strings.TrimSpace(in.Target)
	if target == "" {
		return errorResult("target is required"), nil, nil
	}
	limit := in.Limit
	if limit <= 0 {
		limit = 10
	}
	relPath := ""
	if e.cg != nil {
		_, relPath = resolveTargetFile(e.cg, target)
	}
	if relPath == "" {
		relPath = filepath.ToSlash(target)
	}

	commits, err := e.db.ListCommitsForFile(ctx, relPath, limit)
	if err != nil {
		return errorResult(err.Error()), nil, nil
	}
	var sb strings.Builder
	fmt.Fprintf(&sb, "Why %s\n", relPath)
	sb.WriteString("\nCommit timeline:\n")
	if len(commits) == 0 {
		sb.WriteString("  (no commits recorded for this path)\n")
	}
	for _, c := range commits {
		when := time.UnixMilli(c.CommittedAt).Format("2006-01-02")
		intent := ""
		if note, err := e.db.GetMemoryByCommit(ctx, c.SHA); err == nil {
			intent = strings.TrimSpace(note.Title)
			if b := oneLineText(note.Body); b != "" {
				intent += " — " + b
			}
		}
		fmt.Fprintf(&sb, "  %s %s %s: %s\n", shortSHA(c.SHA), when, c.AuthorName, firstLine(c.Message))
		if intent != "" {
			fmt.Fprintf(&sb, "      intent: %s\n", intent)
		}
	}

	notes, _ := e.db.ListMemoryForPath(ctx, relPath)
	seen := map[string]bool{}
	for _, n := range notes {
		seen[n.ID] = true
	}
	if all, err := e.db.ListMemoryNotes(ctx, 200); err == nil {
		base := strings.ToLower(filepath.Base(relPath))
		for _, n := range all {
			if n.NoteKind != "adr" || seen[n.ID] {
				continue
			}
			projectWide := n.TargetPath == ""
			mentions := strings.Contains(strings.ToLower(n.Body), base) || strings.Contains(strings.ToLower(n.Title), base)
			if !projectWide && !mentions {
				continue
			}
			notes = append(notes, n)
			seen[n.ID] = true
			if len(notes) >= limit+10 {
				break
			}
		}
	}
	sb.WriteString("\nNotes and decisions:\n")
	if len(notes) == 0 {
		sb.WriteString("  (none)\n")
	}
	for _, n := range notes {
		fmt.Fprintf(&sb, "  [%s] %s\n", n.NoteKind, n.Title)
		if n.Body != "" {
			fmt.Fprintf(&sb, "      %s\n", oneLineText(n.Body))
		}
	}
	return textResult(sb.String()), nil, nil
}

// ----- cos_search -----

func (e *engine) toolSearch(ctx context.Context, req *mcp.CallToolRequest, in searchInput) (*mcp.CallToolResult, any, error) {
	unlock, err := e.lockReady(ctx)
	if err != nil {
		return errorResult(err.Error()), nil, nil
	}
	defer unlock()
	query := strings.TrimSpace(in.Query)
	if query == "" {
		return errorResult("query is required"), nil, nil
	}
	scope := strings.ToLower(strings.TrimSpace(in.Scope))
	if scope == "" {
		scope = "all"
	}
	if scope != "symbols" && scope != "memory" && scope != "all" {
		return errorResult("scope must be symbols, memory or all"), nil, nil
	}
	limit := in.Limit
	if limit <= 0 {
		limit = 15
	}
	var sb strings.Builder

	if scope == "symbols" || scope == "all" {
		sb.WriteString("Symbols:\n")
		var rows []store.SymbolTrieRow
		seen := map[int64]bool{}
		add := func(r store.SymbolTrieRow) {
			if seen[r.ID] || len(rows) >= limit {
				return
			}
			seen[r.ID] = true
			rows = append(rows, r)
		}
		if e.trie != nil {
			for _, r := range e.trie.GetExact(query) {
				add(r)
			}
			for _, r := range e.trie.SearchPrefix(query, limit) {
				add(r)
			}
		}
		if hits, err := e.db.SearchSymbolsFTS(ctx, query, limit); err == nil {
			for _, h := range hits {
				add(h.SymbolTrieRow)
			}
		}
		if len(rows) == 0 {
			sb.WriteString("  (no matches)\n")
		}
		for _, r := range rows {
			sig := strings.TrimSpace(strings.ReplaceAll(r.Signature, "\n", " "))
			if len(sig) > 160 {
				sig = sig[:160] + "…"
			}
			fmt.Fprintf(&sb, "  %s:%d  %s (%s)", r.FilePath, r.StartLine, r.QualifiedName, r.Kind)
			if sig != "" {
				fmt.Fprintf(&sb, "  %s", sig)
			}
			sb.WriteString("\n")
		}
		sb.WriteString("\n")
	}

	if scope == "memory" || scope == "all" {
		sb.WriteString("Memory:\n")
		notes, err := e.db.SearchMemoryFTS(ctx, query, limit)
		if err != nil {
			return errorResult(err.Error()), nil, nil
		}
		if len(notes) == 0 {
			sb.WriteString("  (no matches)\n")
		}
		for _, n := range notes {
			snippet := oneLineText(n.Body)
			if len(snippet) > 140 {
				snippet = snippet[:140] + "…"
			}
			fmt.Fprintf(&sb, "  [%s] %s — %s", n.NoteKind, n.FilePath, n.Title)
			if snippet != "" {
				fmt.Fprintf(&sb, ": %s", snippet)
			}
			sb.WriteString("\n")
		}
	}
	return textResult(strings.TrimRight(sb.String(), "\n")), nil, nil
}

// ----- cos_verify_patch -----

func (e *engine) toolVerifyPatch(ctx context.Context, req *mcp.CallToolRequest, in verifyPatchInput) (*mcp.CallToolResult, any, error) {
	unlock, err := e.lockReady(ctx)
	if err != nil {
		return errorResult(err.Error()), nil, nil
	}
	defer unlock()
	report := verifyPatchInMemory(ctx, e.repoRoot, in.Diff, in.RunTypecheck, e.cfg.TypeChecker)
	var sb strings.Builder
	fmt.Fprintf(&sb, "passed: %t\n", report.Passed)
	for _, is := range report.Issues {
		fmt.Fprintf(&sb, "- %s | %s:%d | %s\n", is.Gate, is.File, is.Line, is.Message)
	}
	if report.Passed {
		sb.WriteString("No issues found.\n")
	}
	return textResult(strings.TrimRight(sb.String(), "\n")), nil, nil
}

// verifyPatchInMemory parses and checks a unified diff without writing disk.
func verifyPatchInMemory(ctx context.Context, repoRoot, rawDiff string, runTypecheck bool, typeChecker map[string]string) verify.Report {
	diffText := verify.ExtractDiffFromResponse(rawDiff)
	if diffText == "" {
		diffText = rawDiff
	}
	patches, err := verify.ParseUnifiedDiff(diffText)
	if err != nil {
		return verify.Report{Passed: false, Issues: []verify.CheckIssue{{Gate: "parse", Message: err.Error()}}}
	}
	files, err := verify.BuildPatchedFiles(repoRoot, patches)
	if err != nil {
		return verify.Report{Passed: false, Issues: []verify.CheckIssue{{Gate: "apply", Message: err.Error()}}}
	}
	return verify.CheckPatch(ctx, repoRoot, patches, files, verify.CheckOptions{
		RunTypecheck: runTypecheck,
		TypeChecker:  typeChecker,
	})
}

// ----- cos_save_decision -----

var (
	slugSeparatorRe = regexp.MustCompile(`[^a-z0-9]+`)
	slugValidRe     = regexp.MustCompile(`^[a-z0-9]+(?:-[a-z0-9]+)*$`)
)

// SlugifyDecisionTitle converts a decision title to a safe file slug.
// Titles containing path separators or ".." are rejected.
func SlugifyDecisionTitle(title string) (string, error) {
	t := strings.TrimSpace(title)
	if t == "" {
		return "", errors.New("title is required")
	}
	if strings.Contains(t, "..") || strings.ContainsAny(t, `/\`) {
		return "", fmt.Errorf("invalid title %q: path traversal is not allowed", title)
	}
	for _, r := range t {
		if r < 0x20 {
			return "", fmt.Errorf("invalid title %q: control characters are not allowed", title)
		}
	}
	slug := strings.Trim(slugSeparatorRe.ReplaceAllString(strings.ToLower(t), "-"), "-")
	if slug == "" {
		return "", fmt.Errorf("invalid title %q: slug is empty", title)
	}
	if len(slug) > 80 {
		slug = strings.Trim(slug[:80], "-")
	}
	if !slugValidRe.MatchString(slug) {
		return "", fmt.Errorf("invalid slug %q", slug)
	}
	return slug, nil
}

func (e *engine) toolSaveDecision(ctx context.Context, req *mcp.CallToolRequest, in saveDecisionInput) (*mcp.CallToolResult, any, error) {
	unlock, err := e.lockReady(ctx)
	if err != nil {
		return errorResult(err.Error()), nil, nil
	}
	defer unlock()
	title := strings.TrimSpace(in.Title)
	body := strings.TrimSpace(in.Body)
	if title == "" || body == "" {
		return errorResult("title and body are required"), nil, nil
	}
	slug, err := SlugifyDecisionTitle(title)
	if err != nil {
		return errorResult(err.Error()), nil, nil
	}
	targetPath := filepath.ToSlash(strings.TrimSpace(in.TargetPath))
	if targetPath != "" {
		if err := verify.ValidateRepoPath(e.repoRoot, targetPath); err != nil {
			return errorResult(err.Error()), nil, nil
		}
	}
	dir := filepath.Join(e.cosDir, "memory", "decisions")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return errorResult(err.Error()), nil, nil
	}
	relPath := ".cos/memory/decisions/" + slug + ".md"
	var sb strings.Builder
	sb.WriteString("---\n")
	sb.WriteString("kind: adr\n")
	sb.WriteString("title: " + oneLineText(title) + "\n")
	if targetPath != "" {
		sb.WriteString("target_path: " + targetPath + "\n")
	}
	sb.WriteString("source: ai\n")
	sb.WriteString("status: active\n")
	sb.WriteString("---\n\n")
	sb.WriteString(body)
	sb.WriteString("\n")
	if err := writeFileAtomic(filepath.Join(dir, slug+".md"), []byte(sb.String())); err != nil {
		return errorResult(err.Error()), nil, nil
	}
	now := time.Now().UnixMilli()
	if _, err := e.db.UpsertMemoryNote(ctx, store.MemoryNote{
		NoteKind:   "adr",
		Title:      title,
		Body:       body,
		FilePath:   relPath,
		TargetPath: targetPath,
		Source:     "ai",
		Status:     "active",
		CreatedAt:  now,
		UpdatedAt:  now,
	}); err != nil {
		return errorResult(err.Error()), nil, nil
	}
	return textResult("Saved decision: " + relPath + "\nTitle: " + title), nil, nil
}

// ----- cos_status -----

func (e *engine) toolStatus(ctx context.Context, req *mcp.CallToolRequest, in statusInput) (*mcp.CallToolResult, any, error) {
	unlock, err := e.lockReady(ctx)
	if err != nil {
		return errorResult(err.Error()), nil, nil
	}
	defer unlock()
	p, err := e.sitemapPayload(ctx)
	if err != nil {
		return errorResult(err.Error()), nil, nil
	}
	var sb strings.Builder
	fmt.Fprintf(&sb, "branch: %v (%v)\n", p["branch"], p["head_sha"])
	fmt.Fprintf(&sb, "patterns: %v\n", p["patterns"])
	fmt.Fprintf(&sb, "frameworks: %v\n", p["frameworks"])
	fmt.Fprintf(&sb, "files: %v · symbols: %v · edges: %v\n", p["total_files"], p["total_symbols"], p["total_edges"])
	fmt.Fprintf(&sb, "adrs: %v · wiki_docs: %v\n", p["adr_count"], p["wiki_doc_count"])
	return textResult(strings.TrimRight(sb.String(), "\n")), nil, nil
}

// ----- cos_wiki -----

func (e *engine) toolWiki(ctx context.Context, req *mcp.CallToolRequest, in wikiInput) (*mcp.CallToolResult, any, error) {
	unlock, err := e.lockReady(ctx)
	if err != nil {
		return errorResult(err.Error()), nil, nil
	}
	defer unlock()
	page := strings.TrimSpace(filepath.ToSlash(in.Page))
	if page == "" {
		page = "README.md"
	}
	if strings.Contains(page, "..") || filepath.IsAbs(page) || strings.HasPrefix(page, "/") {
		return errorResult("invalid wiki page path"), nil, nil
	}
	wikiRoot := filepath.Join(e.cosDir, "wiki")
	full := filepath.Join(wikiRoot, filepath.FromSlash(page))
	rel, err := filepath.Rel(wikiRoot, full)
	if err != nil || strings.HasPrefix(rel, "..") {
		return errorResult("invalid wiki page path"), nil, nil
	}
	b, err := os.ReadFile(full)
	if err != nil {
		return errorResult("wiki page not found: " + page + " (run cos sync or read README.md)"), nil, nil
	}
	text := string(b)
	if len(text) > 16*1024 {
		text = text[:16*1024] + "\n... [trimmed]"
	}
	return textResult(text), nil, nil
}

// ----- helpers -----

func writeFileAtomic(path string, data []byte) error {
	dir := filepath.Dir(path)
	tmp, err := os.CreateTemp(dir, ".cos-decision-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		os.Remove(tmpName)
		return err
	}
	if err := tmp.Close(); err != nil {
		os.Remove(tmpName)
		return err
	}
	if err := os.Rename(tmpName, path); err != nil {
		os.Remove(tmpName)
		return err
	}
	return nil
}

func shortSHA(sha string) string {
	if len(sha) > 7 {
		return sha[:7]
	}
	return sha
}

func firstLine(s string) string {
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		return s[:i]
	}
	return s
}

func oneLineText(s string) string {
	s = strings.ReplaceAll(s, "\r\n", " ")
	s = strings.ReplaceAll(s, "\n", " ")
	return strings.TrimSpace(s)
}

// sortStrings returns a sorted copy of items.
func sortStrings(items []string) []string {
	out := append([]string{}, items...)
	sort.Strings(out)
	return out
}
