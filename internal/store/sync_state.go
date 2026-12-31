package store

import (
	"context"
	"strconv"
	"strings"
	"time"
)

// StaleSyncWindow treats an abandoned "syncing" marker (e.g. power loss or
// killed background hook) as interrupted after 2 minutes.
const StaleSyncWindow = 2 * time.Minute

// BranchSyncStatus captures MVCC-like snapshot metadata for a branch stored in
// the existing meta table (no schema migration required).
type BranchSyncStatus struct {
	BranchID   string
	State      string // "ready" | "syncing"
	HeadSHA    string
	IndexedSHA string
	StartedAt  int64
	Stale      bool
}

func (s BranchSyncStatus) IsSyncingOrBehind() bool {
	if s.State == "syncing" && !s.Stale {
		return true
	}
	return s.HeadSHA != "" && s.IndexedSHA != "" && s.HeadSHA != s.IndexedSHA
}

func syncKey(branchID, field string) string {
	return "sync." + field + "." + branchID
}

// SetBranchSyncing records that a background or foreground sync has started
// for branchID at headSHA.
func (d *DB) SetBranchSyncing(ctx context.Context, branchID, headSHA string) error {
	if d == nil || strings.TrimSpace(branchID) == "" {
		return nil
	}
	now := strconv.FormatInt(time.Now().UnixMilli(), 10)
	_ = d.SetMeta(ctx, syncKey(branchID, "state"), "syncing")
	_ = d.SetMeta(ctx, syncKey(branchID, "head"), headSHA)
	return d.SetMeta(ctx, syncKey(branchID, "started"), now)
}

// SetBranchSynced atomically records the completed snapshot SHA (or clears
// "syncing" on failure without advancing IndexedSHA).
func (d *DB) SetBranchSynced(ctx context.Context, branchID, indexedSHA string, succeeded bool) error {
	if d == nil || strings.TrimSpace(branchID) == "" {
		return nil
	}
	if succeeded && indexedSHA != "" {
		_ = d.SetMeta(ctx, syncKey(branchID, "indexed"), indexedSHA)
	}
	return d.SetMeta(ctx, syncKey(branchID, "state"), "ready")
}

// GetBranchSyncStatus reads the MVCC snapshot status for branchID using the
// WAL read-only pool. Automatically flags stale "syncing" markers.
func (d *DB) GetBranchSyncStatus(ctx context.Context, branchID string) BranchSyncStatus {
	st := BranchSyncStatus{BranchID: branchID, State: "ready"}
	if d == nil || strings.TrimSpace(branchID) == "" {
		return st
	}
	readMeta := func(k string) string {
		var v string
		if err := d.reader().QueryRowContext(ctx, `SELECT value FROM meta WHERE key = ?`, k).Scan(&v); err != nil {
			return ""
		}
		return v
	}
	if v := readMeta(syncKey(branchID, "state")); v != "" {
		st.State = v
	}
	st.HeadSHA = readMeta(syncKey(branchID, "head"))
	st.IndexedSHA = readMeta(syncKey(branchID, "indexed"))
	if raw := readMeta(syncKey(branchID, "started")); raw != "" {
		st.StartedAt, _ = strconv.ParseInt(raw, 10, 64)
	}
	if st.State == "syncing" && st.StartedAt > 0 {
		if time.Since(time.UnixMilli(st.StartedAt)) > StaleSyncWindow {
			st.Stale = true
		}
	}
	return st
}
