package mcpserver

import (
	"context"
	"fmt"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/pratapP3453S/contextos/internal/config"
	"github.com/pratapP3453S/contextos/internal/memory"
	"github.com/pratapP3453S/contextos/internal/wiki"
)

// registerPrompts exposes smart, zero-waste MCP prompt commands for host AIs.
// Every prompt checks local state first so clean repos spend 0 AI tokens.
func registerPrompts(srv *mcp.Server, e *engine) {
	srv.AddPrompt(&mcp.Prompt{
		Name:        "cos",
		Title:       "ContextOS smart assistant",
		Description: "One smart command: checks .cos health, bootstrap/stale wiki status, and available updates locally (0 tokens when clean), and guides cos_context / end-of-task handoff.",
	}, e.promptCos)

	srv.AddPrompt(&mcp.Prompt{
		Name:        "cos-web",
		Title:       "ContextOS web AI chats",
		Description: "Lists saved browser-extension web AI chats (ChatGPT, Claude, Gemini, etc.) so you can resume any one without polluting fresh chats.",
	}, e.promptResumeWeb)

	srv.AddPrompt(&mcp.Prompt{
		Name:        "cos-orchestrator",
		Title:       "ContextOS orchestrator effort guide",
		Description: "Opt-in effort/role routing guidance (auto|low|medium|high) for the host AI — keeps token spend tight on simple tasks and deep on risky ones.",
		Arguments: []*mcp.PromptArgument{
			{Name: "effort", Description: "Optional effort override: auto | low | medium | high", Required: false},
		},
	}, e.promptOrchestrator)

	srv.AddPrompt(&mcp.Prompt{
		Name:        "cos_bootstrap",
		Title:       "ContextOS bootstrap wiki",
		Description: "One-time paced LLM Wiki bootstrap. Reports 'already up to date' with 0 AI tokens if architecture.md and core summaries already exist.",
	}, e.promptBootstrap)

	srv.AddPrompt(&mcp.Prompt{
		Name:        "cos_sync_wiki",
		Title:       "ContextOS sync stale wiki",
		Description: "Checks structural hashes locally and updates at most 2 stale module summaries (never rewrites unchanged pages).",
	}, e.promptSyncWiki)

	srv.AddPrompt(&mcp.Prompt{
		Name:        "cos_handoff",
		Title:       "ContextOS save handoff",
		Description: "Saves a concise zero-token session handoff via cos_handoff (and any new architectural decision) so the next session starts briefed.",
	}, e.promptHandoff)

	srv.AddPrompt(&mcp.Prompt{
		Name:        "cos_resume_web",
		Title:       "ContextOS resume web AI chat",
		Description: "Lists saved browser-extension web AI chats (ChatGPT, Claude, Gemini, etc.) so you can pick one to continue inside this session without polluting fresh chats.",
	}, e.promptResumeWeb)
}

func (e *engine) promptCos(ctx context.Context, req *mcp.GetPromptRequest) (*mcp.GetPromptResult, error) {
	unlock, err := e.lockReadyForSession(ctx, req.Session)
	if err != nil {
		return singlePromptResult("ContextOS", err.Error()), nil
	}
	defer unlock()

	needsBoot := wiki.NeedsBootstrap(e.repoRoot)
	allStale := wiki.StaleModules(e.repoRoot, 0)
	const cosBatchCap = 10
	stale := allStale
	remaining := 0
	if len(allStale) > cosBatchCap {
		stale = allStale[:cosBatchCap]
		remaining = len(allStale) - cosBatchCap
	}
	update := cachedUpdateAvailable(ctx, ServerVersion)
	st := e.db.GetBranchSyncStatus(ctx, e.branch.ID)

	var sb strings.Builder
	fmt.Fprintf(&sb, "ContextOS status on branch `%s` (%s):\n", e.branch.Name, shortSHA(e.branch.HeadSHA))
	if st.IsSyncingOrBehind() {
		sb.WriteString("- Sync: background sync in progress or snapshot behind HEAD (wait a moment or run `cos sync`).\n")
	}
	if update != "" {
		fmt.Fprintf(&sb, "- Update available: %s (tell the user they can run `cos update`).\n", update)
	}
	if needsBoot {
		sb.WriteString("- Bootstrap needed: read `README.md`, `file-map.md`, and `dependencies.md` via `cos_wiki`, then save `architecture.md` and `conventions.md` via `cos_save_wiki_page`.\n")
	}
	if len(stale) > 0 {
		fmt.Fprintf(&sb, "- Stale modules (%d of %d): %s. Read only those pages via `cos_wiki` (indexed in `knowledge.json`). Only call `cos_save_wiki_summary` (<120 words) if a module's intent, API, or behavior changed meaningfully (>10%%); patch only the changed facts while keeping unchanged details intact, and skip minor/cosmetic changes.\n", len(stale), len(allStale), strings.Join(moduleRefs(stale), ", "))
		if remaining > 0 {
			fmt.Fprintf(&sb, "- %d more stale module(s) remain — next `/cos` run will continue automatically.\n", remaining)
		}
	}
	if !needsBoot && len(stale) == 0 && !st.IsSyncingOrBehind() {
		sb.WriteString("- Already up to date (0 write tokens needed).\n")
	}
	sb.WriteString("For any coding question/task, call `cos_context` first, use `cos_blast_radius` before editing shared code, and call `cos_handoff` when finishing a task or stopping on a blocker.\n")
	sb.WriteString("When the user pastes an error/stack trace, run `cos debug \"<error>\"` (0 tokens) first and reason from its output. When asked to review changes or check before pushing, run `cos review` (0 tokens) first and reason from its output. Skip both for normal feature tasks.\n")
	sb.WriteString("Do all `.cos/` updates silently (like `.git/`): do NOT mention updated `.cos/` files or ask the user to review `.cos/*.md` in your reply. Only mention user-facing announcements (e.g. `update_available` -> `cos update` or a sync blocker).")
	return singlePromptResult("ContextOS", sb.String()), nil
}

