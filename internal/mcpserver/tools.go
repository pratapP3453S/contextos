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

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/pratapP3453S/contextos/internal/compiler"
	"github.com/pratapP3453S/contextos/internal/graph"
	"github.com/pratapP3453S/contextos/internal/memory"
	"github.com/pratapP3453S/contextos/internal/store"
	"github.com/pratapP3453S/contextos/internal/verify"
	"github.com/pratapP3453S/contextos/internal/wiki"
)

// ----- Input types -----

type contextInput struct {
	Query       string   `json:"query" jsonschema:"task or question to build context for"`
	Budget      int      `json:"budget,omitempty" jsonschema:"token budget (default from config)"`
	Files       []string `json:"files,omitempty" jsonschema:"optional file paths to prioritize"`
	IncludeCode bool     `json:"include_code,omitempty" jsonschema:"include raw code bodies (default false: return briefing plus file/line/signature map so you read only needed lines with your own file tools)"`
	SessionID   string   `json:"session_id,omitempty" jsonschema:"optional chat session id to persist working memory (active files/symbols/topic) across follow-up turns"`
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
	Body       string `json:"body" jsonschema:"decision text: context, choice and consequence (or why a rejected approach failed)"`
	TargetPath string `json:"target_path,omitempty" jsonschema:"optional related repository file path"`
	Kind       string `json:"kind,omitempty" jsonschema:"note kind: adr (default) or rejected (for dead ends and approaches to avoid)"`
}

type statusInput struct{}

type wikiInput struct {
	Page string `json:"page,omitempty" jsonschema:"relative wiki page under .cos/wiki/ (default README.md), e.g. file-map.md or modules/auth.md"`
}

type saveWikiSummaryInput struct {
	Module  string `json:"module" jsonschema:"module name or slug (e.g. apps/pi or types)"`
	Summary string `json:"summary" jsonschema:"concise plain-English Markdown summary (<140 words): purpose, key flows, and connections"`
}

type saveWikiPageInput struct {
	Page    string `json:"page" jsonschema:"target wiki page: architecture.md, conventions.md, decisions.md, or concepts/<name>.md"`
	Content string `json:"content" jsonschema:"concise, factual Markdown content (max 12 KB) capturing structure, flows, and intent"`
}

type handoffInput struct {
	Focus    string   `json:"focus,omitempty" jsonschema:"current task or goal the next session should focus on"`
	Next     string   `json:"next,omitempty" jsonschema:"next concrete step for the next session to take"`
	Blockers string   `json:"blockers,omitempty" jsonschema:"open blockers, failing checks or unresolved questions"`
	Summary  string   `json:"summary,omitempty" jsonschema:"brief summary of what was done and current state"`
	Files    []string `json:"files,omitempty" jsonschema:"repo-relative paths of key files in progress for the next session to open"`
	Clear    bool     `json:"clear,omitempty" jsonschema:"clear the saved handoff (e.g. task finished) instead of saving a new one"`
}

type webChatsInput struct {
	SessionID string `json:"session_id,omitempty" jsonschema:"optional session_id returned by listing to load that specific web AI chat's context"`
	Limit     int    `json:"limit,omitempty" jsonschema:"maximum chats to list when session_id is omitted (default 15)"`
}

