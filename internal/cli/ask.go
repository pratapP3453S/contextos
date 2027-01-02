package cli

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/pratapP3453S/contextos/internal/attach"
	"github.com/pratapP3453S/contextos/internal/compiler"
	"github.com/pratapP3453S/contextos/internal/config"
	"github.com/pratapP3453S/contextos/internal/graph"
	"github.com/pratapP3453S/contextos/internal/llm"
	"github.com/pratapP3453S/contextos/internal/memory"
	"github.com/pratapP3453S/contextos/internal/orchestrator"
	"github.com/pratapP3453S/contextos/internal/parser"
	"github.com/pratapP3453S/contextos/internal/store"
	"github.com/pratapP3453S/contextos/internal/verify"
	"github.com/pratapP3453S/contextos/internal/wiki"
	"github.com/spf13/cobra"
)

// AskEventFunc receives real structured progress events during RunAsk.
type AskEventFunc func(stage, status, label, detail string, tokens int, elapsedMs int64)

// AskOptions configures one ask flow.
type AskOptions struct {
	Repo             string
	Query            string
	DryRun           bool
	Budget           int
	Continue         bool
	ConversationID   string
	ParentConvID     string
	ParentMessageID  string
	AnchorExcerpt    string
	Provider         string
	Model            string
	Role             string
	OrchestratorMode string // auto | off
	JSON             bool
	Retry            bool
	Attachments      []attach.Attachment
	AmendDraft       string                // non-empty = delta-only continuation (skips full repo context)
	ReuseCompiled    *compiler.BuildResult // non-nil = skip local AST/graph/knapsack recomputation
	OnChunk          llm.StreamFunc
	OnEvent          AskEventFunc
	In               io.Reader
	Out              io.Writer
}

// AskResult is the outcome of one ask flow.
type AskResult struct {
	ConversationID   string                   `json:"conversation_id"`
	UserMessageID    string                   `json:"user_message_id,omitempty"`
	Answer           string                   `json:"answer"`
	Provider         string                   `json:"provider"`
	Model            string                   `json:"model"`
	InTokens         int                      `json:"in_tokens"`
	OutTokens        int                      `json:"out_tokens"`
	LatencyMs        int64                    `json:"latency_ms"`
	UsedTokens       int                      `json:"used_tokens"`
	Budget           int                      `json:"budget"`
	BaselineTokens   int                      `json:"baseline_tokens,omitempty"`
	TouchedFiles     int                      `json:"touched_files,omitempty"`
	SavedPercent     float64                  `json:"saved_percent"`
	Prompt           string                   `json:"-"`
	Compiled         *compiler.BuildResult    `json:"-"`
	ContextItems     int                      `json:"context_items"`
	ContextPill      string                   `json:"-"`
	Steps            []orchestrator.StepTrace `json:"steps,omitempty"`
	ReasoningSummary string                   `json:"reasoning_summary,omitempty"`
	Warnings         []string                 `json:"warnings,omitempty"`
}

func newAskCmd() *cobra.Command {
	var opts AskOptions
	cmd := &cobra.Command{
		Use:   "ask <query>",
		Short: "Ask AI using a small compiled context",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			repo, err := resolveRepo()
			if err != nil {
				return err
			}
			opts.Repo = repo
			opts.Query = args[0]
			res, err := RunAsk(cmd.Context(), opts)
			if err != nil {
				return err
			}
			if opts.JSON {
				b, _ := json.MarshalIndent(res, "", "  ")
				fmt.Println(string(b))
			}
			return nil
		},
	}
	cmd.Flags().BoolVar(&opts.DryRun, "dry-run", false, "print compiled prompt without calling AI")
	cmd.Flags().IntVar(&opts.Budget, "budget", 0, "token budget override")
	cmd.Flags().BoolVar(&opts.Continue, "continue", false, "continue the most recent conversation")
	cmd.Flags().StringVar(&opts.Provider, "provider", "", "provider override (gemini|anthropic|openai|mock)")
	cmd.Flags().StringVar(&opts.Role, "role", "", "explicit role for orchestrator (plan|implement|review|quick|default)")
	cmd.Flags().StringVar(&opts.Model, "model", "", "model override")
	cmd.Flags().BoolVar(&opts.JSON, "json", false, "print JSON output")
	cmd.Flags().BoolVar(&opts.Retry, "retry", false, "retry once when a proposed patch fails verification")
	return cmd
}

func defaultAskSystemPrompt(query string) string {
	return "You are ContextOS, a concise coding assistant. Use only the provided context. " +
		compiler.ResponseStyleHint(query) +
		" Always put the real repo-relative file path on fenced code blocks (e.g. ```ts path/to/file.ts)." +
		" When proposing code changes, end with one single line: INTENT: <under 15 words explaining why>."
}

