package cli

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/pratapP3453S/contextos/internal/compiler"
	"github.com/pratapP3453S/contextos/internal/config"
	"github.com/pratapP3453S/contextos/internal/git"
	"github.com/pratapP3453S/contextos/internal/graph"
	"github.com/pratapP3453S/contextos/internal/llm"
	"github.com/pratapP3453S/contextos/internal/mcpserver"
	"github.com/pratapP3453S/contextos/internal/memory"
	"github.com/pratapP3453S/contextos/internal/orchestrator"
	"github.com/pratapP3453S/contextos/internal/parser"
	"github.com/pratapP3453S/contextos/internal/store"
	"github.com/pratapP3453S/contextos/internal/ui"
	"github.com/pratapP3453S/contextos/internal/verify"
	"github.com/pratapP3453S/contextos/internal/wiki"
)

// runShell launches the interactive `cos` shell wired to all Phase 1-7.2 engines.
func runShell(repo string) error {
	if repo == "" {
		var err error
		repo, err = resolveRepo()
		if err != nil {
			return err
		}
	}
	repo, _ = filepath.Abs(repo)
	ctx := context.Background()
	cfg, err := config.Load(filepath.Join(repo, ".cos"))
	if err != nil {
		cfg = config.Default()
	}

	banner := ui.BannerInfo{
		Version: Version, Repo: filepath.Base(repo), Branch: "local",
		Languages: "multi", Provider: cfg.Provider, Model: cfg.Model, Budget: cfg.TokenBudget,
	}
	var filePaths []string
	var symbolNames []string
	if db, err := openDB(repo); err == nil {
		if branch, err := currentBranchOrCreate(ctx, db); err == nil {
			banner.Branch = branch.Name
			banner.Languages = summarizeLanguages(ctx, db, branch.ID)
			if hashes, err := db.ListFileHashes(ctx, branch.ID); err == nil {
				banner.Files = len(hashes)
				for p := range hashes {
					filePaths = append(filePaths, p)
				}
			}
			if syms, err := db.LoadSymbolsForTrie(ctx, branch.ID); err == nil {
				for _, s := range syms {
					symbolNames = append(symbolNames, s.QualifiedName)
				}
			}
		}
		db.Close()
	}

	ps, _ := config.NewProviderStore(nil)
	localOnly := !hasUsableKey(cfg, ps)
	if ps != nil {
		if profiles, lErr := ps.List(); lErr == nil && len(profiles) > 0 {
			if def, ok := orchestrator.PickProfile(profiles, orchestrator.RoleDefault); ok {
				if banner.Model == cfg.Model && def.Model != "" {
					banner.Model = def.Model
					cfg.Model = def.Model
					cfg.Provider = def.Provider
				}
			}
		}
	}

	// Single-entry cache so Ctrl+E prompt edits reuse compiled .cos context ONLY when keywords match.
	var lastCompiled *compiler.BuildResult
	var lastQuery string
	var lastCompiledAt time.Time
	var lastCompiledBudget int

	shellCfg := ui.ShellConfig{
		RepoRoot:         repo,
		Banner:           banner,
		Theme:            cfg.Theme,
		Model:            cfg.Model,
		Provider:         cfg.Provider,
		Budget:           cfg.TokenBudget,
		SendGraceMs:      cfg.SendGraceMs,
		SettingsCfg:      cfg,
		LocalOnly:        localOnly,
		EnableTypewriter: true,
		ProvidersStore:   ps,
		CheckUpdate: func(ctx context.Context) (string, bool) {
			tag, ok, err := CheckLatestRelease(ctx, Version)
			if err != nil {
				return "", false
			}
			return tag, ok
		},
		OnUpdate: func(ctx context.Context) (string, error) {
			return RunSelfUpdate(ctx, Version)
		},
		OnWikiBuild: func(ctx context.Context, args []string, onProgress func(string)) (string, error) {
			target := strings.TrimSpace(strings.Join(args, " "))
			if strings.EqualFold(target, "auto") {
				if !wiki.NeedsBootstrap(repo) {
					return "", nil
				}
				target = ""
			}
			var only []string
			if target != "" && !strings.EqualFold(target, "all") {
				only = []string{target}
			}
			msg := RunWikiEnrichProgress(ctx, repo, only, 8, false, func(done, max int, mod string) {
				if onProgress != nil {
					onProgress(fmt.Sprintf("Enriching wiki %d/%d · %s", done, max, mod))
				}
			})
			return msg, nil
		},
		OnSaveSettings: func(newCfg config.Config) error {
			cfg = newCfg
			return SaveSetupConfig(filepath.Join(repo, ".cos", "config.toml"), newCfg)
		},
		ListHistory: func() []ui.HistorySummary {
			db, err := openDB(repo)
			if err != nil {
				return nil
			}
			defer db.Close()
			convs, err := db.ListConversations(ctx, 50)
			if err != nil {
				return nil
			}
			out := make([]ui.HistorySummary, 0, len(convs))
			for _, c := range convs {
				msgs, _ := db.ListMessages(ctx, c.ID)
				out = append(out, ui.HistorySummary{
					ID: c.ID, Title: c.Title, Model: c.Model,
					Tokens: c.TotalInTokens + c.TotalOutTokens, Messages: len(msgs),
				})
			}
			return out
		},
		LoadCommitDraft: func() ([]ui.CommitFileItem, string, string, error) {
			files, err := git.ListChangedFiles(repo)
			if err != nil {
				return nil, "", "", err
			}
			sens := map[string]bool{}
			for _, s := range git.FindSensitiveFiles(files) {
				sens[s] = true
			}
			items := make([]ui.CommitFileItem, 0, len(files))
			for _, f := range files {
				isSens := sens[f]
				items = append(items, ui.CommitFileItem{Path: f, Sensitive: isSens, Selected: !isSens})
			}
			msg, intent := memory.SummarizePendingIntents(memory.LoadPendingIntents(filepath.Join(repo, ".cos")))
			if msg == "" {
				msg = "chore: save point"
			}
			return items, msg, intent, nil
		},
		ExecuteCommit: func(files []string, msg, intent string) (string, error) {
			if len(files) == 0 {
				return "", fmt.Errorf("no files selected")
			}
			if err := git.StageFiles(repo, files); err != nil {
				return "", err
			}
			sha, err := git.Commit(repo, msg)
			if err != nil {
				return "", err
			}
			cosDir := filepath.Join(repo, ".cos")
			if db, dbErr := openDB(repo); dbErr == nil {
				if intent != "" {
					_, _ = memory.WriteCommitIntent(ctx, db, cosDir, memory.CommitIntentInput{
						SHA: sha, Title: msg, Body: intent, TargetPath: files[0], Source: "ai_approved",
					})
				}
				if br, berr := db.GetCurrentBranch(ctx); berr == nil {
					_, _ = wiki.SyncWiki(ctx, db, repo, br.ID)
				}
				_ = memory.ClearCommittedIntents(cosDir, files)
				_, _ = wiki.UpdateNow(ctx, db, repo)
				db.Close()
			} else {
				_ = memory.ClearCommittedIntents(cosDir, files)
			}
			return fmt.Sprintf("Committed %s (%d file(s))\nUpdated .cos/wiki/NOW.md", shortSHA(sha), len(files)), nil
		},
		RuleFiles: func() []string {
			var found []string
			for _, name := range []string{"AGENTS.md", "CLAUDE.md"} {
				if _, err := os.Stat(filepath.Join(repo, name)); err == nil {
					found = append(found, name)
				}
			}
			return found
		},
		OnAskMeta: func(ctx context.Context, query string, meta ui.AskMeta, onChunk func(string)) (ui.AskResponse, error) {
			budget := meta.Budget
			if budget <= 0 {
				budget = cfg.TokenBudget
			}
			convID := meta.ConversationID
			if convID == "main" || strings.HasPrefix(convID, "new-") || strings.HasPrefix(convID, "sub-") {
				convID = ""
			}
			parentID := meta.ParentConvID
			if parentID == "main" || strings.HasPrefix(parentID, "new-") || strings.HasPrefix(parentID, "sub-") {
				parentID = ""
			}
			var reuse *compiler.BuildResult
			if meta.ReuseContext && lastCompiled != nil && lastCompiledBudget == budget &&
				time.Since(lastCompiledAt) < 10*time.Minute &&
				compiler.ShouldReuseCache(lastQuery, query, len(meta.Attachments)) {
				reuse = lastCompiled
			}
			start := time.Now()
			res, err := RunAsk(ctx, AskOptions{
				Repo:             repo,
				Query:            query,
				ConversationID:   convID,
				ParentConvID:     parentID,
				ParentMessageID:  meta.ParentMsgID,
				AnchorExcerpt:    meta.AnchorExcerpt,
				Model:            meta.Model,
				Budget:           budget,
				Role:             meta.Role,
				OrchestratorMode: meta.OrchestratorMode,
				Attachments:      meta.Attachments,
				AmendDraft:       meta.AmendDraft,
				ReuseCompiled:    reuse,
				Retry:            cfg.MaxReverify > 0,
				OnChunk:          onChunk,
				OnEvent: func(stage, status, label, detail string, tokens int, elapsedMs int64) {
					if meta.OnEvent != nil {
						meta.OnEvent(ui.EngineEvent{
							Stage:     stage,
							Status:    status,
							Label:     label,
							Detail:    detail,
							Tokens:    tokens,
							ElapsedMs: elapsedMs,
						})
					}
				},
				Out: io.Discard,
				In:  strings.NewReader(""),
			})
			if err != nil {
				return ui.AskResponse{}, err
			}
			if res.Compiled != nil && meta.AmendDraft == "" {
				lastCompiled = res.Compiled
				lastQuery = query
				lastCompiledAt = time.Now()
				lastCompiledBudget = budget
			}
			pill := res.ContextPill
			if pill == "" {
				pill = fmt.Sprintf("context: %d items · %s", res.ContextItems, compiler.FormatSavings(res.UsedTokens, res.BaselineTokens, res.TouchedFiles, res.SavedPercent))
			}
			summary := fmt.Sprintf("Worked %.1fs · %d items · %s (API in=%d out=%d)",
				time.Since(start).Seconds(), res.ContextItems, compiler.FormatSavings(res.UsedTokens, res.BaselineTokens, res.TouchedFiles, res.SavedPercent), res.InTokens, res.OutTokens)
			return ui.AskResponse{
				ConversationID:   res.ConversationID,
				UserMessageID:    res.UserMessageID,
				Answer:           res.Answer,
				ContextPill:      pill,
				ReasoningSummary: res.ReasoningSummary,
				Summary:          summary,
			}, nil
		},
		OnLocalAskMeta: func(ctx context.Context, query string, meta ui.AskMeta) (ui.AskResponse, error) {
			budget := meta.Budget
			if budget <= 0 {
				budget = cfg.TokenBudget
			}
			start := time.Now()
			if meta.OnEvent != nil {
				meta.OnEvent(ui.EngineEvent{Stage: "search", Status: "running", Label: "Searching index", Detail: query})
			}
			answer, pill, rawDetails, err := runLocalAnswer(ctx, repo, query, budget)
			elapsed := time.Since(start).Milliseconds()
			if meta.OnEvent != nil {
				status := "done"
				label := "Answered locally"
				if err != nil {
					status = "error"
					label = "Local lookup failed"
				}
				meta.OnEvent(ui.EngineEvent{Stage: "pack", Status: status, Label: label, Detail: pill, ElapsedMs: elapsed})
			}
			if err != nil {
				return ui.AskResponse{}, err
			}
			// Persist local-mode turns into SQLite so /history, /threads, and cos graph work immediately!
			convID := meta.ConversationID
			if convID == "main" || strings.HasPrefix(convID, "new-") || strings.HasPrefix(convID, "sub-") {
				convID = ""
			}
			if db, dbErr := openDB(repo); dbErr == nil {
				if br, bErr := currentBranchOrCreate(ctx, db); bErr == nil {
					if convID == "" {
						title := query
						if len(title) > 60 {
							title = title[:60]
						}
						if id, cerr := db.CreateConversation(ctx, store.Conversation{
							Title: title, BranchID: br.ID, Provider: "local", Model: "local",
						}); cerr == nil {
							convID = id
						}
					}
					if convID != "" {
						_, _ = db.SaveTurnWithIDs(ctx, store.SaveTurnInput{
							ConversationID:   convID,
							UserContent:      query,
							AssistantContent: answer,
							AssistantModel:   "local",
							AssistantStatus:  "done",
							ReasoningSummary: rawDetails,
							LatencyMs:        elapsed,
						})
					}
				}
				db.Close()
			}
			return ui.AskResponse{
				ConversationID:   convID,
				Answer:           answer,
				ContextPill:      pill,
				ReasoningSummary: rawDetails,
				Summary:          fmt.Sprintf("Worked %.1fs · %s", time.Since(start).Seconds(), pill),
			}, nil
		},
		OnPatchReview: func(ctx context.Context, diff string) (string, string, bool, error) {
			return runPatchReview(ctx, repo, diff)
		},
		OnPatchApply: func(diff string, apply bool) string {
			if !apply {
				return "Patch rejected. Disk was not changed."
			}
			diffText := verify.ExtractDiffFromResponse(diff)
			if diffText == "" {
				diffText = diff
			}
			patches, err := verify.ParseUnifiedDiff(diffText)
			if err != nil {
				return "Apply failed: " + err.Error()
			}
			files, err := verify.BuildPatchedFiles(repo, patches)
			if err != nil {
				return "Apply failed: " + err.Error()
			}
			if err := verify.ApplyToDisk(repo, files); err != nil {
				return "Apply failed: " + err.Error()
			}
			if db, dbErr := openDB(repo); dbErr == nil {
				if br, bErr := currentBranchOrCreate(ctx, db); bErr == nil {
					for rel := range files {
						_ = parser.SyncOneFile(ctx, db, repo, br.ID, rel)
					}
					_, _ = db.ResolveEdges(ctx, br.ID)
				}
				db.Close()
			}
			return fmt.Sprintf("Applied patch to %d file(s) and re-indexed.", len(files))
		},
		OnInstall: func(target string) (string, error) {
			var buf bytes.Buffer
			err := runMcpInstall(repo, target, false, &buf)
			return buf.String(), err
		},
		MCPInstalled: func() []string {
			return mcpserver.DetectInstalled(repo)
		},
		LoadSidebarKnowledge: func() ui.SidebarKnowledge {
			sk := ui.SidebarKnowledge{
				MCPHosts: mcpserver.DetectInstalled(repo),
			}
			ws := wiki.LoadSummaryStatus(repo)
			if ws.Bootstrapped {
				sk.WikiReady = true
				summary := fmt.Sprintf("%d/%d", ws.Summarized, ws.TotalModules)
				if !ws.LastAIUpdate.IsZero() {
					summary += " · " + ws.LastAIUpdate.Local().Format("Jan 2")
				}
				sk.WikiSummary = summary
			} else if ws.HasAny {
				sk.WikiSummary = fmt.Sprintf("%d/%d · bootstrap", ws.Summarized, ws.TotalModules)
			} else {
				sk.WikiSummary = "pending AI/MCP"
			}
			if db, err := openDB(repo); err == nil {
				if notes, nerr := db.ListMemoryNotes(ctx, 200); nerr == nil {
					for _, n := range notes {
						switch n.NoteKind {
						case "adr":
							sk.ADRs++
						case "commit_intent":
							sk.Intents++
						}
					}
				}
				db.Close()
			}
			return sk
		},
		LoadGraph: func() []*ui.GraphNode {
			db, err := openDB(repo)
			if err != nil {
				return nil
			}
			defer db.Close()
			tree, err := db.ListConversationTree(ctx, "")
			if err != nil {
				return nil
			}
			var out []*ui.GraphNode
			for _, t := range tree {
				out = append(out, toUIGraphNode(t))
			}
			return out
		},
		LoadConv: func(convID string) ([]string, string, []ui.EngineEvent, bool) {
			db, err := openDB(repo)
			if err != nil {
				return nil, "", nil, false
			}
			defer db.Close()
			msgs, err := db.ListMessages(ctx, convID)
			if err != nil || len(msgs) == 0 {
				return nil, "", nil, false
			}
			var lines []string
			var reasoning string
			for _, m := range msgs {
				if m.Role == "user" {
					lines = append(lines, "❯ "+m.Content)
				} else {
					lines = append(lines, m.Content)
					if m.ReasoningSummary != "" {
						reasoning = m.ReasoningSummary
					}
				}
			}
			var events []ui.EngineEvent
			if calls, cerr := db.LoadStageCalls(ctx, convID); cerr == nil {
				for _, tc := range calls {
					stage := strings.TrimPrefix(tc.ToolName, "stage:")
					status := "done"
					if tc.Status != "ok" {
						status = "error"
					}
					events = append(events, ui.EngineEvent{
						Stage:     stage,
						Status:    status,
						Label:     stage,
						Detail:    tc.ResultText,
						ElapsedMs: tc.DurationMs,
					})
				}
			}
			return lines, reasoning, events, true
		},
		LoadConvUserMsgIDs: func(convID string) []string {
			db, err := openDB(repo)
			if err != nil {
				return nil
			}
			defer db.Close()
			ids, _ := db.ListUserMessageIDs(ctx, convID)
			return ids
		},
		CreateSubChat: func(parentConvID, parentMsgID, anchor, title string) (string, error) {
			db, err := openDB(repo)
			if err != nil {
				return "", err
			}
			defer db.Close()
			if _, err := db.GetConversation(ctx, parentConvID); err != nil {
				return "", err
			}
			br, err := currentBranchOrCreate(ctx, db)
			if err != nil {
				return "", err
			}
			return db.CreateSubConversation(ctx, parentConvID, parentMsgID, anchor, title, br.ID, cfg.Provider, cfg.Model)
		},
		DeleteConvTree: func(convID string) error {
			db, err := openDB(repo)
			if err != nil {
				return err
			}
			defer db.Close()
			return db.DeleteConversationTree(ctx, convID)
		},
		DeleteTurn: func(convID, userMsgID string) error {
			db, err := openDB(repo)
			if err != nil {
				return err
			}
			defer db.Close()
			return db.DeleteTurn(ctx, convID, userMsgID)
		},
		LoadMsgInfo: func(userMsgID string) (string, bool) {
			db, err := openDB(repo)
			if err != nil {
				return "", false
			}
			defer db.Close()
			info, err := db.GetMessageInfo(ctx, userMsgID)
			if err != nil {
				return "", false
			}
			ts := time.UnixMilli(info.CreatedAt).Local().Format("2006-01-02 15:04:05")
			model := info.Model
			if model == "" {
				model = "(unknown)"
			}
			return fmt.Sprintf("Message ID: %s\nTurn seq: #%d\nModel: %s\nStatus: %s\nTokens: in=%d out=%d (total %d)\nLatency: %dms\nSub-chats: %d\nCreated: %s",
				info.UserMsgID, info.Seq, model, info.Status, info.InTokens, info.OutTokens, info.InTokens+info.OutTokens, info.LatencyMs, info.SubChats, ts), true
		},
		RunLanes: func(ctx context.Context, query string) (ui.LanePane, ui.LanePane, error) {
			if ps == nil {
				return ui.LanePane{}, ui.LanePane{}, fmt.Errorf("provider store unavailable")
			}
			profiles, err := ps.List()
			if err != nil {
				return ui.LanePane{}, ui.LanePane{}, err
			}
			if len(profiles) == 0 {
				return ui.LanePane{}, ui.LanePane{}, fmt.Errorf("no provider profiles saved; add one with /ai-provider")
			}
			lProf := profiles[0]
			rProf := profiles[0]
			if len(profiles) > 1 {
				rProf = profiles[1]
			}
			factory := func(p config.ProviderProfile, secret string) (llm.Provider, error) {
				if secret == "" {
					if s, serr := config.ResolveSecret(p, nil); serr == nil {
						secret = s
					}
				}
				return llm.NewProviderFromProfile(p, secret)
			}
			sysPrompt, prompt := compileOrchestrateContext(ctx, repo, query)
			lr, err := orchestrator.RunParallelLanes(ctx, lProf, rProf, config.ProviderProfile{}, orchestrator.Request{
				Query:    query,
				System:   sysPrompt,
				Messages: []llm.ChatMessage{{Role: "user", Content: prompt}},
				Factory:  factory,
			}, nil)
			if err != nil {
				return ui.LanePane{}, ui.LanePane{}, err
			}
			return ui.LanePane{Title: lProf.Name, Content: lr.Left, Status: "done"},
				ui.LanePane{Title: rProf.Name, Content: lr.Right, Status: "done"},
				nil
		},
		VerifyCenter: func(ctx context.Context, content string) string {
			diff := verify.ExtractDiffFromResponse(content)
			if diff == "" {
				return "TEXT"
			}
			_, _, passed, err := runPatchReview(ctx, repo, diff)
			if err != nil || !passed {
				return "FAIL"
			}
			return "PASS"
		},
		ApplyCenter: func(ctx context.Context, content string) string {
			diff := verify.ExtractDiffFromResponse(content)
			if diff == "" {
				return "Merged answer accepted (no diff to write to disk)."
			}
			patches, err := verify.ParseUnifiedDiff(diff)
			if err != nil {
				return "Apply failed: " + err.Error()
			}
			files, err := verify.BuildPatchedFiles(repo, patches)
			if err != nil {
				return "Apply failed: " + err.Error()
			}
			if err := verify.ApplyToDisk(repo, files); err != nil {
				return "Apply failed: " + err.Error()
			}
			return fmt.Sprintf("Applied merged patch to %d file(s).", len(files))
		},
		OnCommand: func(ctx context.Context, command string, args []string) (string, error) {
			target := strings.TrimSpace(strings.Join(args, " "))
			var buf bytes.Buffer
			switch command {
			case "status":
				_, err := RunStatus(ctx, repo, false, &buf)
				return buf.String(), err
			case "stats":
				return RunUsageStats(ctx, repo, "")
			case "usage":
				return RunUsageStats(ctx, repo, target)
			case "ext", "clis":
				return RunExtCLI(ctx, args)
			case "wiki":
				if len(args) > 0 {
					sub := strings.ToLower(args[0])
					if sub == "status" {
						return wikiStatusReport(repo), nil
					}
					if sub == "lint" {
						var prefix string
						if len(args) > 1 && strings.EqualFold(args[1], "fix") {
							if removed, _ := wiki.PruneWiki(repo); len(removed) > 0 {
								prefix = "Pruned orphan summaries: " + strings.Join(removed, ", ") + "\n"
							}
						}
						return prefix + wiki.LintWiki(repo).Format(), nil
					}
					if sub == "build" || sub == "enrich" {
						var only []string
						mod := strings.TrimSpace(strings.Join(args[1:], " "))
						if mod != "" && !strings.EqualFold(mod, "all") {
							only = []string{mod}
						}
						return RunWikiEnrich(ctx, repo, only, 8, false), nil
					}
				}
				return readWikiPage(repo, target)
			case "wiki-build":
				var only []string
				if target != "" && !strings.EqualFold(target, "all") {
					only = []string{target}
				}
				return RunWikiEnrich(ctx, repo, only, 8, false), nil
			case "gitignore":
				entries := args
				if len(entries) == 0 {
					entries = []string{".cos/index.db*", ".cos/cache/", ".cos/wiki/NOW.md"}
				}
				return UpdateGitignoreEntries(repo, entries)
			case "why":
				if target == "" {
					return recentCommitsText(repo, 10), nil
				}
				err := RunWhy(ctx, repo, target, 10, false, false, &buf)
				return buf.String(), err
			case "blast":
				if target == "" {
					return "", fmt.Errorf("usage: /blast <file|symbol>")
				}
				return shellBlast(ctx, repo, target)
			case "commit", "save-point":
				_, _, err := RunSmartCommit(ctx, SmartCommitOptions{Repo: repo, In: strings.NewReader("y\n"), Out: &buf})
				return buf.String(), err
			case "intent":
				if target == "" {
					pending := memory.LoadPendingIntents(filepath.Join(repo, ".cos"))
					if len(pending) == 0 {
						return "No pending session intents yet.", nil
					}
					_, body := memory.SummarizePendingIntents(pending)
					return "Pending intents:\n" + body, nil
				}
				if err := memory.AddPendingIntent(filepath.Join(repo, ".cos"), target, nil, "human"); err != nil {
					return "", err
				}
				return "Saved session intent: " + target, nil
			case "push":
				err := RunPush(ctx, SmartCommitOptions{Repo: repo, Yes: true, In: strings.NewReader(""), Out: &buf})
				return buf.String(), err
			case "history":
				err := RunHistory(ctx, repo, "", "", strings.NewReader(""), &buf)
				return buf.String(), err
			case "find":
				if target == "" {
					return "", fmt.Errorf("usage: /find <query>")
				}
				brief, _, err := runLocalBrief(ctx, repo, target, cfg.TokenBudget)
				return brief, err
			case "context":
				if target == "" {
					return "", fmt.Errorf("usage: /context <query>")
				}
				brief, pill, err := runCompactContextPreview(ctx, repo, target, cfg.TokenBudget)
				if err != nil {
					return "", err
				}
				if pill != "" {
					return pill + "\n" + brief, nil
				}
				return brief, nil
			case "verify":
				if target == "" {
					return "", fmt.Errorf("usage: /verify <diff-file>")
				}
				err := RunVerify(ctx, repo, target, false, false, false, strings.NewReader(""), &buf)
				return buf.String(), err
			case "sync":
				oldStdout := os.Stdout
				r, w, _ := os.Pipe()
				os.Stdout = w
				err := runSync(ctx, repo, false)
				w.Close()
				os.Stdout = oldStdout
				var captured bytes.Buffer
				io.Copy(&captured, r)
				return captured.String(), err
			case "doctor":
				err := doctorRepo(ctx, repo, &buf)
				return buf.String(), err
			case "setup":
				return "", fmt.Errorf("run 'cos setup' from your shell for the interactive wizard")
			default:
				return "", fmt.Errorf("unknown command /%s (try /help)", command)
			}
		},
		Complete: func(prefix string) []string {
			seen := map[string]bool{}
			var out []string
			lp := strings.ToLower(prefix)
			for _, p := range filePaths {
				if strings.HasPrefix(strings.ToLower(p), lp) || strings.Contains(strings.ToLower(p), "/"+lp) {
					if !seen[p] {
						seen[p] = true
						out = append(out, p)
					}
					if len(out) >= 5 {
						return out
					}
				}
			}
			for _, s := range symbolNames {
				if strings.HasPrefix(strings.ToLower(s), lp) {
					if !seen[s] {
						seen[s] = true
						out = append(out, s)
					}
					if len(out) >= 5 {
						return out
					}
				}
			}
			return out
		},
	}
	runErr := ui.RunShell(shellCfg)
	// Session end: snapshot handoff state into NOW.md locally (0 AI tokens).
	if db, err := openDB(repo); err == nil {
		_, _ = wiki.UpdateNow(context.Background(), db, repo)
		_ = db.Close()
	}
	return runErr
}

