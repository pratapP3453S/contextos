package store

import (
	"context"
	"database/sql"
	"errors"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"time"

	"github.com/oklog/ulid/v2"
	_ "modernc.org/sqlite"
)

// DB wraps the SQLite writer connection and a bounded WAL read-only pool.
type DB struct {
	SQL        *sql.DB
	Read       *sql.DB
	Path       string
	writeEpoch atomic.Uint64
}

// BranchGraphStamp uniquely identifies the indexed graph state of a branch
// across both in-process writes and external processes (e.g. git hooks).
type BranchGraphStamp struct {
	WriteEpoch   uint64
	FileCount    int64
	MaxIndexedAt int64
	EdgeCount    int64
	MaxEdgeID    int64
	SymCount     int64
	MaxSymID     int64
}

// buildSQLiteDSN builds a file: URI carrying per-connection pragmas so every
// pooled connection keeps busy_timeout, foreign_keys and WAL settings.
func buildSQLiteDSN(dbPath string, readOnly bool) (string, error) {
	abs, err := filepath.Abs(dbPath)
	if err != nil {
		return "", err
	}
	slashed := filepath.ToSlash(abs)
	if !strings.HasPrefix(slashed, "/") {
		slashed = "/" + slashed
	}
	params := "_pragma=busy_timeout(5000)&_pragma=foreign_keys(1)"
	if readOnly {
		params = "mode=ro&" + params + "&_pragma=query_only(1)"
	} else {
		// synchronous=NORMAL is crash-safe in WAL mode without fsyncing every commit;
		// _txlock=immediate avoids SQLite read-to-write upgrade deadlocks in WithTx.
		params += "&_pragma=synchronous(NORMAL)&_txlock=immediate"
	}
	u := url.URL{
		Scheme:   "file",
		Path:     slashed,
		RawQuery: params,
	}
	return u.String(), nil
}

// reader returns the bounded WAL read-only pool, falling back to SQL if a DB
// struct was constructed directly without Read.
func (d *DB) reader() *sql.DB {
	if d.Read != nil {
		return d.Read
	}
	return d.SQL
}

// Open opens (or creates) the SQLite database at dbPath in WAL mode with a
// single serialized writer connection and a bounded read-only pool.
func Open(dbPath string) (*DB, error) {
	if err := os.MkdirAll(filepath.Dir(dbPath), 0o755); err != nil {
		return nil, err
	}
	writeDSN, err := buildSQLiteDSN(dbPath, false)
	if err != nil {
		return nil, err
	}
	sqldb, err := sql.Open("sqlite", writeDSN)
	if err != nil {
		return nil, err
	}
	sqldb.SetMaxOpenConns(1)
	sqldb.SetMaxIdleConns(1)

	// Enable incremental auto-vacuum on fresh databases before creating tables
	// so future deletions can reclaim disk space without a blocking full VACUUM.
	var pageCount int
	if err := sqldb.QueryRow("PRAGMA page_count;").Scan(&pageCount); err == nil && pageCount == 0 {
		_, _ = sqldb.Exec("PRAGMA auto_vacuum = INCREMENTAL;")
	}
	if _, err := sqldb.Exec("PRAGMA journal_mode = WAL;"); err != nil {
		sqldb.Close()
		return nil, err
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

	readDSN, err := buildSQLiteDSN(dbPath, true)
	if err != nil {
		sqldb.Close()
		return nil, err
	}
	readDB, err := sql.Open("sqlite", readDSN)
	if err != nil {
		sqldb.Close()
		return nil, err
	}
	readConns := runtime.GOMAXPROCS(0)
	if readConns < 2 {
		readConns = 2
	} else if readConns > 4 {
		readConns = 4
	}
	readDB.SetMaxOpenConns(readConns)
	readDB.SetMaxIdleConns(2)
	readDB.SetConnMaxIdleTime(2 * time.Minute)
	if err := readDB.Ping(); err != nil {
		readDB.Close()
		sqldb.Close()
		return nil, err
	}
	return &DB{SQL: sqldb, Read: readDB, Path: dbPath}, nil
}

// Close closes the read pool first so SQLite can cleanly checkpoint WAL on the
// final writer connection close.
func (d *DB) Close() error {
	if d == nil {
		return nil
	}
	var rErr, wErr error
	if d.Read != nil {
		rErr = d.Read.Close()
	}
	if d.SQL != nil {
		wErr = d.SQL.Close()
	}
	return errors.Join(rErr, wErr)
}

// BranchGraphStamp returns a lightweight fingerprint of the branch's indexed
// files, symbols, and edges so callers can safely reuse cached graphs.
func (d *DB) BranchGraphStamp(ctx context.Context, branchID string) (BranchGraphStamp, error) {
	var s BranchGraphStamp
	s.WriteEpoch = d.writeEpoch.Load()
	err := d.reader().QueryRowContext(ctx, `
		SELECT
			(SELECT COUNT(*) FROM files WHERE branch_id = ?),
			(SELECT COALESCE(MAX(indexed_at), 0) FROM files WHERE branch_id = ?),
			(SELECT COUNT(*) FROM edges WHERE branch_id = ?),
			(SELECT COALESCE(MAX(id), 0) FROM edges WHERE branch_id = ?),
			(SELECT COUNT(*) FROM symbols s JOIN files f ON f.id = s.file_id WHERE f.branch_id = ?),
			(SELECT COALESCE(MAX(s.id), 0) FROM symbols s JOIN files f ON f.id = s.file_id WHERE f.branch_id = ?)
	`, branchID, branchID, branchID, branchID, branchID, branchID).Scan(
		&s.FileCount, &s.MaxIndexedAt, &s.EdgeCount, &s.MaxEdgeID, &s.SymCount, &s.MaxSymID,
	)
	return s, err
}

// Compact truncates the SQLite WAL file and reclaims freelist pages when
// incremental auto_vacuum is enabled, keeping .cos/index.db bounded.
func (d *DB) Compact(ctx context.Context) error {
	if d == nil || d.SQL == nil {
		return nil
	}
	if _, err := d.SQL.ExecContext(ctx, "PRAGMA wal_checkpoint(TRUNCATE);"); err != nil {
		return err
	}
	_, err := d.SQL.ExecContext(ctx, "PRAGMA incremental_vacuum;")
	return err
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
	if err := tx.Commit(); err != nil {
		return err
	}
	d.writeEpoch.Add(1)
	return nil
}

// NewID returns a new ULID string.
func NewID() string {
	return ulid.Make().String()
}
