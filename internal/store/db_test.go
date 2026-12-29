package store

import (
	"context"
	"database/sql"
	"fmt"
	"path/filepath"
	"sync"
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

func TestWALSplitPoolAndPragmas(t *testing.T) {
	// Include spaces and '#' to verify file: URI escaping on Windows and Unix.
	dbPath := filepath.Join(t.TempDir(), "my dir #1", "index.db")
	db, err := Open(dbPath)
	if err != nil {
		t.Fatalf("Open with special chars: %v", err)
	}
	defer db.Close()

	var mode string
	if err := db.SQL.QueryRow(`PRAGMA journal_mode`).Scan(&mode); err != nil || mode != "wal" {
		t.Fatalf("expected wal mode, got %q (err=%v)", mode, err)
	}
	for name, pool := range map[string]*sql.DB{"writer": db.SQL, "reader": db.Read} {
		var busy, fk int
		if err := pool.QueryRow(`PRAGMA busy_timeout`).Scan(&busy); err != nil || busy != 5000 {
			t.Fatalf("%s busy_timeout=%d err=%v", name, busy, err)
		}
		if err := pool.QueryRow(`PRAGMA foreign_keys`).Scan(&fk); err != nil || fk != 1 {
			t.Fatalf("%s foreign_keys=%d err=%v", name, fk, err)
		}
	}
	var qo int
	if err := db.Read.QueryRow(`PRAGMA query_only`).Scan(&qo); err != nil || qo != 1 {
		t.Fatalf("reader query_only=%d err=%v", qo, err)
	}
	if _, err := db.Read.Exec(`INSERT INTO meta(key, value, updated_at) VALUES('ro_test', '1', 1)`); err == nil {
		t.Fatal("expected write on reader pool to fail")
	}

	// Real-time visibility: writes on db.SQL are visible on db.Read immediately.
	ctx := context.Background()
	branchID, err := db.UpsertBranch(ctx, "main", "sha1", true)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.ReplaceParsedFile(ctx, branchID, ParsedFileRecord{
		Path: "wal.go", Language: "go", ContentHash: "h1", SizeBytes: 40, TokenCount: 10, IndexedAt: 1,
		Symbols: []ParsedSymbolRecord{
			{LocalIdx: 0, ParentLocalIdx: -1, Name: "LiveSym", QualifiedName: "pkg.LiveSym", Kind: "function", Signature: "func LiveSym()", StartLine: 1, EndLine: 2, BodyHash: "b1"},
		},
		Edges: []ParsedEdgeRecord{
			{SrcSymbolLocalIdx: 0, EdgeKind: "calls", DstRawName: "Helper"},
		},
	}); err != nil {
		t.Fatal(err)
	}
	if hits, err := db.FindSymbolsExactOnBranch(ctx, branchID, "LiveSym"); err != nil || len(hits) != 1 {
		t.Fatalf("expected immediate visibility on reader pool, got %+v err=%v", hits, err)
	}
	gd, err := db.LoadBranchGraph(ctx, branchID)
	if err != nil || len(gd.Files) != 1 || len(gd.Symbols) != 1 || len(gd.Edges) != 1 {
		t.Fatalf("unexpected graph snapshot: %+v err=%v", gd, err)
	}
}

func TestWALConcurrentReadsAndWrites(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	branchID, err := db.UpsertBranch(ctx, "main", "sha1", true)
	if err != nil {
		t.Fatal(err)
	}

	const writes = 40
	errCh := make(chan error, 64)
	done := make(chan struct{})
	var wg sync.WaitGroup
	for r := 0; r < 4; r++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for {
				select {
				case <-done:
					return
				default:
					gd, err := db.LoadBranchGraph(ctx, branchID)
					if err != nil {
						errCh <- err
						return
					}
					// Each write transaction adds 1 file + 1 symbol + 1 edge atomically;
					// the WAL snapshot must never observe a torn count.
					if len(gd.Files) != len(gd.Symbols) || len(gd.Files) != len(gd.Edges) {
						errCh <- fmt.Errorf("torn snapshot: files=%d syms=%d edges=%d", len(gd.Files), len(gd.Symbols), len(gd.Edges))
						return
					}
					if _, err := db.SearchSymbolsPrefixOnBranch(ctx, branchID, "sym", 5); err != nil {
						errCh <- err
						return
					}
				}
			}
		}()
	}

	for i := 0; i < writes; i++ {
		if _, err := db.ReplaceParsedFile(ctx, branchID, ParsedFileRecord{
			Path: fmt.Sprintf("f%d.go", i), Language: "go", ContentHash: fmt.Sprintf("h%d", i), SizeBytes: 40, TokenCount: 10, IndexedAt: int64(i),
			Symbols: []ParsedSymbolRecord{
				{LocalIdx: 0, ParentLocalIdx: -1, Name: fmt.Sprintf("Sym%d", i), QualifiedName: fmt.Sprintf("pkg.Sym%d", i), Kind: "function", Signature: "func Sym()", StartLine: 1, EndLine: 2, BodyHash: "b"},
			},
			Edges: []ParsedEdgeRecord{
				{SrcSymbolLocalIdx: 0, EdgeKind: "calls", DstRawName: "Other"},
			},
		}); err != nil {
			close(done)
			wg.Wait()
			t.Fatalf("write %d failed: %v", i, err)
		}
	}
	close(done)
	wg.Wait()
	close(errCh)
	for err := range errCh {
		t.Fatalf("concurrent reader error: %v", err)
	}
	if hashes, err := db.ListFileHashes(ctx, branchID); err != nil || len(hashes) != writes {
		t.Fatalf("expected %d files after concurrent run, got %d (err=%v)", writes, len(hashes), err)
	}
}

