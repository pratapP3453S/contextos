package cli

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/pratapP3453S/contextos/internal/compiler"
	"github.com/pratapP3453S/contextos/internal/config"
	"github.com/pratapP3453S/contextos/internal/llm"
	"github.com/pratapP3453S/contextos/internal/orchestrator"
	"github.com/pratapP3453S/contextos/internal/ui"
	"github.com/spf13/cobra"
)

func newOrchestrateCmd() *cobra.Command {
	var role string
	var mode string
	var effort string
	var compare bool
	cmd := &cobra.Command{
		Use:   "orchestrate <query>",
		Short: "Run a query through the role orchestrator",
		Args:  cobra.MinimumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			query := strings.Join(args, " ")
			repo, err := resolveRepo()
			if err != nil {
				repo = "."
			}
			cfg, _ := config.Load(filepath.Join(repo, ".cos"))
			if !cmd.Flags().Changed("mode") && cfg.OrchestratorMode != "" {
				mode = cfg.OrchestratorMode
			}
			if !cmd.Flags().Changed("effort") && cfg.OrchestratorEffort != "" {
				effort = cfg.OrchestratorEffort
			}
			effRole := role
			effMode := mode
			if strings.EqualFold(mode, "off") {
				effMode = "single"
				if effRole == "" {
					effRole = "default"
				}
			} else if strings.EqualFold(mode, "manual") {
				effMode = "single"
			} else if effRole == "" {
				dec := orchestrator.ClassifyComplexity(collectComplexitySignals(cmd.Context(), repo, query))
				if effort != "" && !strings.EqualFold(effort, "auto") {
					dec.Effort = strings.ToLower(strings.TrimSpace(effort))
					dec.Reason = "explicit --effort=" + dec.Effort
					switch dec.Effort {
					case "low":
						dec.Role = "quick"
					case "high":
						dec.Role = "plan"
					default:
						dec.Role = "implement"
					}
				}
				effRole = dec.Role
				fmt.Fprintf(os.Stderr, "route: effort=%s role=%s (%s)\n", dec.Effort, dec.Role, dec.Reason)
			}
			return runOrchestrate(cmd.Context(), repo, query, effRole, effMode, compare, os.Stdout)
		},
	}
	cmd.Flags().StringVar(&role, "role", "", "explicit role (plan|implement|review|quick|default)")
	cmd.Flags().StringVar(&mode, "mode", "auto", "auto|manual|off|single")
	cmd.Flags().StringVar(&effort, "effort", "auto", "auto|low|medium|high")
	cmd.Flags().BoolVar(&compare, "compare", false, "run parallel lanes side by side")
	cmd.Flags().BoolVar(&compare, "parallel", false, "alias for --compare")
	return cmd
}

func collectComplexitySignals(ctx context.Context, repo, query string) orchestrator.ComplexitySignals {
	sig := orchestrator.ComplexitySignals{Query: query}
	db, err := openDB(repo)
	if err != nil {
		return sig
	}
	defer db.Close()
	branch, err := currentBranchOrCreate(ctx, db)
	if err != nil {
		return sig
	}
	compiled, err := compiler.BuildContext(ctx, db, repo, branch.ID, query, 4000)
	if err != nil {
		return sig
	}
	modSeen := map[string]bool{}
	for _, p := range compiled.Packed {
		if p.Candidate.ItemKind != "file" && p.Candidate.ItemKind != "symbol" {
			continue
		}
		ref := p.Candidate.DisplayRef
		if i := strings.IndexByte(ref, ':'); i > 0 {
			ref = ref[:i]
		}
		if dir := filepath.ToSlash(filepath.Dir(ref)); dir != "" && dir != "." {
			modSeen[dir] = true
		}
		if notes, nErr := db.ListMemoryForPath(ctx, ref); nErr == nil {
			for _, n := range notes {
				if n.NoteKind == "rejected" {
					sig.HasAvoid = true
					break
				}
			}
		}
	}
	sig.ModulesTouched = len(modSeen)
	sig.MaxCallers = len(compiled.Anchors)
	return sig
}

