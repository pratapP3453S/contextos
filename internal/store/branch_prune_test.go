package store

import (
	"context"
	"fmt"
	"testing"
	"time"
)

func TestPruneStaleBranchesAllScenarios(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()

	// Helper to set exact updated_at on a branch.
	setAge := func(id string, age time.Duration) {
		ts := time.Now().Add(-age).UnixMilli()
		if _, err := db.SQL.ExecContext(ctx, `UPDATE branches SET updated_at = ? WHERE id = ?`, ts, id); err != nil {
			t.Fatal(err)
		}
	}

	// Scenario A: a -> b -> a (both active in Git & recent -> nothing pruned).
	aID, _ := db.UpsertBranch(ctx, "main", "shaA", false)
	bID, _ := db.UpsertBranch(ctx, "feat/b", "shaB", true)
	setAge(aID, 1*time.Hour)
	setAge(bID, 10*time.Minute)
	if pruned, err := db.PruneStaleBranches(ctx, map[string]bool{"main": true, "feat/b": true}, 10, 30*24*time.Hour); err != nil || len(pruned) != 0 {
		t.Fatalf("Scenario A expected 0 pruned, got %v (err=%v)", pruned, err)
	}

	// Scenario B: Deleted Git branch + cascaded files & sync meta keys cleaned up.
	delID, _ := db.UpsertBranch(ctx, "feat/deleted", "shaD", false)
	_ = db.SetBranchSyncing(ctx, delID, "shaD")
	_, _ = db.ReplaceParsedFile(ctx, delID, ParsedFileRecord{
		Path: "gone.go", Language: "go", ContentHash: "h", SizeBytes: 10, TokenCount: 2, IndexedAt: 1,
	})
	// Scenario C: Current branch (feat/b) is NEVER deleted even when missing from validGitBranches & very old.
	setAge(bID, 90*24*time.Hour)
	// Scenario F: Old inactive branch (>30d) pruned even if still in Git.
	oldID, _ := db.UpsertBranch(ctx, "feat/old", "shaO", false)
	setAge(oldID, 45*24*time.Hour)

	pruned, err := db.PruneStaleBranches(ctx, map[string]bool{"main": true, "feat/old": true}, 10, 30*24*time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	if len(pruned) != 2 {
		t.Fatalf("expected 2 pruned (feat/deleted + feat/old), got %v", pruned)
	}
	if got := db.GetBranchName(ctx, bID); got != "feat/b" {
		t.Fatalf("current branch feat/b must never be pruned, got %q", got)
	}
	if got := db.GetBranchName(ctx, delID); got != "" {
		t.Fatalf("deleted branch should be gone, got %q", got)
	}
	var metaLeft int
	_ = db.reader().QueryRowContext(ctx, `SELECT COUNT(*) FROM meta WHERE key LIKE ?`, "%."+delID).Scan(&metaLeft)
	if metaLeft != 0 {
		t.Fatalf("expected 0 orphan sync meta keys for deleted branch, got %d", metaLeft)
	}

	// Scenario D: maxKeep caps inactive branches (LRU by updated_at).
	for i := 0; i < 4; i++ {
		id, _ := db.UpsertBranch(ctx, fmt.Sprintf("feat/lru-%d", i), "sha", false)
		setAge(id, time.Duration(i+1)*time.Hour)
	}
	// Passing nil validGitBranches tests Scenario E (git failure must not wipe all branches).
	prunedLRU, err := db.PruneStaleBranches(ctx, nil, 2, 30*24*time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	// main (1h) + lru-0 (1h) + lru-1 (2h) + lru-2 (3h) + lru-3 (4h) = 5 inactive -> keep 2, prune 3.
	if len(prunedLRU) != 3 {
		t.Fatalf("Scenario D/E expected 3 inactive pruned, got %v", prunedLRU)
	}
	if got := db.GetBranchName(ctx, bID); got != "feat/b" {
		t.Fatal("current branch must still survive LRU pruning")
	}
}