func TestAutoVacuumCompactAndBranchStamp(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()

	var av int
	if err := db.SQL.QueryRow(`PRAGMA auto_vacuum`).Scan(&av); err != nil {
		t.Fatal(err)
	}
	if av != 2 { // 2 == INCREMENTAL
		t.Fatalf("expected incremental auto_vacuum (2), got %d", av)
	}

	branchID, err := db.UpsertBranch(ctx, "main", "sha1", true)
	if err != nil {
		t.Fatal(err)
	}
	s1, err := db.BranchGraphStamp(ctx, branchID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.ReplaceParsedFile(ctx, branchID, ParsedFileRecord{
		Path: "a.go", Language: "go", ContentHash: "h1", SizeBytes: 20, TokenCount: 5, IndexedAt: 10,
		Symbols: []ParsedSymbolRecord{{LocalIdx: 0, ParentLocalIdx: -1, Name: "Foo", QualifiedName: "p.Foo", Kind: "function", Signature: "func Foo()", StartLine: 1, EndLine: 2, BodyHash: "b"}},
	}); err != nil {
		t.Fatal(err)
	}
	s2, err := db.BranchGraphStamp(ctx, branchID)
	if err != nil {
		t.Fatal(err)
	}
	if s1 == s2 {
		t.Fatalf("expected BranchGraphStamp to change after write: %+v == %+v", s1, s2)
	}
	if err := db.Compact(ctx); err != nil {
		t.Fatalf("Compact failed: %v", err)
	}
}

func TestListMemoryForModulesPast100(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	// Insert target note first (oldest) so a LIMIT 100 query would miss it.
	if _, err := db.UpsertMemoryNote(ctx, MemoryNote{
		NoteKind: "adr", Title: "Billing Design", Body: "core rules",
		FilePath: ".cos/memory/decisions/billing.md", TargetPath: "internal/billing",
		Source: "human", Status: "active", CreatedAt: 1, UpdatedAt: 1,
	}); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 120; i++ {
		if _, err := db.UpsertMemoryNote(ctx, MemoryNote{
			NoteKind: "adr", Title: fmt.Sprintf("Other %d", i), Body: "x",
			FilePath: fmt.Sprintf(".cos/memory/decisions/other-%d.md", i), TargetPath: "internal/other",
			Source: "human", Status: "active", CreatedAt: int64(i + 2), UpdatedAt: int64(i + 2),
		}); err != nil {
			t.Fatal(err)
		}
	}
	got, err := db.ListMemoryForModules(ctx, []string{"billing"})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].Title != "Billing Design" {
		t.Fatalf("ListMemoryForModules got %+v", got)
	}
}