// RunAsk compiles context, calls the provider, persists the turn and returns
// the result. Exported so the interactive shell can call it directly.
func RunAsk(ctx context.Context, opts AskOptions) (AskResult, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	out := opts.Out
	if out == nil {
		out = os.Stdout
	}
	var result AskResult

	cosDir := opts.Repo + "/.cos"
	cfg, err := config.Load(cosDir)
	if err != nil {
		return result, err
	}
	if opts.Budget > 0 {
		cfg.TokenBudget = opts.Budget
	}
	if opts.Provider != "" {
		cfg.Provider = opts.Provider
	}
	if opts.Model != "" {
		cfg.Model = opts.Model
	}

	db, err := openDB(opts.Repo)
	if err != nil {
		return result, err
	}
	defer db.Close()
	branch, err := currentBranchOrCreate(ctx, db)
	if err != nil {
		return result, err
	}

	emit := func(stage, status, label, detail string, tokens int, elapsedMs int64) {
		if opts.OnEvent != nil {
			opts.OnEvent(stage, status, label, detail, tokens, elapsedMs)
		}
	}
	var stageCalls []store.ToolCall
	recordStage := func(stage, status, detail string, elapsedMs int64) {
		stageCalls = append(stageCalls, store.ToolCall{
			ToolName:   "stage:" + stage,
			ResultText: detail,
			Status:     status,
			DurationMs: elapsedMs,
		})
	}

	var compiled compiler.BuildResult
	packStart := time.Now()
	switch {
	case opts.AmendDraft != "":
		compiled = compiler.BuildResult{
			Budget: cfg.TokenBudget,
			Prompt: "## Partial Draft (already generated)\n" + opts.AmendDraft + "\n\n## Added Requirement (apply ONLY this change cleanly, keep everything valid)\n" + opts.Query,
		}
		compiled.UsedTokens = compiler.CountTokens(compiled.Prompt).Tokens
		emit("pack", "done", "Delta amend", fmt.Sprintf("reusing draft · %d tok", compiled.UsedTokens), compiled.UsedTokens, 0)
		recordStage("amend", "ok", fmt.Sprintf("delta %d tok", compiled.UsedTokens), 0)
	case opts.ReuseCompiled != nil:
		compiled = *opts.ReuseCompiled
		// Append the updated task cleanly while reusing the already-packed context.
		if idx := strings.Index(compiled.Prompt, "\n## "); idx > 0 && strings.HasPrefix(compiled.Prompt, "## Task") {
			compiled.Prompt = "## Task\n" + opts.Query + "\n" + compiled.Prompt[idx:]
		} else {
			compiled.Prompt += "\n\n## Updated Task\n" + opts.Query
		}
		emit("pack", "done", "Reused cached context", fmt.Sprintf("%d / %d tok (0ms local)", compiled.UsedTokens, compiled.Budget), compiled.UsedTokens, 0)
		recordStage("cache", "ok", fmt.Sprintf("reused %d tok", compiled.UsedTokens), 0)
	default:
		searchQuery := opts.Query
		if opts.ConversationID != "" {
			if priorMsgs, merr := db.LoadMessagesWithInheritance(ctx, opts.ConversationID, 6); merr == nil {
				var priorUsers []string
				for _, pm := range priorMsgs {
					if pm.Role == "user" && strings.TrimSpace(pm.Content) != "" {
						priorUsers = append(priorUsers, pm.Content)
					}
				}
				searchQuery = compiler.FollowUpSearchQuery(opts.Query, priorUsers)
			}
		}
		emit("search", "running", "Searching index", searchQuery, 0, 0)
		compiled, err = compiler.BuildContextWithOptions(ctx, db, opts.Repo, branch.ID, searchQuery, cfg.TokenBudget, true, compiler.BuildOptions{
			SessionID: opts.ConversationID,
			Source:    "cli",
		})
		if err != nil {
			emit("search", "error", "Search failed", err.Error(), 0, time.Since(packStart).Milliseconds())
			return result, err
		}
		packMs := time.Since(packStart).Milliseconds()
		switch {
		case len(compiled.Anchors) > 0:
			anchorSummary := strings.Join(compiled.Anchors, ", ")
			if len(anchorSummary) > 120 {
				anchorSummary = anchorSummary[:117] + "…"
			}
			emit("search", "done", "Mapped symbols", anchorSummary, 0, packMs)
		case len(compiled.GrepHits) > 0:
			emit("search", "done", "Text matches only", fmt.Sprintf("%d grep hit(s) outside indexed symbols — no unrelated files added", len(compiled.GrepHits)), 0, packMs)
		default:
			emit("search", "done", "No direct code match", "briefing/notes only — no unrelated files added", 0, packMs)
		}
		packDetail := compiler.FormatSavings(compiled.UsedTokens, compiled.BaselineTokens, compiled.TouchedFiles, compiled.SavedPercent)
		emit("pack", "done", "Packing context", packDetail, compiled.UsedTokens, packMs)
		if len(compiled.Packed) > 0 {
			seenF := map[string]bool{}
			var fLines []string
			for _, p := range compiled.Packed {
				ref := p.Candidate.DisplayRef
				if idx := strings.Index(ref, ":"); idx > 0 {
					ref = ref[:idx]
				}
				if ref == "" || seenF[ref] {
					continue
				}
				seenF[ref] = true
				mode := p.IncludeMode
				if mode == "" {
					mode = "full"
				}
				fLines = append(fLines, fmt.Sprintf("%s|%s|%d", ref, mode, p.Tokens))
				if len(fLines) >= 8 {
					break
				}
			}
			if len(fLines) > 0 {
				emit("files", "done", "Context files", strings.Join(fLines, "\n"), len(compiled.Packed), packMs)
			}
		}
		recordStage("pack", "ok", packDetail, packMs)
	}
	if textBlocks := attach.FormatRelevantTextBlocks(opts.Attachments, opts.Query); textBlocks != "" {
		compiled.Prompt += "\n## Attached Documents\n" + textBlocks
		compiled.UsedTokens += compiler.CountTokens(textBlocks).Tokens
	}
	copiedCompiled := compiled
	result.Compiled = &copiedCompiled

	result.Prompt = compiled.Prompt
	result.UsedTokens = compiled.UsedTokens
	result.Budget = compiled.Budget
	result.BaselineTokens = compiled.BaselineTokens
	result.TouchedFiles = compiled.TouchedFiles
	result.SavedPercent = compiled.SavedPercent
	if !opts.DryRun {
		_ = db.RecordTokenSavings(ctx, "cli", compiled.UsedTokens, compiled.BaselineTokens)
	}
	result.ContextItems = len(compiled.Packed)
	result.ContextPill = fmt.Sprintf("context: %d items · %s", len(compiled.Packed), compiler.FormatSavings(compiled.UsedTokens, compiled.BaselineTokens, compiled.TouchedFiles, compiled.SavedPercent))

	if !opts.JSON {
		fmt.Fprintf(out, "Context: %d items | %s (budget %d)\n",
			len(compiled.Packed), compiler.FormatSavings(compiled.UsedTokens, compiled.BaselineTokens, compiled.TouchedFiles, compiled.SavedPercent), compiled.Budget)
		if opts.AmendDraft == "" && opts.ReuseCompiled == nil && len(compiled.Anchors) == 0 && len(compiled.GrepHits) == 0 {
			fmt.Fprintln(out, "Note: no direct symbol or file matched — using briefing/notes only (no unrelated files added).")
		}
	}
	if opts.DryRun {
		fmt.Fprintln(out, compiled.Prompt)
		return result, nil
	}

	// Load saved provider profiles when no explicit --provider override is passed.
	var savedProfiles []config.ProviderProfile
	if opts.Provider == "" {
		if ps, psErr := config.NewProviderStore(nil); psErr == nil {
			if list, lErr := ps.List(); lErr == nil {
				savedProfiles = list
			}
		}
	}

	// Conversation: reuse explicit ID, continue latest, or create new/sub-chat.
	var convID string
	title := opts.Query
	if len(title) > 60 {
		title = title[:60]
	}
	var prior []store.Message
	if opts.ConversationID != "" {
		if _, gerr := db.GetConversation(ctx, opts.ConversationID); gerr == nil {
			convID = opts.ConversationID
			prior, _ = db.LoadMessagesWithInheritance(ctx, convID, 12)
		}
	} else if opts.Continue {
		list, _ := db.ListConversations(ctx, 1)
		if len(list) > 0 {
			convID = list[0].ID
			prior, _ = db.LoadMessagesWithInheritance(ctx, convID, 12)
		}
	}

	// Resolve single provider (also used for streaming or patch retry).
	var provider llm.Provider
	if len(savedProfiles) > 0 {
		role := orchestrator.ClassifyTaskRole(opts.Query, opts.Role)
		if prof, ok := orchestrator.PickProfile(savedProfiles, role); ok {
			if secret, sErr := config.ResolveSecret(prof, nil); sErr == nil && secret != "" {
				if p, pErr := llm.NewProviderFromProfile(prof, secret); pErr == nil {
					provider = p
					cfg.Provider = prof.Provider
					if opts.Model == "" && prof.Model != "" {
						cfg.Model = prof.Model
					}
				}
			}
		}
	}
	if provider == nil {
		provider, err = llm.NewProvider(cfg)
		if err != nil {
			return result, err
		}
	}
	result.Provider = provider.Name()
	result.Model = cfg.Model

	// Optional 2-pass prompt sharpener: runs ONLY on fresh zero-anchor prompts when auto is enabled.
	if opts.AmendDraft == "" && opts.ReuseCompiled == nil && !opts.DryRun && cfg.PromptEnhancer == "auto" && len(compiled.Anchors) == 0 {
		enhProvider, enhModel := provider, cfg.Model
		if len(savedProfiles) > 0 {
			if qp, ok := orchestrator.PickProfile(savedProfiles, orchestrator.RoleQuick); ok {
				if sec, serr := config.ResolveSecret(qp, nil); serr == nil && sec != "" {
					if p, perr := llm.NewProviderFromProfile(qp, sec); perr == nil {
						enhProvider, enhModel = p, qp.Model
					}
				}
			}
		}
		enhStart := time.Now()
		emit("enhance", "running", "Sharpening query", opts.Query, 0, 0)
		if eq, ok := compiler.EnhanceQuery(ctx, enhProvider, enhModel, opts.Repo, opts.Query); ok {
			sharpQuery := strings.TrimSpace(eq.Query + " " + strings.Join(eq.Targets, " "))
			if rebuilt, rerr := compiler.BuildContext(ctx, db, opts.Repo, branch.ID, sharpQuery, cfg.TokenBudget); rerr == nil && len(rebuilt.Packed) > 0 {
				rebuilt.Prompt = "## Task\n" + opts.Query + "\n" + func() string {
					if idx := strings.Index(rebuilt.Prompt, "\n## "); idx >= 0 {
						return rebuilt.Prompt[idx:]
					}
					return rebuilt.Prompt
				}()
				compiled = rebuilt
				if textBlocks := attach.FormatRelevantTextBlocks(opts.Attachments, opts.Query); textBlocks != "" {
					compiled.Prompt += "\n## Attached Documents\n" + textBlocks
					compiled.UsedTokens += compiler.CountTokens(textBlocks).Tokens
				}
				cp := compiled
				result.Compiled = &cp
				result.UsedTokens = compiled.UsedTokens
				result.BaselineTokens = compiled.BaselineTokens
				result.TouchedFiles = compiled.TouchedFiles
				result.SavedPercent = compiled.SavedPercent
	if !opts.DryRun {
		_ = db.RecordTokenSavings(ctx, "cli", compiled.UsedTokens, compiled.BaselineTokens)
	}
				result.ContextItems = len(compiled.Packed)
				result.ContextPill = fmt.Sprintf("context: %d items · %s · sharpened", len(compiled.Packed), compiler.FormatSavings(compiled.UsedTokens, compiled.BaselineTokens, compiled.TouchedFiles, compiled.SavedPercent))
				emit("enhance", "done", "Sharpened query", strings.Join(eq.Targets, ", "), 0, time.Since(enhStart).Milliseconds())
				recordStage("enhance", "ok", eq.Query, time.Since(enhStart).Milliseconds())
			}
		}
	}

	if convID == "" {
		if opts.ParentConvID != "" {
			convID, err = db.CreateSubConversation(ctx, opts.ParentConvID, opts.ParentMessageID, opts.AnchorExcerpt, title, branch.ID, provider.Name(), cfg.Model)
			if err == nil && len(prior) == 0 {
				prior, _ = db.LoadMessagesWithInheritance(ctx, convID, 12)
			}
		} else {
			convID, err = db.CreateConversation(ctx, store.Conversation{
				Title:    title,
				BranchID: branch.ID,
				Model:    cfg.Model,
				Provider: provider.Name(),
			})
		}
		if err != nil {
			return result, err
		}
	}
	result.ConversationID = convID

	msgs := []llm.ChatMessage{}
	for _, m := range prior {
		msgs = append(msgs, llm.ChatMessage{Role: m.Role, Content: m.Content})
	}
	msgs = append(msgs, llm.ChatMessage{Role: "user", Content: compiled.Prompt})

	sysPrompt := defaultAskSystemPrompt(opts.Query)
	streaming := opts.OnChunk != nil || (!opts.JSON && isTTY())
	var onChunk llm.StreamFunc
	if streaming {
		onChunk = func(chunk string) {
			if opts.OnChunk != nil {
				opts.OnChunk(chunk)
			} else {
				fmt.Fprint(out, chunk)
			}
		}
	}

	// Use multi-step orchestrator (plan -> implement -> optional review) when
	// profiles are saved, orchestrator mode is auto, and a distinct plan profile exists.
	orchMode := strings.ToLower(strings.TrimSpace(opts.OrchestratorMode))
	if orchMode == "" {
		orchMode = "auto"
	}
	useOrch := false
	if len(savedProfiles) > 1 && orchMode == "auto" {
		role := orchestrator.ClassifyTaskRole(opts.Query, opts.Role)
		if role == orchestrator.RoleImplement {
			planProf, planOk := orchestrator.PickProfile(savedProfiles, orchestrator.RolePlan)
			implProf, implOk := orchestrator.PickProfile(savedProfiles, orchestrator.RoleImplement)
			if planOk && implOk && planProf.ID != implProf.ID {
				useOrch = true
			}
		}
	}

	var allBinaryAttachments []llm.Attachment
	var llmAttachments []llm.Attachment
	var skippedNotes []string
	for _, a := range opts.Attachments {
		if !a.IsBinary() {
			continue
		}
		la := llm.Attachment{Name: a.Name, MIMEType: a.MIMEType, Data: a.Data}
		allBinaryAttachments = append(allBinaryAttachments, la)
		if a.Kind == "pdf" && strings.ToLower(provider.Name()) != "gemini" {
			skippedNotes = append(skippedNotes, fmt.Sprintf("(note: %s PDF inline requires Gemini; skipped binary payload for %s)", a.Name, provider.Name()))
			continue
		}
		llmAttachments = append(llmAttachments, la)
	}
	if len(skippedNotes) > 0 && !useOrch {
		result.Warnings = append(result.Warnings, skippedNotes...)
		for _, w := range skippedNotes {
			emit("attach", "done", "PDF skipped", w, 0, 0)
		}
		if !opts.JSON {
			fmt.Fprintln(out, strings.Join(skippedNotes, "\n"))
		}
	}

	var resp llm.Response
	var reasoningSummary string
	if useOrch {
		emit("plan", "running", "Thinking", "orchestrating plan → implement", 0, 0)
		orchStart := time.Now()
		factory := func(p config.ProviderProfile, secret string) (llm.Provider, error) {
			if secret == "" {
				if sec, serr := config.ResolveSecret(p, nil); serr == nil {
					secret = sec
				}
			}
			return llm.NewProviderFromProfile(p, secret)
		}
		oRes, oErr := orchestrator.RunOrchestrated(ctx, orchestrator.Request{
			Query:        opts.Query,
			System:       sysPrompt,
			Messages:     msgs,
			Attachments:  allBinaryAttachments,
			MaxTokens:    2048,
			ExplicitRole: opts.Role,
			Profiles:     savedProfiles,
			Factory:      factory,
			Mode:         "auto",
		})
		if oErr != nil {
			err = oErr
			emit("plan", "error", "Orchestrator failed", oErr.Error(), 0, time.Since(orchStart).Milliseconds())
		} else {
			resp.Content = oRes.Answer
			resp.LatencyMs = time.Since(orchStart).Milliseconds()
			if oRes.Model != "" {
				cfg.Model = oRes.Model
				result.Model = oRes.Model
			}
			for _, st := range oRes.Steps {
				resp.InTokens += st.InTokens
				resp.OutTokens += st.Tokens
				emit(st.Role, "done", st.Role, st.Profile+" · "+st.Model, st.Tokens, st.LatencyMs)
				recordStage(st.Role, "ok", st.Profile+" ("+st.Model+")", st.LatencyMs)
			}
			result.Steps = oRes.Steps
			if len(oRes.Warnings) > 0 {
				result.Warnings = append(result.Warnings, oRes.Warnings...)
				for _, w := range oRes.Warnings {
					emit("attach", "done", "PDF skipped", w, 0, 0)
				}
				if !opts.JSON {
					for _, w := range oRes.Warnings {
						fmt.Fprintf(out, "(note: %s)\n", w)
					}
				}
			}
			if oRes.Plan != "" {
				reasoningSummary = oRes.Plan
			} else {
				reasoningSummary = oRes.ReasoningSummary
			}
			result.ReasoningSummary = reasoningSummary
			if oRes.ReasoningSummary != "" {
				result.ContextPill += " · " + oRes.ReasoningSummary
			}
			if onChunk != nil && resp.Content != "" {
				onChunk(resp.Content)
			}
		}
	} else {
		emit("impl", "running", "Waiting for AI", provider.Name()+" · "+cfg.Model, 0, 0)
		llmStart := time.Now()
		resp, err = provider.Generate(ctx, llm.Request{
			Model:       cfg.Model,
			System:      sysPrompt,
			Messages:    msgs,
			Attachments: llmAttachments,
			MaxTokens:   4096,
			Temperature: 0.2,
			OnChunk:     onChunk,
		})
		if err != nil {
			emit("impl", "error", "Generation failed", err.Error(), 0, time.Since(llmStart).Milliseconds())
		} else {
			if resp.LatencyMs == 0 {
				resp.LatencyMs = time.Since(llmStart).Milliseconds()
			}
			emit("impl", "done", "Generated reply", provider.Name()+" · "+cfg.Model, resp.OutTokens, resp.LatencyMs)
			recordStage("impl", "ok", provider.Name()+" ("+cfg.Model+")", resp.LatencyMs)
		}
	}
	if err != nil {
		_ = db.SaveTurn(ctx, store.SaveTurnInput{
			ConversationID:   convID,
			UserContent:      opts.Query,
			ContextItems:     contextItemsOf(compiled),
			ToolCalls:        stageCalls,
			AssistantContent: "",
			AssistantModel:   cfg.Model,
			AssistantStatus:  "error",
			AssistantError:   err.Error(),
		})
		if !opts.DryRun {
			_, _ = wiki.UpdateNow(ctx, db, opts.Repo)
		}
		return result, err
	}
	if streaming && opts.OnChunk == nil {
		fmt.Fprintln(out)
	}
	// Capture inline "INTENT: ..." with zero extra API calls for later /commit or /save-point.
	cleanedReply, inlineIntent := memory.ExtractInlineIntent(resp.Content)
	if inlineIntent != "" {
		resp.Content = cleanedReply
		var touched []string
		if d := verify.ExtractDiffFromResponse(cleanedReply); d != "" {
			touched = mustParseTargets(d)
		}
		_ = memory.AddPendingIntent(cosDir, inlineIntent, touched, "ai_inline")
		if reasoningSummary == "" {
			reasoningSummary = inlineIntent
		}
	}
	result.Answer = resp.Content
	result.InTokens = resp.InTokens
	result.OutTokens = resp.OutTokens
	result.LatencyMs = resp.LatencyMs

	// Progressively build local Q&A knowledge for future zero-token offline lookups:
	// save ONLY clean general/explanation answers (never code patches or error replies).
	if !opts.DryRun && opts.AmendDraft == "" && strings.TrimSpace(resp.Content) != "" && verify.ExtractDiffFromResponse(resp.Content) == "" && isKnowledgeWorthyQuestion(opts.Query) {
		targetMod := ""
		if len(compiled.Anchors) > 0 {
			targetMod = compiled.Anchors[0]
		}
		_ = wiki.SaveQANote(ctx, db, opts.Repo, opts.Query, resp.Content, targetMod, cfg.Provider)
	}

	turn, err := db.SaveTurnWithIDs(ctx, store.SaveTurnInput{
		ConversationID:   convID,
		ParentMessageID:  opts.ParentMessageID,
		UserContent:      opts.Query,
		ContextItems:     contextItemsOf(compiled),
		ToolCalls:        stageCalls,
		AssistantContent: resp.Content,
		AssistantModel:   cfg.Model,
		AssistantStatus:  "done",
		ReasoningSummary: reasoningSummary,
		InTokens:         resp.InTokens,
		OutTokens:        resp.OutTokens,
		LatencyMs:        resp.LatencyMs,
	})
	if err != nil {
		return result, err
	}
	result.UserMessageID = turn.UserMessageID

	// Maintain handoff state locally after each completed turn (0 AI tokens).
	_, _ = wiki.UpdateNow(ctx, db, opts.Repo)

	if !opts.JSON {
		fmt.Fprintf(out, "conv: %s  tokens: in=%d out=%d  latency: %dms\n", convID, resp.InTokens, resp.OutTokens, resp.LatencyMs)
	}

	// Only run interactive stdin patch prompt when not streaming via a TUI callback.
	if !opts.DryRun && opts.OnChunk == nil {
		diffText := verify.ExtractDiffFromResponse(resp.Content)
		if diffText != "" {
			handlePatchFlow(ctx, opts, out, db, branch, provider, cfg, turn.AssistantMessageID, msgs, resp.Content, diffText)
		}
	}
	return result, nil
}