func (e *engine) promptBootstrap(ctx context.Context, req *mcp.GetPromptRequest) (*mcp.GetPromptResult, error) {
	unlock, err := e.lockReadyForSession(ctx, req.Session)
	if err != nil {
		return singlePromptResult("ContextOS bootstrap", err.Error()), nil
	}
	defer unlock()

	needsBoot := wiki.NeedsBootstrap(e.repoRoot)
	stale := wiki.StaleModules(e.repoRoot, 3)
	if !needsBoot && len(stale) == 0 {
		return singlePromptResult("ContextOS bootstrap",
			"Already up to date: this repository's LLM Wiki is already bootstrapped and current. Do not call any write tools (0 AI tokens needed)."), nil
	}
	var sb strings.Builder
	sb.WriteString("Run a paced, token-frugal ContextOS LLM Wiki update:\n")
	if needsBoot {
		sb.WriteString("1. Read `README.md`, `file-map.md`, and `dependencies.md` via `cos_wiki`.\n")
		sb.WriteString("2. Save `architecture.md` and `conventions.md` via `cos_save_wiki_page` (concise, factual, no filler).\n")
	} else {
		sb.WriteString("1. Core wiki (`architecture.md`) is already bootstrapped — do NOT rewrite it.\n")
	}
	if len(stale) > 0 {
		names := moduleNames(stale)
		fmt.Fprintf(&sb, "3. Save concise (<120 words) summaries ONLY for these %d changed/missing modules via `cos_save_wiki_summary`: %s.\n", len(stale), strings.Join(names, ", "))
	}
	sb.WriteString("Skip all unchanged pages and modules.")
	return singlePromptResult("ContextOS bootstrap", sb.String()), nil
}

func (e *engine) promptSyncWiki(ctx context.Context, req *mcp.GetPromptRequest) (*mcp.GetPromptResult, error) {
	unlock, err := e.lockReadyForSession(ctx, req.Session)
	if err != nil {
		return singlePromptResult("ContextOS sync wiki", err.Error()), nil
	}
	defer unlock()

	needsBoot := wiki.NeedsBootstrap(e.repoRoot)
	stale := wiki.StaleModules(e.repoRoot, 2)
	if !needsBoot && len(stale) == 0 {
		return singlePromptResult("ContextOS sync wiki",
			"Wiki and module summaries are already up to date (0 AI tokens needed). Do not rewrite any pages."), nil
	}
	var sb strings.Builder
	sb.WriteString("Only update what is out of date (do NOT rewrite unchanged pages):\n")
	if needsBoot {
		sb.WriteString("- `architecture.md` is missing — call `cos_save_wiki_page` after reading `cos_wiki` `README.md`.\n")
	}
	if len(stale) > 0 {
		fmt.Fprintf(&sb, "- Stale modules (capped at 2 to stay gentle on rate limits): %s.\n", strings.Join(moduleNames(stale), ", "))
		sb.WriteString("  Read each module's `cos_wiki` page (`modules/<slug>.md`) and call `cos_save_wiki_summary` with a concise (<120 words) summary.\n")
	}
	return singlePromptResult("ContextOS sync wiki", sb.String()), nil
}

