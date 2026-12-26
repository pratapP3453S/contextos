package store

import (
	"context"
	"database/sql"
	"errors"
	"time"
)

// Branch mirrors a row in the branches table.
type Branch struct {
	ID        string
	Name      string
	HeadSHA   string
	IsCurrent bool
	UpdatedAt int64
}

// SetMeta upserts a key/value pair into meta.
func (d *DB) SetMeta(ctx context.Context, key, value string) error {
	_, err := d.SQL.ExecContext(ctx,
		`INSERT INTO meta(key, value, updated_at) VALUES(?, ?, ?)
		 ON CONFLICT(key) DO UPDATE SET value = excluded.value, updated_at = excluded.updated_at`,
		key, value, time.Now().UnixMilli())
	return err
}

// GetMeta returns a meta value.
func (d *DB) GetMeta(ctx context.Context, key string) (string, error) {
	var v string
	err := d.SQL.QueryRowContext(ctx, `SELECT value FROM meta WHERE key = ?`, key).Scan(&v)
	return v, err
}

// UpsertBranch inserts or updates a branch by name and returns its ID.
// If isCurrent is true, all other branches are marked not current.
func (d *DB) UpsertBranch(ctx context.Context, name, headSHA string, isCurrent bool) (string, error) {
	var id string
	now := time.Now().UnixMilli()
	err := d.WithTx(ctx, func(tx *sql.Tx) error {
		if isCurrent {
			if _, err := tx.ExecContext(ctx, `UPDATE branches SET is_current = 0`); err != nil {
				return err
			}
		}
		var existing string
		err := tx.QueryRowContext(ctx, `SELECT id FROM branches WHERE name = ?`, name).Scan(&existing)
		switch {
		case errors.Is(err, sql.ErrNoRows):
			id = NewID()
			_, err = tx.ExecContext(ctx,
				`INSERT INTO branches(id, name, head_sha, is_current, updated_at) VALUES(?, ?, ?, ?, ?)`,
				id, name, headSHA, boolToInt(isCurrent), now)
			return err
		case err != nil:
			return err
		default:
			id = existing
			_, err = tx.ExecContext(ctx,
				`UPDATE branches SET head_sha = ?, is_current = ?, updated_at = ? WHERE id = ?`,
				headSHA, boolToInt(isCurrent), now, id)
			return err
		}
	})
	return id, err
}

// GetCurrentBranch returns the branch row with is_current = 1.
func (d *DB) GetCurrentBranch(ctx context.Context) (Branch, error) {
	var b Branch
	var cur int
	err := d.SQL.QueryRowContext(ctx,
		`SELECT id, name, head_sha, is_current, updated_at FROM branches WHERE is_current = 1 LIMIT 1`).
		Scan(&b.ID, &b.Name, &b.HeadSHA, &cur, &b.UpdatedAt)
	b.IsCurrent = cur == 1
	if errors.Is(err, sql.ErrNoRows) {
		return b, errors.New("no current branch")
	}
	return b, err
}

func boolToInt(b bool) int {
	if b {
		return 1
	}
	return 0
}
