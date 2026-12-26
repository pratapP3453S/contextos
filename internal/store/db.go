package store

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"

	"github.com/oklog/ulid/v2"
	_ "modernc.org/sqlite"
)

// DB wraps the SQLite connection.
type DB struct {
	SQL  *sql.DB
	Path string
}

// Open opens (or creates) the SQLite database at dbPath and applies the schema.
func Open(dbPath string) (*DB, error) {
	if err := os.MkdirAll(filepath.Dir(dbPath), 0o755); err != nil {
		return nil, err
	}
	sqldb, err := sql.Open("sqlite", dbPath)
	if err != nil {
		return nil, err
	}
	sqldb.SetMaxOpenConns(1)

	for _, pragma := range []string{
		"PRAGMA journal_mode = WAL;",
		"PRAGMA busy_timeout = 5000;",
		"PRAGMA foreign_keys = ON;",
	} {
		if _, err := sqldb.Exec(pragma); err != nil {
			sqldb.Close()
			return nil, err
		}
	}
	if _, err := sqldb.Exec(SchemaSQL); err != nil {
		sqldb.Close()
		return nil, err
	}
	// Idempotent v1 -> v2 migration: add columns if missing.
	if err := migrateConversations(sqldb); err != nil {
		sqldb.Close()
		return nil, err
	}
	if _, err := sqldb.Exec(
		"INSERT OR IGNORE INTO meta(key, value, updated_at) VALUES('schema_version', ?, strftime('%s','now')*1000)",
		SchemaVersion,
	); err != nil {
		sqldb.Close()
		return nil, err
	}
	// Update schema version.
	_, _ = sqldb.Exec("UPDATE meta SET value = ?, updated_at = strftime('%s','now')*1000 WHERE key = 'schema_version'", SchemaVersion)
	return &DB{SQL: sqldb, Path: dbPath}, nil
}

// Close closes the database.
func (d *DB) Close() error {
	if d == nil || d.SQL == nil {
		return nil
	}
	return d.SQL.Close()
}

// WithTx runs fn inside a transaction, committing on nil error.
func (d *DB) WithTx(ctx context.Context, fn func(*sql.Tx) error) error {
	tx, err := d.SQL.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	if err := fn(tx); err != nil {
		_ = tx.Rollback()
		return err
	}
	return tx.Commit()
}

// NewID returns a new ULID string.
func NewID() string {
	return ulid.Make().String()
}
