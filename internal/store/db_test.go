package store

import (
	"context"
	"database/sql"
	"path/filepath"
	"testing"
)

func openTestDB(t *testing.T) *DB {
	t.Helper()
	db, err := Open(filepath.Join(t.TempDir(), "index.db"))
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(func() { db.Close() })
	return db
}

func TestSchemaTablesAndFTS(t *testing.T) {
	db := openTestDB(t)
	want := []string{
		"meta", "branches", "files", "symbols", "edges", "commits",
		"memory_notes", "conversations", "messages", "message_context_items",
		"tool_calls", "patches", "symbols_fts", "memory_fts", "messages_fts",
	}
	for _, name := range want {
		var n int
		err := db.SQL.QueryRow(`SELECT COUNT(*) FROM sqlite_master WHERE name = ?`, name).Scan(&n)
		if err != nil || n == 0 {
			t.Errorf("table %s missing (err=%v)", name, err)
		}
	}
}

func TestForeignKeysPragma(t *testing.T) {
	db := openTestDB(t)
	var fk int
	if err := db.SQL.QueryRow(`PRAGMA foreign_keys`).Scan(&fk); err != nil {
		t.Fatal(err)
	}
	if fk != 1 {
		t.Fatalf("expected foreign_keys=1, got %d", fk)
	}
}

func TestSymbolsFTSSearch(t *testing.T) {
	db := openTestDB(t)
	if _, err := db.SQL.Exec(
		`INSERT INTO symbols_fts(symbol_id, qualified_name, signature, docstring) VALUES('1','auth.ValidateToken','func ValidateToken(s string) error','validates tokens')`,
	); err != nil {
		t.Fatal(err)
	}
	var id string
	if err := db.SQL.QueryRow(
		`SELECT symbol_id FROM symbols_fts WHERE symbols_fts MATCH 'ValidateToken'`,
	).Scan(&id); err != nil {
		t.Fatalf("FTS match: %v", err)
	}
	if id != "1" {
		t.Fatalf("got symbol_id %q", id)
	}
}

func TestUpsertBranchAndCurrent(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	mainID, err := db.UpsertBranch(ctx, "main", "abc", true)
	if err != nil {
		t.Fatal(err)
	}
	featID, err := db.UpsertBranch(ctx, "feat/a", "def", true)
	if err != nil {
		t.Fatal(err)
	}
	// Updating by name keeps the original ID.
	againID, err := db.UpsertBranch(ctx, "main", "ghi", false)
	if err != nil {
		t.Fatal(err)
	}
	if againID != mainID {
		t.Fatalf("branch id changed: %s != %s", againID, mainID)
	}
	if featID == mainID {
		t.Fatal("expected different ids")
	}
	rows, err := db.SQL.Query(`SELECT name, is_current FROM branches ORDER BY name`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	for rows.Next() {
		var name string
		var cur int
		if err := rows.Scan(&name, &cur); err != nil {
			t.Fatal(err)
		}
		if name == "feat/a" && cur != 1 {
			t.Fatal("feat/a should be current")
		}
		if name == "main" && cur != 0 {
			t.Fatal("main should not be current")
		}
	}
	cur, err := db.GetCurrentBranch(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if cur.Name != "feat/a" {
		t.Fatalf("current branch = %q", cur.Name)
	}
}

func TestMetaRoundTrip(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	if err := db.SetMeta(ctx, "repo_root_name", "demo"); err != nil {
		t.Fatal(err)
	}
	v, err := db.GetMeta(ctx, "repo_root_name")
	if err != nil {
		t.Fatal(err)
	}
	if v != "demo" {
		t.Fatalf("got %q", v)
	}
	if err := db.SetMeta(ctx, "repo_root_name", "demo2"); err != nil {
		t.Fatal(err)
	}
	v, _ = db.GetMeta(ctx, "repo_root_name")
	if v != "demo2" {
		t.Fatalf("upsert failed, got %q", v)
	}
}

func TestGetMetaMissing(t *testing.T) {
	db := openTestDB(t)
	if _, err := db.GetMeta(context.Background(), "nope"); err != sql.ErrNoRows {
		t.Fatalf("expected sql.ErrNoRows, got %v", err)
	}
}
