package store

import "database/sql"

// migrateConversations adds v2 columns to conversations if missing.
func migrateConversations(db *sql.DB) error {
	cols := map[string]bool{}
	rows2, err := db.Query("PRAGMA table_info(conversations)")
	if err != nil {
		return err
	}
	defer rows2.Close()
	for rows2.Next() {
		var cid int
		var name, ctype string
		var notnull, pk int
		var dflt sql.NullString
		if err := rows2.Scan(&cid, &name, &ctype, &notnull, &dflt, &pk); err != nil {
			return err
		}
		cols[name] = true
	}
	if !cols["parent_message_id"] {
		if _, err := db.Exec("ALTER TABLE conversations ADD COLUMN parent_message_id TEXT REFERENCES messages(id) ON DELETE SET NULL"); err != nil {
			return err
		}
	}
	if !cols["anchor_excerpt"] {
		if _, err := db.Exec("ALTER TABLE conversations ADD COLUMN anchor_excerpt TEXT NOT NULL DEFAULT ''"); err != nil {
			return err
		}
	}
	// index
	_, _ = db.Exec("CREATE INDEX IF NOT EXISTS idx_convs_parent ON conversations(parent_conv_id, parent_message_id)")
	_ = cols
	return nil
}