func hasUsableKey(cfg config.Config, ps *config.ProviderStore) bool {
	if env := apiKeyEnvForProvider(cfg.Provider); env != "" && os.Getenv(env) != "" {
		return true
	}
	if ps != nil {
		if profiles, err := ps.List(); err == nil {
			for _, p := range profiles {
				if sec, serr := config.ResolveSecret(p, nil); serr == nil && sec != "" {
					return true
				}
			}
		}
	}
	return false
}

func shellBlast(ctx context.Context, repo, target string) (string, error) {
	db, err := openDB(repo)
	if err != nil {
		return "", err
	}
	defer db.Close()
	branch, err := currentBranchOrCreate(ctx, db)
	if err != nil {
		return "", err
	}
	gd, err := db.LoadBranchGraph(ctx, branch.ID)
	if err != nil {
		return "", err
	}
	cg := graph.Build(gd)
	bt := graph.ResolveBlastTarget(cg, target)
	if bt.FileID == 0 && len(bt.SymbolIDs) == 0 {
		return "", fmt.Errorf("target %q not found", target)
	}
	if bt.FileID != 0 {
		impact := cg.BlastRadius(bt.FileID, 3)
		var sb strings.Builder
		fmt.Fprintf(&sb, "Blast radius for %s:", bt.FilePath)
		for _, n := range impact {
			fmt.Fprintf(&sb, "\n  [%d] %s", n.Depth, n.Path)
		}
		if len(impact) == 0 {
			sb.WriteString("\n  (none)")
		}
		return sb.String(), nil
	}

	syms, files, fallback := blastSymbolOrFallback(cg, bt, 3)
	var sb strings.Builder
	fmt.Fprintf(&sb, "Blast radius for %s (symbol):", bt.Label)
	if fallback {
		sb.WriteString("\n  (no resolved call-edge callers; file-level dependents:)")
		for _, n := range files {
			fmt.Fprintf(&sb, "\n  [%d] %s", n.Depth, n.Path)
		}
		if len(files) == 0 {
			sb.WriteString("\n  (none)")
		}
		return sb.String(), nil
	}
	for _, n := range syms {
		fmt.Fprintf(&sb, "\n  [%d] %s:%d  %s", n.Depth, n.Path, n.Line, n.Name)
	}
	if len(syms) == 0 {
		sb.WriteString("\n  (none)")
	}
	return sb.String(), nil
}

