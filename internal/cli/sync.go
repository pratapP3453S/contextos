package cli

import (
	"context"
	"fmt"
	"os"
	"path/filepath"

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

func runSync(ctx context.Context, repo string, watch bool) error {
	if ctx == nil {
		ctx = context.Background()
	}
	cosDir := filepath.Join(repo, ".cos")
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