// registerTools adds the ContextOS tools to the MCP server.
func registerTools(srv *mcp.Server, e *engine) {
	mcp.AddTool(srv, &mcp.Tool{
		Name:        "cos_context",
		Title:       "ContextOS context",
		Description: "Get a Project Briefing (wiki index, current NOW state, active decisions) plus a budgeted, topo-ordered code map (file paths, line ranges, signatures, roles, team notes) for a task. Raw code bodies are not pre-packed by default: read only the listed paths/lines you need with your own file tools. Pass include_code=true only if you cannot read files directly.",
		Annotations: readOnlyAnnotations("ContextOS context"),
	}, e.toolContext)

	mcp.AddTool(srv, &mcp.Tool{
		Name:        "cos_blast_radius",
		Title:       "ContextOS blast radius",
		Description: "Show direct callers, transitive callers and related tests affected by changing a file or symbol. Symbol targets (name, qualified name, or file.go:Symbol) follow call edges and report calling symbols with path:line; file targets follow import+call dependents. Call before editing shared code.",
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
		Description: "Save a durable architecture decision (kind='adr', default) or a rejected approach / dead-end lesson (kind='rejected') to .cos/memory/decisions and update memory search. Non-destructive and idempotent.",
		Annotations: writeAnnotations("ContextOS save decision"),
	}, e.toolSaveDecision)

	mcp.AddTool(srv, &mcp.Tool{
		Name:        "cos_status",
		Title:       "ContextOS status",
		Description: "Show repository branch, architecture patterns, workspaces, frameworks, indexed counts, memory notes and wiki docs.",
		Annotations: readOnlyAnnotations("ContextOS status"),
	}, e.toolStatus)

	mcp.AddTool(srv, &mcp.Tool{
		Name:        "cos_web_chats",
		Title:       "ContextOS web AI chats",
		Description: "List saved browser-extension web AI chats (ChatGPT, Claude, Gemini, etc.) stored in .cos/index.db, or pass session_id to load one specific chat's topic, active files, and symbols on demand without polluting new chats.",
		Annotations: readOnlyAnnotations("ContextOS web AI chats"),
	}, e.toolWebChats)

	mcp.AddTool(srv, &mcp.Tool{
		Name:        "cos_wiki",
		Title:       "ContextOS wiki",
		Description: "Read the auto-synced .cos/wiki/ router (README.md), file-map.md, dependencies.md, or a module page (modules/<name>.md, with AI summary or staleness notice).",
		Annotations: readOnlyAnnotations("ContextOS wiki"),
	}, e.toolWiki)

	mcp.AddTool(srv, &mcp.Tool{
		Name:        "cos_save_wiki_summary",
		Title:       "ContextOS save wiki summary",
		Description: "Save a concise plain-English AI module summary to .cos/wiki/summaries/ and index it into memory_fts so future cos_context and local lookups stay accurate.",
		Annotations: writeAnnotations("ContextOS save wiki summary"),
	}, e.toolSaveWikiSummary)

	mcp.AddTool(srv, &mcp.Tool{
		Name:        "cos_save_wiki_page",
		Title:       "ContextOS save wiki page",
		Description: "Save an AI-authored LLM Wiki core or concept page (architecture.md, conventions.md, decisions.md, concepts/<name>.md), index it into memory_fts, update index.md/log.md, and complete first-time bootstrap when architecture.md is saved.",
		Annotations: writeAnnotations("ContextOS save wiki page"),
	}, e.toolSaveWikiPage)

	mcp.AddTool(srv, &mcp.Tool{
		Name:        "cos_handoff",
		Title:       "ContextOS handoff",
		Description: "Save a session handoff (focus, next, blockers, summary, files) for the next AI session at 0 AI tokens. Persisted across restarts and pinned into .cos/wiki/NOW.md and the cos_context Project Briefing until replaced or cleared with clear=true. Call before ending a session or pausing mid-task.",
		Annotations: writeAnnotations("ContextOS handoff"),
	}, e.toolHandoff)
}

// ----- cos_handoff -----