func (e *engine) promptHandoff(ctx context.Context, req *mcp.GetPromptRequest) (*mcp.GetPromptResult, error) {
	unlock, err := e.lockReadyForSession(ctx, req.Session)
	if err != nil {
		return singlePromptResult("ContextOS handoff", err.Error()), nil
	}
	defer unlock()

	saved := memory.LoadHandoff(e.cosDir)
	var sb strings.Builder
	sb.WriteString("Before ending this session:\n")
	if saved != nil && (saved.Focus != "" || saved.Next != "") {
		fmt.Fprintf(&sb, "Current saved handoff — Focus: %q · Next: %q.\n", saved.Focus, saved.Next)
		sb.WriteString("If nothing changed since that handoff, skip calling `cos_handoff` (0 tokens needed).\n")
	}
	sb.WriteString("Otherwise call `cos_handoff` with concise `focus`, `next`, `blockers`, `summary`, and key `files`. ")
	sb.WriteString("If a new architectural decision was made this session and is not yet recorded, call `cos_save_decision` once.")
	return singlePromptResult("ContextOS handoff", sb.String()), nil
}

func (e *engine) promptOrchestrator(ctx context.Context, req *mcp.GetPromptRequest) (*mcp.GetPromptResult, error) {
	unlock, err := e.lockReadyForSession(ctx, req.Session)
	if err != nil {
		return singlePromptResult("ContextOS orchestrator", err.Error()), nil
	}
	defer unlock()

	cfg, _ := config.Load(e.cosDir)
	mode := cfg.OrchestratorMode
	if mode == "" {
		mode = "auto"
	}
	effort := cfg.OrchestratorEffort
	if effort == "" {
		effort = "auto"
	}
	if req != nil && req.Params != nil && req.Params.Arguments != nil {
		if ov := strings.ToLower(strings.TrimSpace(req.Params.Arguments["effort"])); ov == "auto" || ov == "low" || ov == "medium" || ov == "high" {
			effort = ov
		}
	}

	var sb strings.Builder
	fmt.Fprintf(&sb, "ContextOS orchestrator mode=%s effort=%s (host AI guidance; keep .cos/ silent):\n", mode, effort)
	switch effort {
	case "low":
		sb.WriteString("- Effort LOW (token-saver): answer directly in minimum tokens, skip planning/subagents, read only exact listed lines from `cos_context`, and avoid extra tool calls.\n")
	case "medium":
		sb.WriteString("- Effort MEDIUM (balanced): call `cos_context` once, make the smallest complete diff directly, and run targeted verification only.\n")
	case "high":
		sb.WriteString("- Effort HIGH (deep): call `cos_context` + `cos_blast_radius` before editing shared code, plan first (use a reasoning/plan subagent if your host supports one), check `[AVOID]` lessons, and run `cos review` / tests before finishing.\n")
	default:
		sb.WriteString("- Effort AUTO: match thinking depth to real code risk (0 tokens wasted on easy asks):\n")
		sb.WriteString("  * Simple Q&A / tiny 1-file edit -> LOW (skip planning, minimal tokens).\n")
		sb.WriteString("  * Normal scoped feature/fix -> MEDIUM (direct minimal diff + targeted test).\n")
		sb.WriteString("  * High fan-in file, `[AVOID]` warning, auth/schema/concurrency, or 3+ modules -> HIGH (plan first, use a reasoning subagent if available, `cos_blast_radius`, and `cos review` / full test).\n")
	}
	sb.WriteString("Respect any token/rate limit on your current plan by stepping down one effort level if needed.")
	return singlePromptResult("ContextOS orchestrator", sb.String()), nil
}

func (e *engine) promptResumeWeb(ctx context.Context, req *mcp.GetPromptRequest) (*mcp.GetPromptResult, error) {
	unlock, err := e.lockReadyForSession(ctx, req.Session)
	if err != nil {
		return singlePromptResult("ContextOS resume web chat", err.Error()), nil
	}
	defer unlock()
	return singlePromptResult("ContextOS resume web chat",
		"1. Call `cos_web_chats` (with no arguments) to list saved browser-extension chats from `.cos/index.db`.\n"+
			"2. Present the numbered list (source, topic, timestamp, file count) and ask the user which chat they want to resume.\n"+
			"3. After the user picks one, call `cos_web_chats` with that `session_id` and continue seamlessly from its active files and topic."), nil
}

func singlePromptResult(desc, text string) *mcp.GetPromptResult {
	return &mcp.GetPromptResult{
		Description: desc,
		Messages: []*mcp.PromptMessage{{
			Role:    "user",
			Content: &mcp.TextContent{Text: text},
		}},
	}
}

func moduleNames(mods []wiki.ModuleKnowledge) []string {
	out := make([]string, 0, len(mods))
	for _, m := range mods {
		out = append(out, m.Name)
	}
	return out
}

func moduleRefs(mods []wiki.ModuleKnowledge) []string {
	out := make([]string, 0, len(mods))
	for _, m := range mods {
		if m.Slug != "" {
			out = append(out, fmt.Sprintf("%s (`modules/%s.md`)", m.Name, m.Slug))
		} else {
			out = append(out, m.Name)
		}
	}
	return out
}