func runCompactContextPreview(ctx context.Context, repo, query string, budget int) (string, string, error) {
	db, err := openDB(repo)
	if err != nil {
		return "", "", err
	}
	defer db.Close()
	branch, err := currentBranchOrCreate(ctx, db)
	if err != nil {
		return "", "", err
	}
	res, err := compiler.BuildContext(ctx, db, repo, branch.ID, query, budget)
	if err != nil {
		return "", "", err
	}
	pill := fmt.Sprintf("context: %d items · %s", len(res.Packed), compiler.FormatSavings(res.UsedTokens, res.BaselineTokens, res.TouchedFiles, res.SavedPercent))
	if len(res.Packed) == 0 {
		return fmt.Sprintf("No matching context found for **%s**.", query), pill, nil
	}
	var fullFiles, sigFiles []string
	memCount := 0
	for _, p := range res.Packed {
		ref := p.Candidate.DisplayRef
		if p.Candidate.ItemKind == "memory_note" || p.Candidate.ItemKind == "briefing" {
			memCount++
			continue
		}
		if p.IncludeMode == "full" {
			fullFiles = append(fullFiles, fmt.Sprintf("`%s` (~%d tok)", ref, p.Tokens))
		} else {
			sigFiles = append(sigFiles, fmt.Sprintf("`%s` (~%d tok)", ref, p.Tokens))
		}
	}
	var sb strings.Builder
	fmt.Fprintf(&sb, "**Context preview for `%s`**\n\n", query)
	if len(fullFiles) == 0 && len(sigFiles) == 0 {
		if len(res.GrepHits) > 0 {
			fmt.Fprintf(&sb, "**Text matches only (%d):**\n_No indexed code symbols matched; only grep hits and briefing/notes are included._\n", len(res.GrepHits))
		} else {
			sb.WriteString("_No indexed code files matched — only briefing/notes are included (no unrelated files added). Try a symbol or file name._\n")
		}
	}
	if len(fullFiles) > 0 {
		fmt.Fprintf(&sb, "**Full code (%d):**\n", len(fullFiles))
		for _, f := range limitStrings(fullFiles, 5) {
			sb.WriteString("- " + f + "\n")
		}
		if len(fullFiles) > 5 {
			fmt.Fprintf(&sb, "- _... +%d more_\n", len(fullFiles)-5)
		}
	}
	if len(sigFiles) > 0 {
		fmt.Fprintf(&sb, "\n**Signatures only (%d):**\n", len(sigFiles))
		for _, f := range limitStrings(sigFiles, 4) {
			sb.WriteString("- " + f + "\n")
		}
		if len(sigFiles) > 4 {
			fmt.Fprintf(&sb, "- _... +%d more_\n", len(sigFiles)-4)
		}
	}
	if memCount > 0 {
		fmt.Fprintf(&sb, "\n**Notes / ADRs:** %d linked\n", memCount)
	}
	sb.WriteString("\n" + ui.RenderTokenBar(res.UsedTokens, budget, 60))
	sb.WriteString("\n\n_This is what `cos` packs automatically for an AI (0 tokens spent to preview)._")
	return sb.String(), pill, nil
}

