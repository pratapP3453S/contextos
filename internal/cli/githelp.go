package cli

import (
	"context"
	"path/filepath"

	"github.com/pratapP3453S/contextos/internal/git"
	"github.com/pratapP3453S/contextos/internal/memory"
	"github.com/pratapP3453S/contextos/internal/store"
)

// prepareBranch detects the active Git branch/HEAD, upserts it and syncs commits.
// Non-git directories fall back to ("local", "NO_GIT").
func prepareBranch(ctx context.Context, repo string, db *store.DB) (store.Branch, error) {
	branchName, headSHA := "local", "NO_GIT"

	if gc, err := git.Open(repo); err == nil {
		if b, s, err := gc.CurrentBranchAndHEAD(); err == nil {
			branchName, headSHA = b, s
			if commits, cerr := gc.ListCommits(200); cerr == nil {
				recs := make([]store.CommitRecord, 0, len(commits))
				for _, c := range commits {
					rec := store.CommitRecord{
						SHA:          c.SHA,
						BranchName:   branchName,
						AuthorName:   c.AuthorName,
						AuthorEmail:  c.AuthorEmail,
						Message:      c.Message,
						ParentSHAs:   c.ParentSHAs,
						FilesChanged: c.FilesChanged,
						CommittedAt:  c.CommittedAt,
					}
					_ = db.UpsertCommit(ctx, rec)
					recs = append(recs, rec)
				}
				_, _ = memory.IngestRevertedCommits(ctx, db, filepath.Join(repo, ".cos"), recs)
			}
		}
	}

	id, err := db.UpsertBranch(ctx, branchName, headSHA, true)
	if err != nil {
		return store.Branch{}, err
	}
	return store.Branch{ID: id, Name: branchName, HeadSHA: headSHA, IsCurrent: true}, nil
}