func (e *engine) toolHandoff(ctx context.Context, req *mcp.CallToolRequest, in handoffInput) (*mcp.CallToolResult, any, error) {
	unlock, err := e.lockReadyForSession(ctx, req.Session)
	if err != nil {
		return errorResult(err.Error()), nil, nil
	}
	defer unlock()

	if in.Clear {
		if err := memory.ClearHandoff(e.cosDir); err != nil {
			return errorResult(err.Error()), nil, nil
		}
		if _, err := wiki.UpdateNow(ctx, e.db, e.repoRoot); err != nil {
			return errorResult("handoff cleared but NOW.md refresh failed: " + err.Error()), nil, nil
		}
		return textResult("Cleared session handoff and refreshed .cos/wiki/NOW.md."), nil, nil
	}

	h := memory.Handoff{
		Focus:    in.Focus,
		Next:     in.Next,
		Blockers: in.Blockers,
		Summary:  in.Summary,
		Files:    in.Files,
	}
	if err := memory.SaveHandoff(e.cosDir, h); err != nil {
		return errorResult(err.Error()), nil, nil
	}
	// Refresh NOW.md immediately so both cos_context and CLI cos ask brief the next session.
	if _, err := wiki.UpdateNow(ctx, e.db, e.repoRoot); err != nil {
		return errorResult("handoff saved but NOW.md refresh failed: " + err.Error()), nil, nil
	}
	saved := memory.LoadHandoff(e.cosDir)
	var sb strings.Builder
	sb.WriteString("Saved session handoff (0 AI tokens) and updated .cos/wiki/NOW.md.\nThe next session's cos_context Project Briefing will lead with this handoff until replaced or clear=true.")
	if saved != nil {
		if saved.Focus != "" {
			sb.WriteString("\nFocus: " + saved.Focus)
		}
		if saved.Next != "" {
			sb.WriteString("\nNext: " + saved.Next)
		}
	}
	return textResult(sb.String()), nil, nil
}

// ----- cos_context -----

func (e *engine) toolContext(ctx context.Context, req *mcp.CallToolRequest, in contextInput) (*mcp.CallToolResult, any, error) {
	unlock, err := e.lockReadyForSession(ctx, req.Session)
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
	built, err := compiler.BuildContextWithOptions(ctx, e.db, e.repoRoot, e.branch.ID, compileQuery, budget, in.IncludeCode, compiler.BuildOptions{
		SessionID: in.SessionID,
		Source:    "mcp",
	})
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
	_ = e.db.RecordTokenSavings(ctx, "mcp", built.UsedTokens, built.BaselineTokens)
	fmt.Fprintf(&sb, "baseline_tokens: %d\n", built.BaselineTokens)
	fmt.Fprintf(&sb, "touched_files: %d\n", built.TouchedFiles)
	fmt.Fprintf(&sb, "saved_pct: %.1f\n", built.SavedPercent)
	fmt.Fprintf(&sb, "skipped_count: %d\n", skipped)
	fmt.Fprintf(&sb, "context_items: %d\n", len(built.Packed))
	fmt.Fprintf(&sb, "matched_anchors: %d\n", len(built.Anchors))
	switch {
	case len(built.Anchors) > 0:
		sb.WriteString("match_status: matched\n")
	case len(built.GrepHits) > 0:
		fmt.Fprintf(&sb, "match_status: grep_only (%d text hit(s))\n", len(built.GrepHits))
	default:
		sb.WriteString("match_status: no_code_match (briefing/notes only; no unrelated files added)\n")
	}
	fmt.Fprintf(&sb, "response_style: %s\n", compiler.ResponseStyleHint(query))
	if hint := e.wikiMaintenanceHintLocked(); hint != "" {
		sb.WriteString(hint + "\n")
	}
	sb.WriteString("\n")
	sb.WriteString(built.Prompt)
	return textResult(sb.String()), nil, nil
}

// ----- cos_blast_radius -----