func runLocalBrief(ctx context.Context, repo, query string, budget int) (string, string, error) {
	db, err := openDB(repo)
	if err != nil {
		return "", "", err
	}
	defer db.Close()
	branch, err := currentBranchOrCreate(ctx, db)
	if err != nil {
		return "", "", err
	}
	res, err := compiler.BuildContext(ctx, db, repo, branch.ID, query, budget)
	if err != nil {
		return "", "", err
	}
	var sb strings.Builder
	if len(res.Packed) == 0 {
		sb.WriteString("No matching context found.\n")
	} else {
		sb.WriteString("Local context brief:\n")
		for _, p := range res.Packed {
			ref := p.Candidate.DisplayRef
			sb.WriteString(fmt.Sprintf("- %s (%s, ~%d tok)\n", ref, p.IncludeMode, p.Tokens))
		}
	}
	if len(res.Anchors) > 0 {
		sb.WriteString("\nKey symbols: " + strings.Join(res.Anchors, ", ") + "\n")
	} else if len(res.GrepHits) == 0 && len(res.Packed) > 0 {
		sb.WriteString("\nNo direct symbol or file matched (briefing/notes only — no unrelated files added).\n")
	}
	memCount := 0
	for _, p := range res.Packed {
		if p.Candidate.ItemKind == "memory_note" {
			memCount++
		}
	}
	if memCount > 0 {
		sb.WriteString(fmt.Sprintf("\nMatching ADRs/notes: %d\n", memCount))
	}
	sb.WriteString("\n")
	sb.WriteString(ui.RenderTokenBar(res.UsedTokens, budget, 80))
	sb.WriteString("\n\nLocal mode · run /ai-provider to add a key, or /mcp to connect Antigravity / Claude / Cursor.")
	footer := fmt.Sprintf("context: %d items · %s", len(res.Packed), compiler.FormatSavings(res.UsedTokens, res.BaselineTokens, res.TouchedFiles, res.SavedPercent))
	return sb.String(), footer, nil
}