// compileOrchestrateContext builds the system prompt and budgeted code/briefing
// context for orchestrated and parallel-lane runs, falling back to the raw query
// when the repo is not yet indexed.
func compileOrchestrateContext(ctx context.Context, repo, query string) (string, string) {
	sysPrompt := defaultAskSystemPrompt(query)
	if strings.TrimSpace(repo) == "" {
		return sysPrompt, query
	}
	budget := 8000
	if cfg, err := config.Load(filepath.Join(repo, ".cos")); err == nil && cfg.TokenBudget > 0 {
		budget = cfg.TokenBudget
	}
	db, err := openDB(repo)
	if err != nil {
		return sysPrompt, query
	}
	defer db.Close()
	branch, err := currentBranchOrCreate(ctx, db)
	if err != nil {
		return sysPrompt, query
	}
	compiled, err := compiler.BuildContext(ctx, db, repo, branch.ID, query, budget)
	if err != nil || strings.TrimSpace(compiled.Prompt) == "" {
		return sysPrompt, query
	}
	return sysPrompt, compiled.Prompt
}

func runOrchestrate(ctx context.Context, repo, query, role, mode string, parallel bool, out io.Writer) error {
	s, err := config.NewProviderStore(nil)
	if err != nil {
		return err
	}
	profiles, err := s.List()
	if err != nil {
		return err
	}
	if len(profiles) == 0 {
		return fmt.Errorf("no provider profiles saved; run 'cos providers' setup first")
	}
	factory := func(p config.ProviderProfile, secret string) (llm.Provider, error) {
		if secret == "" {
			if sec, serr := config.ResolveSecret(p, nil); serr == nil {
				secret = sec
			}
		}
		return llm.NewProviderFromProfile(p, secret)
	}
	return runOrchestrateWith(ctx, repo, query, role, mode, parallel, profiles, factory, out)
}

func runOrchestrateWith(ctx context.Context, repo, query, role, mode string, parallel bool, profiles []config.ProviderProfile, factory orchestrator.ProviderFactory, out io.Writer) error {
	if ctx == nil {
		ctx = context.Background()
	}
	if len(profiles) == 0 {
		return fmt.Errorf("no provider profiles saved; run 'cos providers' setup first")
	}
	sysPrompt, prompt := compileOrchestrateContext(ctx, repo, query)
	msgs := []llm.ChatMessage{{Role: "user", Content: prompt}}

	if parallel {
		if len(profiles) < 2 {
			fmt.Fprintln(out, "Add a second provider in /ai-provider to compare lanes side by side.")
		}
		lProf := profiles[0]
		rProf := profiles[0]
		if len(profiles) > 1 {
			rProf = profiles[1]
		}
		lr, err := orchestrator.RunParallelLanes(ctx, lProf, rProf, config.ProviderProfile{}, orchestrator.Request{
			Query:    query,
			System:   sysPrompt,
			Messages: msgs,
			Factory:  factory,
		}, nil)
		if err != nil {
			return err
		}
		for _, w := range lr.Warnings {
			fmt.Fprintf(out, "note: %s\n", w)
		}
		fmt.Fprintln(out, ui.RenderLanesView(
			ui.LanePane{Title: lProf.Name, Content: lr.Left},
			ui.LanePane{Title: rProf.Name, Content: lr.Right},
			ui.LanePane{Title: "Result", Content: lr.Center},
			120,
			"auto",
		))
		return nil
	}

	res, err := orchestrator.RunOrchestrated(ctx, orchestrator.Request{
		Query:        query,
		System:       sysPrompt,
		ExplicitRole: role,
		Messages:     msgs,
		Profiles:     profiles,
		Factory:      factory,
		Mode:         mode,
	})
	if err != nil {
		return err
	}
	for _, w := range res.Warnings {
		fmt.Fprintf(out, "note: %s\n", w)
	}
	if res.ReasoningSummary != "" {
		fmt.Fprintf(out, "steps: %s\n", res.ReasoningSummary)
	}
	if res.Plan != "" {
		fmt.Fprintln(out, "=== PLAN ===")
		fmt.Fprintln(out, res.Plan)
	}
	if res.Review != "" {
		fmt.Fprintln(out, "=== REVIEW ===")
		fmt.Fprintln(out, res.Review)
	}
	fmt.Fprintln(out, res.Answer)
	return nil
}
