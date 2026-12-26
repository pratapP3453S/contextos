package cli

import (
	"context"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/pratapP3453S/contextos/internal/config"
	"github.com/pratapP3453S/contextos/internal/llm"
	"github.com/pratapP3453S/contextos/internal/orchestrator"
	"github.com/pratapP3453S/contextos/internal/ui"
	"github.com/spf13/cobra"
)

func newOrchestrateCmd() *cobra.Command {
	var role string
	var mode string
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
			return runOrchestrate(cmd.Context(), repo, query, role, mode, compare, os.Stdout)
		},
	}
	cmd.Flags().StringVar(&role, "role", "", "explicit role (plan|implement|review|quick|default)")
	cmd.Flags().StringVar(&mode, "mode", "auto", "auto or single")
	cmd.Flags().BoolVar(&compare, "compare", false, "run parallel lanes side by side")
	cmd.Flags().BoolVar(&compare, "parallel", false, "alias for --compare")
	return cmd
}

func runOrchestrate(ctx context.Context, repo, query, role, mode string, parallel bool, out io.Writer) error {
	if ctx == nil {
		ctx = context.Background()
	}
	_ = repo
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
			Messages: []llm.ChatMessage{{Role: "user", Content: query}},
			Factory:  factory,
		}, nil)
		if err != nil {
			return err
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
		ExplicitRole: role,
		Messages:     []llm.ChatMessage{{Role: "user", Content: query}},
		Profiles:     profiles,
		Factory:      factory,
		Mode:         mode,
	})
	if err != nil {
		return err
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