// resolveLLMProvider builds an LLM provider checking saved ProviderStore
// profiles first when overrideProvider is empty, then env var config.
func resolveLLMProvider(cfg config.Config, overrideProvider, query, role string) (llm.Provider, string, error) {
	if overrideProvider == "" {
		if ps, psErr := config.NewProviderStore(nil); psErr == nil {
			if profiles, lErr := ps.List(); lErr == nil && len(profiles) > 0 {
				pickedRole := orchestrator.ClassifyTaskRole(query, role)
				if prof, ok := orchestrator.PickProfile(profiles, pickedRole); ok {
					if secret, sErr := config.ResolveSecret(prof, nil); sErr == nil && secret != "" {
						if p, pErr := llm.NewProviderFromProfile(prof, secret); pErr == nil {
							return p, prof.Model, nil
						}
					}
				}
			}
		}
	}
	p, err := llm.NewProvider(cfg)
	return p, cfg.Model, err
}

// handlePatchFlow verifies an AI-proposed diff, optionally retries once, saves
// the patch row, shows diff + blast radius and asks [y/N] to apply.
func handlePatchFlow(ctx context.Context, opts AskOptions, out io.Writer, db *store.DB, branch store.Branch, provider llm.Provider, cfg config.Config, assistantMsgID string, priorMsgs []llm.ChatMessage, assistantContent, diffText string) {
	in := opts.In
	if in == nil {
		in = os.Stdin
	}
	evaluate := func(diff string) (verify.Report, map[string][]byte, string, string) {
		text := verify.ExtractDiffFromResponse(diff)
		if text == "" {
			text = diff
		}
		patches, err := verify.ParseUnifiedDiff(text)
		if err != nil {
			report := verify.Report{Passed: false, Issues: []verify.CheckIssue{{Gate: "parse", File: "", Line: 0, Message: err.Error()}}}
			id, _ := db.SavePatch(ctx, store.PatchRecord{MessageID: assistantMsgID, UnifiedDiff: text, VerifyStatus: "failed", VerifyErrorsJSON: issuesJSON(report.Issues)})
			return report, nil, id, text
		}
		files, err := verify.BuildPatchedFiles(opts.Repo, patches)
		if err != nil {
			report := verify.Report{Passed: false, Issues: []verify.CheckIssue{{Gate: "apply", File: "", Line: 0, Message: err.Error()}}}
			id, _ := db.SavePatch(ctx, store.PatchRecord{MessageID: assistantMsgID, UnifiedDiff: text, VerifyStatus: "failed", VerifyErrorsJSON: issuesJSON(report.Issues)})
			return report, nil, id, text
		}
		report := verify.CheckPatch(ctx, opts.Repo, patches, files, verify.CheckOptions{RunTypecheck: false, TypeChecker: cfg.TypeChecker})
		var targets []string
		for _, p := range patches {
			targets = append(targets, p.TargetPath())
		}
		status := "passed"
		if !report.Passed {
			status = "failed"
		}
		id, _ := db.SavePatch(ctx, store.PatchRecord{
			MessageID:        assistantMsgID,
			UnifiedDiff:      text,
			TargetFilesJSON:  store.JSONList(targets),
			VerifyStatus:     status,
			VerifyErrorsJSON: issuesJSON(report.Issues),
		})
		return report, files, id, text
	}

	report, files, patchID, diffUsed := evaluate(diffText)
	// Automatic bounded reverify loop in the SAME chat thread (stops early on duplicate error).
	maxRetries := cfg.MaxReverify
	if maxRetries < 0 {
		maxRetries = 0
	}
	if opts.Retry && maxRetries == 0 {
		maxRetries = 1
	}
	// CLI `cos ask` respects --retry; programmatic callers with MaxReverify > 0 auto-loop.
	if !opts.Retry && opts.OnChunk == nil && opts.Out == os.Stdout {
		maxRetries = 0
	}
	lastFingerprint := issuesFingerprint(report.Issues)
	lastAssistant := assistantContent
	for attempt := 1; attempt <= maxRetries && !report.Passed; attempt++ {
		diag := fmt.Sprintf("Patch check failed (attempt %d/%d). Fix these issues and return only a corrected ```diff block:\n%s",
			attempt, maxRetries, formatIssues(report.Issues))
		msgs := append([]llm.ChatMessage{}, priorMsgs...)
		msgs = append(msgs, llm.ChatMessage{Role: "assistant", Content: lastAssistant}, llm.ChatMessage{Role: "user", Content: diag})
		retryResp, err := provider.Generate(ctx, llm.Request{
			Model: cfg.Model, System: "You are ContextOS. Return only a corrected unified diff.", Messages: msgs, MaxTokens: 2048, Temperature: 0.2,
		})
		if err != nil {
			break
		}
		d2 := verify.ExtractDiffFromResponse(retryResp.Content)
		if d2 == "" {
			break
		}
		lastAssistant = retryResp.Content
		report, files, patchID, diffUsed = evaluate(d2)
		fp := issuesFingerprint(report.Issues)
		if !report.Passed && fp == lastFingerprint {
			// Same exact error repeated — stop immediately instead of burning tokens.
			break
		}
		lastFingerprint = fp
	}

	// Optional semantic requirement check (runs only when enabled AND syntax/imports passed).
	if report.Passed && cfg.SemanticVerify && maxRetries > 0 {
		semIssue := runSemanticVerify(ctx, provider, cfg, opts.Query, diffUsed)
		if semIssue != "" {
			diag := "Deterministic checks passed, but semantic review flagged:\n- " + semIssue + "\nReturn only a corrected ```diff block."
			msgs := append([]llm.ChatMessage{}, priorMsgs...)
			msgs = append(msgs, llm.ChatMessage{Role: "assistant", Content: lastAssistant}, llm.ChatMessage{Role: "user", Content: diag})
			if retryResp, err := provider.Generate(ctx, llm.Request{
				Model: cfg.Model, System: "You are ContextOS. Return only a corrected unified diff.", Messages: msgs, MaxTokens: 2048, Temperature: 0.2,
			}); err == nil {
				if d2 := verify.ExtractDiffFromResponse(retryResp.Content); d2 != "" {
					report, files, patchID, diffUsed = evaluate(d2)
				}
			}
		}
	}

	fmt.Fprintln(out, "Patch verification:")
	if report.Passed {
		fmt.Fprintln(out, "PASS")
	} else {
		for _, is := range report.Issues {
			fmt.Fprintf(out, "%s | %s:%d | %s\n", is.Gate, is.File, is.Line, is.Message)
		}
	}
	useColor := opts.Out == nil && isTTY()
	fmt.Fprintln(out, verify.FormatColoredDiff(diffUsed, useColor))

	// Blast radius for touched files.
	if gd, err := db.LoadBranchGraph(ctx, branch.ID); err == nil {
		cg := graph.Build(gd)
		var targets []string
		for _, fp := range mustParseTargets(diffUsed) {
			targets = append(targets, fp)
		}
		for _, t := range targets {
			fid, _ := resolveTargetFile(cg, t)
			if fid == 0 {
				continue
			}
			deps := cg.BlastRadius(fid, 2)
			if len(deps) > 0 {
				fmt.Fprintf(out, "Blast radius for %s:\n", t)
				for _, d := range deps {
					fmt.Fprintf(out, "  [%d] %s\n", d.Depth, d.Path)
				}
			}
		}
	}

	reader := bufio.NewReader(in)
	fmt.Fprint(out, "Apply patch? [y/N] ")
	line, _ := reader.ReadString('\n')
	ans := strings.ToLower(strings.TrimSpace(line))
	if ans != "y" && ans != "yes" {
		_ = db.UpdatePatchDecision(ctx, patchID, "rejected")
		fmt.Fprintln(out, "Patch rejected. Disk was not changed.")
		return
	}
	if !report.Passed {
		fmt.Fprintln(out, "Patch failed verification; not applied.")
		_ = db.UpdatePatchDecision(ctx, patchID, "rejected")
		return
	}
	if err := verify.ApplyToDisk(opts.Repo, files); err != nil {
		fmt.Fprintln(out, "Apply failed:", err)
		_ = db.UpdatePatchDecision(ctx, patchID, "rejected")
		return
	}
	_ = db.UpdatePatchDecision(ctx, patchID, "applied")
	for rel := range files {
		_ = parser.SyncOneFile(ctx, db, opts.Repo, branch.ID, rel)
	}
	_, _ = db.ResolveEdges(ctx, branch.ID)
	fmt.Fprintln(out, "Patch applied and re-indexed.")
}

