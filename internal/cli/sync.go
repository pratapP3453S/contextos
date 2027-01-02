package cli

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/pratapP3453S/contextos/internal/config"
	"github.com/pratapP3453S/contextos/internal/memory"
	"github.com/pratapP3453S/contextos/internal/parser"
	"github.com/pratapP3453S/contextos/internal/store"
	"github.com/pratapP3453S/contextos/internal/wiki"
	"github.com/spf13/cobra"
)

func newSyncCmd() *cobra.Command {
	var watch bool
	cmd := &cobra.Command{
		Use:   "sync",
		Short: "Scan and index repository files",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			repo, err := resolveRepo()
			if err != nil {
				return err
			}
			return runSync(cmd.Context(), repo, watch)
		},
	}
	cmd.Flags().BoolVar(&watch, "watch", false, "watch for file changes and re-index")
	return cmd
}

// SyncRepo is the exported wrapper around runSync for tests and embedding.
func SyncRepo(ctx context.Context, repo string, watch bool) error { return runSync(ctx, repo, watch) }

// acquireSyncLock creates .cos/cache/sync.lock atomically so overlapping
// background git hooks coalesce instead of racing. Stale locks (>2m, e.g. power
// loss) are reclaimed automatically.
func acquireSyncLock(cosDir string) (release func(), acquired bool, elapsed time.Duration) {
	lockDir := filepath.Join(cosDir, "cache")
	_ = os.MkdirAll(lockDir, 0o755)
	lockPath := filepath.Join(lockDir, "sync.lock")
	if info, err := os.Stat(lockPath); err == nil {
		age := time.Since(info.ModTime())
		if age > store.StaleSyncWindow {
			_ = os.Remove(lockPath)
		} else {
			elapsed = age
		}
	}
	f, err := os.OpenFile(lockPath, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return func() {}, false, elapsed
	}
	_, _ = fmt.Fprintf(f, "%d\n", os.Getpid())
	_ = f.Close()
	return func() { _ = os.Remove(lockPath) }, true, 0
}

// listLocalGitBranches returns local Git branch names, or nil if git fails or
// this is not a Git repository (so callers never prune blindly).
func listLocalGitBranches(ctx context.Context, repo string) map[string]bool {
	gctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	cmd := exec.CommandContext(gctx, "git", "for-each-ref", "--format=%(refname:short)", "refs/heads/")
	cmd.Dir = repo
	out, err := cmd.Output()
	if err != nil {
		return nil
	}
	branches := map[string]bool{}
	for _, line := range strings.Split(strings.ReplaceAll(string(out), "\r\n", "\n"), "\n") {
		name := strings.TrimSpace(line)
		if name != "" {
			branches[name] = true
		}
	}
	if len(branches) == 0 {
		return nil
	}
	return branches
}

func runSync(ctx context.Context, repo string, watch bool) error {
	if ctx == nil {
		ctx = context.Background()
	}
	cosDir := filepath.Join(repo, ".cos")
	_ = hideCosDir(cosDir)
	releaseLock, gotLock, lockAge := acquireSyncLock(cosDir)
	if !gotLock && !watch {
		secs := int(lockAge.Seconds())
		if secs < 1 {
			secs = 1
		}
		fmt.Fprintf(os.Stderr, "Note: another cos sync is already running (started %ds ago, usually ~2-5s). Wait a moment or re-run 'cos sync' if you just switched branches.\n", secs)
		return nil
	}
	if gotLock {
		defer releaseLock()
	}
	cfg, err := config.Load(cosDir)
	if err != nil {
		return err
	}
	db, err := store.Open(filepath.Join(cosDir, "index.db"))
	if err != nil {
		return err
	}
	defer db.Close()

	branch, err := prepareBranch(ctx, repo, db)
	if err != nil {
		return err
	}
	syncOK := false
	_ = db.SetBranchSyncing(ctx, branch.ID, branch.HeadSHA)
	defer func() {
		_ = db.SetBranchSynced(context.Background(), branch.ID, branch.HeadSHA, syncOK)
	}()

	stats, err := parser.SyncRepo(ctx, db, repo, branch.ID, cfg)
	if err != nil {
		return err
	}
	memSynced := 0
	if n, err := memory.SyncDir(ctx, db, cosDir); err == nil {
		memSynced = n
		if n > 0 {
			fmt.Printf("Memory notes synced: %d\n", n)
		}
	}

	_, wikiExists := os.Stat(filepath.Join(repo, ".cos", "wiki", "README.md"))
	nothingChanged := stats.Parsed == 0 && stats.Deleted == 0 && memSynced == 0 && wikiExists == nil

	// Always resolve edges (cheap no-op when nothing is unresolved) so a previously
	// interrupted sync cannot leave unresolved call edges stranded forever.
	if _, err := db.ResolveEdges(ctx, branch.ID); err != nil {
		return err
	}
	if !nothingChanged {
		if ws, err := wiki.SyncWiki(ctx, db, repo, branch.ID); err == nil {
			fmt.Printf("Wiki synced: modules=%d generated=%d skipped=%d imported_docs=%d\n", ws.Modules, ws.Generated, ws.Skipped, ws.ImportedDocs)
		}
		fmt.Println(stats.String())
		if dirty, derr := gitChangedFiles(ctx, repo); derr == nil && len(dirty) > 0 {
			EnqueueAutoWikiEnrich(repo, dirty, "")
		}
	} else {
		fmt.Printf("Already synced — no file changes detected (%d skipped).\n", stats.Skipped)
	}
	_, _ = wiki.UpdateNow(ctx, db, repo)
	if pruned, perr := db.PruneStaleBranches(ctx, listLocalGitBranches(ctx, repo), store.DefaultMaxCachedBranches, store.DefaultBranchMaxAge); perr == nil && len(pruned) > 0 {
		fmt.Printf("Pruned stale branch cache(s): %s\n", strings.Join(pruned, ", "))
	}
	_, _ = db.PruneOldConversationStates(ctx, store.DefaultSessionStateMaxAge)
	syncOK = true

	if !watch {
		_ = db.Close()
		return nil
	}

	fmt.Println("Watching for changes... (press Ctrl+C to stop)")
	onUpdate := func() {
		_, _ = db.ResolveEdges(ctx, branch.ID)
		_, _ = wiki.SyncWiki(ctx, db, repo, branch.ID)
		_, _ = wiki.UpdateNow(ctx, db, repo)
	}
	if err := parser.WatchRepo(ctx, db, repo, branch.ID, cfg, onUpdate); err != nil && ctx.Err() == nil {
		return err
	}
	return nil
}
