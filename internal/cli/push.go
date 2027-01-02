package cli

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/pratapP3453S/contextos/internal/git"
	"github.com/pratapP3453S/contextos/internal/memory"
	"github.com/pratapP3453S/contextos/internal/wiki"
	"github.com/spf13/cobra"
)

func newPushCmd() *cobra.Command {
	var opts SmartCommitOptions
	cmd := &cobra.Command{
		Use:   "push",
		Short: "Smart push: commit if dirty, sync memory, then push",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			repo, err := resolveRepo()
			if err != nil {
				return err
			}
			opts.Repo = repo
			return RunPush(cmd.Context(), opts)
		},
	}
	cmd.Flags().StringVarP(&opts.Message, "message", "m", "", "commit message when auto-committing")
	cmd.Flags().StringVar(&opts.Intent, "intent", "", "why note when auto-committing")
	cmd.Flags().BoolVarP(&opts.Yes, "yes", "y", false, "confirm without prompting")
	cmd.Flags().BoolVar(&opts.NoAI, "no-ai", false, "never call AI to draft message/intent")
	return cmd
}

// RunPush commits when the tree is dirty, syncs memory notes and pushes the
// current branch. It never force-pushes.
func RunPush(ctx context.Context, opts SmartCommitOptions) error {
	if ctx == nil {
		ctx = context.Background()
	}
	out := opts.Out
	if out == nil {
		out = os.Stdout
	}
	client, err := git.Open(opts.Repo)
	if err != nil {
		return fmt.Errorf("open git repo: %w", err)
	}
	// Auto-commit only when there are changes outside .cos/memory notes.
	changed, err := git.ListChangedFiles(opts.Repo)
	if err != nil {
		return err
	}
	changed = filterLocalCosFiles(changed)
	sensitiveSet := map[string]bool{}
	for _, s := range git.FindSensitiveFiles(changed) {
		sensitiveSet[s] = true
	}
	codeChanges := false
	for _, p := range changed {
		// .cos/memory and .cos/wiki are local ContextOS knowledge/handoff files
		// that regenerate after commits; they never trigger a code auto-commit.
		if strings.HasPrefix(p, ".cos/memory/") || strings.HasPrefix(p, ".cos/wiki/") || sensitiveSet[p] {
			continue
		}
		codeChanges = true
		break
	}
	if codeChanges {
		if _, _, err := RunSmartCommit(ctx, opts); err != nil {
			return err
		}
	}

	cosDir := filepath.Join(opts.Repo, ".cos")
	if db, err := openDB(opts.Repo); err == nil {
		if n, serr := memory.SyncDir(ctx, db, cosDir); serr == nil {
			fmt.Fprintf(out, "Memory notes synced: %d\n", n)
		}
		_, _ = wiki.UpdateNow(ctx, db, opts.Repo)
		db.Close()
	}

	branch, err := git.PushCurrentBranch(opts.Repo)
	if err != nil {
		return err
	}
	_, sha, _ := client.CurrentBranchAndHEAD()
	fmt.Fprintf(out, "Pushed branch %s (%s)\n", branch, sha)
	return nil
}

var _ io.Writer = os.Stdout