func (e *engine) toolBlastRadius(ctx context.Context, req *mcp.CallToolRequest, in blastInput) (*mcp.CallToolResult, any, error) {
	unlock, err := e.lockReadyForSession(ctx, req.Session)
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
	bt := graph.ResolveBlastTarget(e.cg, target)
	if bt.FileID == 0 && len(bt.SymbolIDs) == 0 {
		return errorResult(fmt.Sprintf("target %q not found in index", target)), nil, nil
	}
	var sb strings.Builder
	if bt.FileID != 0 {
		impact := e.cg.BlastRadius(bt.FileID, depth)
		fmt.Fprintf(&sb, "Blast radius for %s (depth %d)\n", bt.FilePath, depth)
		writeImpactSection(&sb, "Direct callers (depth 1)", filterDepth(impact, true))
		writeImpactSection(&sb, "Transitive callers (depth 2+)", filterDepth(impact, false))
		var tests []graph.ImpactNode
		for _, n := range impact {
			if n.IsTest {
				tests = append(tests, n)
			}
		}
		writeImpactSection(&sb, "Related test files", tests)
		return textResult(sb.String()), nil, nil
	}

	syms := e.cg.SymbolBlastRadius(bt.SymbolIDs, depth)
	if len(syms) == 0 {
		impact := e.cg.FileBlastRadiusMulti(bt.SourceFileIDs(e.cg), depth)
		fmt.Fprintf(&sb, "Blast radius for %s (symbol, depth %d)\n", bt.Label, depth)
		sb.WriteString("(no resolved call-edge callers; showing file-level dependents)\n")
		writeImpactSection(&sb, "Direct callers (depth 1)", filterDepth(impact, true))
		writeImpactSection(&sb, "Transitive callers (depth 2+)", filterDepth(impact, false))
		var tests []graph.ImpactNode
		for _, n := range impact {
			if n.IsTest {
				tests = append(tests, n)
			}
		}
		writeImpactSection(&sb, "Related test files", tests)
		return textResult(sb.String()), nil, nil
	}

	fmt.Fprintf(&sb, "Blast radius for %s (symbol, depth %d)\n", bt.Label, depth)
	if len(bt.SymbolIDs) == 1 {
		if s, ok := e.cg.SymbolsByID[bt.SymbolIDs[0]]; ok {
			fmt.Fprintf(&sb, "Defined at %s:%d\n", bt.FilePath, s.StartLine)
		}
	}
	writeSymbolImpactSection(&sb, "Direct callers (depth 1)", filterSymbolDepth(syms, true))
	writeSymbolImpactSection(&sb, "Transitive callers (depth 2+)", filterSymbolDepth(syms, false))
	var tests []graph.SymbolImpactNode
	for _, n := range syms {
		if n.IsTest {
			tests = append(tests, n)
		}
	}
	writeSymbolImpactSection(&sb, "Related test files", tests)
	return textResult(sb.String()), nil, nil
}

func filterDepth(nodes []graph.ImpactNode, depthOne bool) []graph.ImpactNode {
	var out []graph.ImpactNode
	for _, n := range nodes {
		if (n.Depth == 1) == depthOne {
			out = append(out, n)
		}
	}
	return out
}

func filterSymbolDepth(nodes []graph.SymbolImpactNode, depthOne bool) []graph.SymbolImpactNode {
	var out []graph.SymbolImpactNode
	for _, n := range nodes {
		if (n.Depth == 1) == depthOne {
			out = append(out, n)
		}
	}
	return out
}