func issuesJSON(issues []verify.CheckIssue) string {
	if issues == nil {
		issues = []verify.CheckIssue{}
	}
	b, _ := json.Marshal(issues)
	return string(b)
}

func issuesFingerprint(issues []verify.CheckIssue) string {
	var parts []string
	for _, is := range issues {
		parts = append(parts, fmt.Sprintf("%s:%s:%d:%s", is.Gate, is.File, is.Line, is.Message))
	}
	return strings.Join(parts, "|")
}

func formatIssues(issues []verify.CheckIssue) string {
	var sb strings.Builder
	for _, is := range issues {
		sb.WriteString(fmt.Sprintf("- %s | %s:%d | %s\n", is.Gate, is.File, is.Line, is.Message))
	}
	return sb.String()
}

func mustParseTargets(diff string) []string {
	patches, err := verify.ParseUnifiedDiff(diff)
	if err != nil {
		return nil
	}
	var out []string
	for _, p := range patches {
		out = append(out, p.TargetPath())
	}
	return out
}

func contextItemsOf(compiled compiler.BuildResult) []store.ContextItem {
	items := make([]store.ContextItem, 0, len(compiled.Packed))
	for _, p := range compiled.Packed {
		items = append(items, store.ContextItem{
			ItemKind:      p.Candidate.ItemKind,
			FileID:        p.Candidate.FileID,
			SymbolID:      p.Candidate.SymbolID,
			MemoryID:      p.Candidate.MemoryID,
			DisplayRef:    p.Candidate.DisplayRef,
			IncludeMode:   p.IncludeMode,
			PriorityScore: p.Candidate.Priority,
			TokenCount:    p.Tokens,
		})
	}
	return items
}

