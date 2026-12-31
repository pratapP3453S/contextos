package store

import (
	"context"
	"strconv"
	"testing"
	"time"
)

func TestBranchSyncStateMVCCAndStaleRecovery(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	branchID, err := db.UpsertBranch(ctx, "staging", "sha111", true)
	if err != nil {
		t.Fatal(err)
	}

	// Steady state before first sync: ready, not behind.
	if st := db.GetBranchSyncStatus(ctx, branchID); st.IsSyncingOrBehind() {
		t.Fatalf("expected initial status ready, got %+v", st)
	}

	// Mark syncing -> visible as syncing immediately.
	if err := db.SetBranchSyncing(ctx, branchID, "sha222"); err != nil {
		t.Fatal(err)
	}
	st := db.GetBranchSyncStatus(ctx, branchID)
	if !st.IsSyncingOrBehind() || st.State != "syncing" || st.HeadSHA != "sha222" {
		t.Fatalf("expected syncing status, got %+v", st)
	}

	// Failed sync clears syncing WITHOUT advancing IndexedSHA.
	if err := db.SetBranchSynced(ctx, branchID, "sha222", false); err != nil {
		t.Fatal(err)
	}
	st = db.GetBranchSyncStatus(ctx, branchID)
	if st.State != "ready" || st.IndexedSHA != "" {
		t.Fatalf("expected ready with empty IndexedSHA on failure, got %+v", st)
	}

	// Successful sync advances IndexedSHA to match HeadSHA.
	if err := db.SetBranchSynced(ctx, branchID, "sha222", true); err != nil {
		t.Fatal(err)
	}
	st = db.GetBranchSyncStatus(ctx, branchID)
	if st.IsSyncingOrBehind() || st.IndexedSHA != "sha222" {
		t.Fatalf("expected synced snapshot at sha222, got %+v", st)
	}

	// Simulate power loss mid-sync (stale > 2m timestamp).
	old := strconv.FormatInt(time.Now().Add(-5*time.Minute).UnixMilli(), 10)
	_ = db.SetMeta(ctx, syncKey(branchID, "state"), "syncing")
	_ = db.SetMeta(ctx, syncKey(branchID, "started"), old)
	st = db.GetBranchSyncStatus(ctx, branchID)
	if !st.Stale {
		t.Fatalf("expected stale flag on old syncing marker, got %+v", st)
	}
}