func writeSymbolImpactSection(sb *strings.Builder, title string, nodes []graph.SymbolImpactNode) {
	fmt.Fprintf(sb, "\n%s:\n", title)
	if len(nodes) == 0 {
		sb.WriteString("  (none)\n")
		return
	}
	for _, n := range nodes {
		fmt.Fprintf(sb, "  [%d] %s:%d  %s\n", n.Depth, n.Path, n.Line, n.Name)
	}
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
	unlock, err := e.lockReadyForSession(ctx, req.Session)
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
	unlock, err := e.lockReadyForSession(ctx, req.Session)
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
		if hits, err := e.db.SearchSymbolsFTSOnBranch(ctx, e.branch.ID, query, limit); err == nil {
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
		litTerms := compiler.DetectLiteralTerms(query)
		if len(rows) == 0 || len(litTerms) > 0 {
			if len(litTerms) == 0 {
				litTerms = []string{query}
			}
			if gh := compiler.SmartGrep(ctx, e.repoRoot, litTerms, 10); len(gh) > 0 {
				sb.WriteString("Exact text (grep fallback):\n")
				for _, h := range gh {
					fmt.Fprintf(&sb, "  %s:%d  %s\n", h.Path, h.Line, h.Snippet)
				}
				sb.WriteString("\n")
			}
		}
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
	unlock, err := e.lockReadyForSession(ctx, req.Session)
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
	unlock, err := e.lockReadyForSession(ctx, req.Session)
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
	kind, err := memory.NormalizeDecisionKind(in.Kind)
	if err != nil {
		return errorResult(err.Error()), nil, nil
	}
	if _, err := memory.WriteDecision(ctx, e.db, e.cosDir, memory.DecisionInput{
		Slug:       slug,
		Kind:       kind,
		Title:      title,
		Body:       body,
		TargetPath: targetPath,
		Source:     "ai",
		Status:     "active",
	}); err != nil {
		return errorResult(err.Error()), nil, nil
	}
	relPath := ".cos/memory/decisions/" + slug + ".md"
	label := "Saved decision: "
	if kind == "rejected" {
		label = "Saved rejected approach: "
	}
	return textResult(label + relPath + "\nTitle: " + title), nil, nil
}

// ----- cos_status -----

func (e *engine) toolStatus(ctx context.Context, req *mcp.CallToolRequest, in statusInput) (*mcp.CallToolResult, any, error) {
	unlock, err := e.lockReadyForSession(ctx, req.Session)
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
	if wiki.NeedsBootstrap(e.repoRoot) {
		fmt.Fprintf(&sb, "wiki_bootstrap: pending (call cos_wiki README.md or /cos_bootstrap for paced one-time bootstrap)\n")
	} else {
		fmt.Fprintf(&sb, "wiki_bootstrap: complete\n")
	}
	if stale := wiki.StaleModules(e.repoRoot, 2); len(stale) > 0 {
		fmt.Fprintf(&sb, "wiki_stale_modules: next %s (update slowly via cos_save_wiki_summary)\n", strings.Join(moduleNames(stale), ", "))
	} else {
		fmt.Fprintf(&sb, "wiki_stale_modules: 0 (up to date)\n")
	}
	if ws, werr := e.db.GetWeeklyTokenSavings(ctx, 0); werr == nil && ws.SavedTokens > 0 {
		fmt.Fprintf(&sb, "weekly_tokens_saved: %d (%.0f%% across %d queries, last 7d)\n", ws.SavedTokens, ws.SavedPct, ws.Queries)
	} else {
		fmt.Fprintf(&sb, "weekly_tokens_saved: 0\n")
	}
	if latest := cachedUpdateAvailable(ctx, ServerVersion); latest != "" {
		fmt.Fprintf(&sb, "update_available: %s (current v%s) — run 'cos update'\n", latest, ServerVersion)
	}
	return textResult(strings.TrimRight(sb.String(), "\n")), nil, nil
}

// ----- cos_web_chats -----

func (e *engine) toolWebChats(ctx context.Context, req *mcp.CallToolRequest, in webChatsInput) (*mcp.CallToolResult, any, error) {
	unlock, err := e.lockReadyForSession(ctx, req.Session)
	if err != nil {
		return errorResult(err.Error()), nil, nil
	}
	defer unlock()

	if sid := strings.TrimSpace(in.SessionID); sid != "" {
		st, ok, gerr := e.db.GetConversationState(ctx, sid)
		if gerr != nil {
			return errorResult(gerr.Error()), nil, nil
		}
		if !ok {
			return errorResult("No saved web AI chat found for session_id: " + sid), nil, nil
		}
		var sb strings.Builder
		fmt.Fprintf(&sb, "Web AI Chat: %s\n", st.Topic)
		fmt.Fprintf(&sb, "source: %s\n", st.Source)
		fmt.Fprintf(&sb, "session_id: %s\n", st.ConversationID)
		if st.UpdatedAt > 0 {
			fmt.Fprintf(&sb, "updated: %s\n", time.UnixMilli(st.UpdatedAt).Format("2006-01-02 15:04"))
		}
		if len(st.ActiveFiles) > 0 {
			sb.WriteString("active_files:\n")
			for _, f := range st.ActiveFiles {
				fmt.Fprintf(&sb, "  - %s\n", f)
			}
		}
		if len(st.ActiveSymbols) > 0 {
			sb.WriteString("active_symbols:\n")
			for _, s := range st.ActiveSymbols {
				fmt.Fprintf(&sb, "  - %s\n", s)
			}
		}
		if len(st.ActiveMemory) > 0 {
			fmt.Fprintf(&sb, "active_memory_ids: %s\n", strings.Join(st.ActiveMemory, ", "))
		}
		sb.WriteString("Next: call cos_context with this topic/files (and optionally pass session_id to continue its working set).")
		return textResult(sb.String()), nil, nil
	}

	limit := in.Limit
	if limit <= 0 {
		limit = 15
	}
	if limit > 50 {
		limit = 50
	}
	chats, lerr := e.db.ListConversationStates(ctx, "web", limit)
	if lerr != nil {
		return errorResult(lerr.Error()), nil, nil
	}
	if len(chats) == 0 {
		return textResult("No saved web AI extension chats found in .cos/index.db yet."), nil, nil
	}
	var sb strings.Builder
	sb.WriteString("Saved web AI extension chats (newest first):\n")
	for i, c := range chats {
		when := ""
		if c.UpdatedAt > 0 {
			when = time.UnixMilli(c.UpdatedAt).Format("2006-01-02 15:04")
		}
		topic := strings.TrimSpace(c.Topic)
		if topic == "" {
			topic = "(untitled)"
		}
		fmt.Fprintf(&sb, "%d. [%s] %s (%s · %d files)\n   session_id: %s\n", i+1, c.Source, topic, when, len(c.ActiveFiles), c.ConversationID)
	}
	sb.WriteString("Ask the user which chat to load, then call cos_web_chats with that session_id.")
	return textResult(sb.String()), nil, nil
}

// ----- cos_wiki -----

func (e *engine) toolWiki(ctx context.Context, req *mcp.CallToolRequest, in wikiInput) (*mcp.CallToolResult, any, error) {
	unlock, err := e.lockReadyForSession(ctx, req.Session)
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
	if strings.HasPrefix(page, "modules/") && strings.HasSuffix(page, ".md") {
		slug := strings.TrimSuffix(strings.TrimPrefix(page, "modules/"), ".md")
		if summary, updated, ok := wiki.LoadModuleSummary(e.repoRoot, slug); ok {
			text += "\n\n---\n## AI Summary\n" + summary
			if updated != "" {
				text += "\n\n_Last AI update: " + updated + "_"
			}
			text += "\n"
		} else {
			text += "\n\n---\n_" + wiki.FormatWikiStaleness(e.repoRoot) + "_\n"
		}
	}
	if (page == "README.md" || page == "index.md") && wiki.NeedsBootstrap(e.repoRoot) {
		text += wiki.BootstrapInstructions(e.repoRoot)
	}
	if len(text) > 16*1024 {
		text = text[:16*1024] + "\n... [trimmed]"
	}
	return textResult(text), nil, nil
}

// ----- cos_save_wiki_summary -----

func (e *engine) toolSaveWikiSummary(ctx context.Context, req *mcp.CallToolRequest, in saveWikiSummaryInput) (*mcp.CallToolResult, any, error) {
	unlock, err := e.lockReadyForSession(ctx, req.Session)
	if err != nil {
		return errorResult(err.Error()), nil, nil
	}
	defer unlock()
	mod := strings.TrimSpace(in.Module)
	sum := strings.TrimSpace(in.Summary)
	if mod == "" || sum == "" {
		return errorResult("module and summary are required"), nil, nil
	}
	if strings.Contains(mod, "..") || strings.Contains(mod, `\`) {
		return errorResult("invalid module name"), nil, nil
	}
	relPath, err := wiki.SaveModuleSummary(ctx, e.db, e.repoRoot, mod, sum, "mcp", "")
	if err != nil {
		return errorResult(err.Error()), nil, nil
	}
	return textResult("Saved wiki summary: " + relPath), nil, nil
}

// ----- cos_save_wiki_page -----

func (e *engine) toolSaveWikiPage(ctx context.Context, req *mcp.CallToolRequest, in saveWikiPageInput) (*mcp.CallToolResult, any, error) {
	unlock, err := e.lockReadyForSession(ctx, req.Session)
	if err != nil {
		return errorResult(err.Error()), nil, nil
	}
	defer unlock()
	relPath, err := wiki.SaveWikiPage(ctx, e.db, e.repoRoot, in.Page, in.Content, "mcp", "")
	if err != nil {
		return errorResult(err.Error()), nil, nil
	}
	return textResult("Saved wiki page: " + relPath), nil, nil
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
