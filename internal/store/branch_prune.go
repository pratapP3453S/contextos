package store

import (
	"context"
	"database/sql"
	"sort"
	"strings"
	"time"
)

const (
	// DefaultMaxCachedBranches keeps the active branch plus up to 10 most recent
	// inactive branches indexed locally so switching back is instant.
	DefaultMaxCachedBranches = 10
	// DefaultBranchMaxAge prunes inactive branch caches untouched for 30 days.
	DefaultBranchMaxAge = 30 * 24 * time.Hour
)

// PruneStaleBranches removes obsolete branch indexes (and their cascaded
// files/symbols/edges plus sync.* meta keys) while guaranteeing the current
// branch is never deleted. When validGitBranches is nil or empty, deleted-branch
// matching is skipped safely so a failed git command can never wipe the index.
func (d *DB) PruneStaleBranches(ctx context.Context, validGitBranches map[string]bool, maxKeep int, maxAge time.Duration) ([]string, error) {
	if d == nil || d.SQL == nil {
		return nil, nil
	}
	if maxKeep <= 0 {
		maxKeep = DefaultMaxCachedBranches
	}
	if maxAge <= 0 {
		maxAge = DefaultBranchMaxAge
	}

	type branchRow struct {
		id        string
		name      string
		isCurrent bool
		updatedAt int64
	}
	rows, err := d.reader().QueryContext(ctx, `SELECT id, name, is_current, updated_at FROM branches`)
	if err != nil {
		return nil, err
	}
	var all []branchRow
	for rows.Next() {
		var r branchRow
		var cur int
		if err := rows.Scan(&r.id, &r.name, &cur, &r.updatedAt); err != nil {
			rows.Close()
			return nil, err
		}
		r.isCurrent = cur == 1
		all = append(all, r)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}

	cutoff := time.Now().Add(-maxAge).UnixMilli()
	checkGit := len(validGitBranches) > 0

	var toDelete []branchRow
	var keptInactive []branchRow
	for _, b := range all {
		if b.isCurrent {
			continue
		}
		if checkGit && !validGitBranches[b.name] {
			toDelete = append(toDelete, b)
			continue
		}
		if b.updatedAt > 0 && b.updatedAt < cutoff {
			toDelete = append(toDelete, b)
			continue
		}
		keptInactive = append(keptInactive, b)
	}

	// Cap total inactive branches kept to maxKeep (LRU by updated_at).
	sort.Slice(keptInactive, func(i, j int) bool {
		return keptInactive[i].updatedAt > keptInactive[j].updatedAt
	})
	if len(keptInactive) > maxKeep {
		toDelete = append(toDelete, keptInactive[maxKeep:]...)
	}
	if len(toDelete) == 0 {
		return nil, nil
	}

	deletedNames := make([]string, 0, len(toDelete))
	if err := d.WithTx(ctx, func(tx *sql.Tx) error {
		for _, b := range toDelete {
			if _, e := tx.ExecContext(ctx, `DELETE FROM branches WHERE id = ?`, b.id); e != nil {
				return e
			}
			for _, field := range []string{"state", "head", "indexed", "started"} {
				_, _ = tx.ExecContext(ctx, `DELETE FROM meta WHERE key = ?`, syncKey(b.id, field))
			}
			deletedNames = append(deletedNames, b.name)
		}
		return nil
	}); err != nil {
		return nil, err
	}
	_ = d.Compact(ctx)
	return deletedNames, nil
}

// GetBranchName returns the display name of branchID, or empty string if unknown.
func (d *DB) GetBranchName(ctx context.Context, branchID string) string {
	if d == nil || strings.TrimSpace(branchID) == "" {
		return ""
	}
	var name string
	if err := d.reader().QueryRowContext(ctx, `SELECT name FROM branches WHERE id = ?`, branchID).Scan(&name); err != nil {
		return ""
	}
	return name
}