func isTTY() bool {
	fi, err := os.Stdout.Stat()
	if err != nil {
		return false
	}
	return fi.Mode()&os.ModeCharDevice != 0
}

// runSemanticVerify runs one cheap review-role check against the user's request.
// Returns a short issue string only when a concrete requirement was missed.
func runSemanticVerify(ctx context.Context, fallback llm.Provider, cfg config.Config, userQuery, diff string) string {
	revProvider, revModel := fallback, cfg.Model
	if p, m, err := resolveLLMProvider(cfg, "", "review "+userQuery, "review"); err == nil && p != nil {
		revProvider, revModel = p, m
	}
	if len(diff) > 6000 {
		diff = diff[:6000] + "\n... [trimmed]"
	}
	prompt := "User request:\n" + userQuery + "\n\nProposed diff:\n```diff\n" + diff +
		"\n```\nDoes the diff satisfy the user request without obvious bugs? Return ONLY strict JSON: {\"ok\":true} or {\"ok\":false,\"issue\":\"one concise sentence\"}"
	resp, err := revProvider.Generate(ctx, llm.Request{
		Model:       revModel,
		System:      "You are a strict, concise code reviewer. Return JSON only.",
		Messages:    []llm.ChatMessage{{Role: "user", Content: prompt}},
		MaxTokens:   200,
		Temperature: 0,
	})
	if err != nil {
		return ""
	}
	raw := strings.TrimSpace(resp.Content)
	if strings.HasPrefix(raw, "```") {
		if nl := strings.IndexByte(raw, '\n'); nl >= 0 {
			raw = raw[nl+1:]
		}
		if end := strings.LastIndex(raw, "```"); end >= 0 {
			raw = raw[:end]
		}
	}
	var out struct {
		OK    bool   `json:"ok"`
		Issue string `json:"issue"`
	}
	if err := json.Unmarshal([]byte(strings.TrimSpace(raw)), &out); err != nil || out.OK {
		return ""
	}
	return strings.TrimSpace(out.Issue)
}

// trimForFooter is a tiny helper kept for shell use.
func trimForFooter(s string) string {
	return strings.TrimSpace(s)
}
