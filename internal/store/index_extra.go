package store

import (
	"context"
	"database/sql"
)

// DeleteFileByPath deletes one file row (and its symbols/FTS/edges) by path.
func (d *DB) DeleteFileByPath(ctx context.Context, branchID, path string) error {
	return d.WithTx(ctx, func(tx *sql.Tx) error {
		var id int64
		err := tx.QueryRowContext(ctx, `SELECT id FROM files WHERE branch_id = ? AND path = ?`, branchID, path).Scan(&id)
		if err != nil {
			if err == sql.ErrNoRows {
				return nil
			}
			return err
		}
		if err := deleteSymbolsFTSForFile(ctx, tx, id); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM files WHERE id = ?`, id); err != nil {
			return err
		}
		return nil
	})
}