func runPatchReview(ctx context.Context, repo, diff string) (string, string, bool, error) {
	diffText := verify.ExtractDiffFromResponse(diff)
	if diffText == "" {
		diffText = diff
	}
	patches, err := verify.ParseUnifiedDiff(diffText)
	if err != nil {
		msg := "parse: " + err.Error()
		return msg, msg, false, nil
	}
	files, err := verify.BuildPatchedFiles(repo, patches)
	if err != nil {
		msg := "apply: " + err.Error()
		return msg, msg, false, nil
	}
	cfg, _ := config.Load(filepath.Join(repo, ".cos"))
	if cfg.Provider == "" {
		cfg = config.Default()
	}
	report := verify.CheckPatch(ctx, repo, patches, files, verify.CheckOptions{
		RunTypecheck: false,
		TypeChecker:  cfg.TypeChecker,
	})
	var full strings.Builder
	if report.Passed {
		full.WriteString("PASS\n")
	} else {
		full.WriteString("FAIL\n")
		for _, is := range report.Issues {
			fmt.Fprintf(&full, "%s | %s:%d | %s\n", is.Gate, is.File, is.Line, is.Message)
		}
	}
	if db, dbErr := openDB(repo); dbErr == nil {
		defer db.Close()
		if branch, brErr := db.GetCurrentBranch(ctx); brErr == nil {
			if gd, gdErr := db.LoadBranchGraph(ctx, branch.ID); gdErr == nil {
				cg := graph.Build(gd)
				for _, p := range patches {
					t := p.TargetPath()
					fid, _ := resolveTargetFile(cg, t)
					if fid == 0 {
						continue
					}
					deps := cg.BlastRadius(fid, 2)
					if len(deps) > 0 {
						fmt.Fprintf(&full, "Blast radius for %s:\n", t)
						for _, d := range deps {
							fmt.Fprintf(&full, "  [%d] %s\n", d.Depth, d.Path)
						}
					}
				}
			}
		}
	}
	short := "PASS"
	if !report.Passed {
		short = fmt.Sprintf("FAIL: %d issue(s)", len(report.Issues))
	}
	return short, full.String(), report.Passed, nil
}
