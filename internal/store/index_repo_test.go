package store

import (
	"context"
	"strings"
	"testing"
)

func TestReplaceDeleteAndFTS(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	branchID, err := db.UpsertBranch(ctx, "main", "abc", true)
	if err != nil {
		t.Fatal(err)
	}
	pf := ParsedFileRecord{
		Path: "auth/jwt.go", Language: "go", ContentHash: "h1", SizeBytes: 10, IndexedAt: 1,
		Symbols: []ParsedSymbolRecord{
			{LocalIdx: 0, ParentLocalIdx: -1, Name: "ValidateToken", QualifiedName: "auth.ValidateToken", Kind: "function", Signature: "func ValidateToken(t string) error", Docstring: "validates", StartLine: 1, EndLine: 5, BodyHash: "b"},
		},
		Edges: []ParsedEdgeRecord{
			{SrcSymbolLocalIdx: 0, EdgeKind: "calls", DstRawName: "Parse"},
		},
	}
	if _, err := db.ReplaceParsedFile(ctx, branchID, pf); err != nil {
		t.Fatal(err)
	}
	hits, err := db.SearchSymbolsFTS(ctx, "ValidateToken", 5)
	if err != nil {
		t.Fatal(err)
	}
	if len(hits) != 1 || hits[0].Name != "ValidateToken" {
		t.Fatalf("hits: %+v", hits)
	}

	// Replace with a different symbol: old FTS row must be gone.
	pf.Symbols = []ParsedSymbolRecord{
		{LocalIdx: 0, ParentLocalIdx: -1, Name: "ParseJWT", QualifiedName: "auth.ParseJWT", Kind: "function", Signature: "func ParseJWT()", StartLine: 1, EndLine: 2, BodyHash: "b2"},
	}
	pf.ContentHash = "h2"
	if _, err := db.ReplaceParsedFile(ctx, branchID, pf); err != nil {
		t.Fatal(err)
	}
	if hits, _ := db.SearchSymbolsFTS(ctx, "ValidateToken", 5); len(hits) != 0 {
		t.Fatalf("stale FTS rows found: %+v", hits)
	}
	var ftsCount int
	_ = db.SQL.QueryRow(`SELECT COUNT(*) FROM symbols_fts`).Scan(&ftsCount)
	if ftsCount != 1 {
		t.Fatalf("expected 1 FTS row, got %d", ftsCount)
	}

	// Delete the file: no orphan FTS rows.
	n, err := db.DeleteMissingFiles(ctx, branchID, map[string]bool{})
	if err != nil {
		t.Fatal(err)
	}
	if n != 1 {
		t.Fatalf("deleted = %d", n)
	}
	_ = db.SQL.QueryRow(`SELECT COUNT(*) FROM symbols_fts`).Scan(&ftsCount)
	if ftsCount != 0 {
		t.Fatalf("orphan FTS rows after delete: %d", ftsCount)
	}
}

func TestSearchSymbolsFTSPunctuation(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	branchID, _ := db.UpsertBranch(ctx, "main", "abc", true)
	_, err := db.ReplaceParsedFile(ctx, branchID, ParsedFileRecord{
		Path: "a.go", Language: "go", ContentHash: "h", SizeBytes: 1, IndexedAt: 1,
		Symbols: []ParsedSymbolRecord{
			{LocalIdx: 0, ParentLocalIdx: -1, Name: "Handler", QualifiedName: "pkg.Handler", Kind: "function", Signature: "func Handler()", StartLine: 1, EndLine: 1, BodyHash: "b"},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{"pkg.Handler", "Handler()", "foo-bar.baz", "!!!", ""} {
		if _, err := db.SearchSymbolsFTS(ctx, q, 5); err != nil {
			t.Errorf("query %q caused error: %v", q, err)
		}
	}
}

func TestSearchSymbolsFTSOnBranch(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	b1, err := db.UpsertBranch(ctx, "b1", "h1", false)
	if err != nil {
		t.Fatal(err)
	}
	b2, err := db.UpsertBranch(ctx, "b2", "h2", true)
	if err != nil {
		t.Fatal(err)
	}
	pf := ParsedFileRecord{
		Path: "svc.go", Language: "go", ContentHash: "h", SizeBytes: 10, IndexedAt: 1,
		Symbols: []ParsedSymbolRecord{
			{LocalIdx: 0, ParentLocalIdx: -1, Name: "SharedName", QualifiedName: "pkg.SharedName", Kind: "function", Signature: "func SharedName()", StartLine: 1, EndLine: 2, BodyHash: "b"},
		},
	}
	if _, err := db.ReplaceParsedFile(ctx, b1, pf); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ReplaceParsedFile(ctx, b2, pf); err != nil {
		t.Fatal(err)
	}

	scoped, err := db.SearchSymbolsFTSOnBranch(ctx, b2, "SharedName", 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(scoped) != 1 {
		t.Fatalf("expected 1 branch-scoped hit, got %d", len(scoped))
	}
	for _, h := range scoped {
		var br string
		if err := db.SQL.QueryRow(`SELECT f.branch_id FROM symbols s JOIN files f ON f.id = s.file_id WHERE s.id = ?`, h.ID).Scan(&br); err != nil {
			t.Fatal(err)
		}
		if br != b2 {
			t.Fatalf("scoped search returned symbol from branch %s, want %s", br, b2)
		}
	}
	// Unscoped SearchSymbolsFTS keeps legacy cross-branch behavior for existing callers.
	if all, err := db.SearchSymbolsFTS(ctx, "SharedName", 10); err != nil || len(all) != 2 {
		t.Fatalf("unscoped SearchSymbolsFTS expected 2 hits, got %d (err=%v)", len(all), err)
	}
}

func TestIndexedSymbolLookupsAndFileList(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	b1, err := db.UpsertBranch(ctx, "b1", "h1", false)
	if err != nil {
		t.Fatal(err)
	}
	b2, err := db.UpsertBranch(ctx, "b2", "h2", true)
	if err != nil {
		t.Fatal(err)
	}
	f1, err := db.ReplaceParsedFile(ctx, b1, ParsedFileRecord{
		Path: "old.go", Language: "go", ContentHash: "h0", SizeBytes: 1, IndexedAt: 1,
		Symbols: []ParsedSymbolRecord{
			{LocalIdx: 0, ParentLocalIdx: -1, Name: "ValidateToken", QualifiedName: "auth.ValidateToken", Kind: "function", Signature: "func ValidateToken()", StartLine: 1, EndLine: 2, BodyHash: "x"},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	f2, err := db.ReplaceParsedFile(ctx, b2, ParsedFileRecord{
		Path: "auth.go", Language: "go", ContentHash: "h1", SizeBytes: 400, TokenCount: 100, IndexedAt: 1,
		Symbols: []ParsedSymbolRecord{
			{LocalIdx: 0, ParentLocalIdx: -1, Name: "ValidateToken", QualifiedName: "auth.ValidateToken", Kind: "function", Signature: "func ValidateToken()", StartLine: 1, EndLine: 2, BodyHash: "a"},
			{LocalIdx: 1, ParentLocalIdx: -1, Name: "ValidateUser", QualifiedName: "auth.ValidateUser", Kind: "function", Signature: "func ValidateUser()", StartLine: 4, EndLine: 5, BodyHash: "b"},
			{LocalIdx: 2, ParentLocalIdx: -1, Name: "TopLevel", QualifiedName: "TopLevel", Kind: "function", Signature: "func TopLevel()", StartLine: 7, EndLine: 8, BodyHash: "c"},
			{LocalIdx: 3, ParentLocalIdx: -1, Name: "get_user", QualifiedName: "auth.get_user", Kind: "function", Signature: "func get_user()", StartLine: 10, EndLine: 11, BodyHash: "d"},
			{LocalIdx: 4, ParentLocalIdx: -1, Name: "getXuser", QualifiedName: "auth.getXuser", Kind: "function", Signature: "func getXuser()", StartLine: 13, EndLine: 14, BodyHash: "e"},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if f1 == f2 {
		t.Fatal("expected distinct file IDs")
	}

	// Exact match: case-insensitive, branch-scoped, deduplicated when name == qualified_name.
	exact, err := db.FindSymbolsExactOnBranch(ctx, b2, "validatetoken")
	if err != nil || len(exact) != 1 || exact[0].FileID != f2 {
		t.Fatalf("exact short name: got %+v err=%v", exact, err)
	}
	exactQ, err := db.FindSymbolsExactOnBranch(ctx, b2, "AUTH.VALIDATETOKEN")
	if err != nil || len(exactQ) != 1 || exactQ[0].FileID != f2 {
		t.Fatalf("exact qualified name: got %+v err=%v", exactQ, err)
	}
	exactDup, err := db.FindSymbolsExactOnBranch(ctx, b2, "toplevel")
	if err != nil || len(exactDup) != 1 {
		t.Fatalf("expected deduplicated match for TopLevel, got %+v err=%v", exactDup, err)
	}
	if empty, err := db.FindSymbolsExactOnBranch(ctx, b2, ""); err != nil || len(empty) != 0 {
		t.Fatalf("empty exact lookup should return empty, got %+v err=%v", empty, err)
	}

	// Prefix match: branch-scoped, literal underscore (must not match getXuser), limit respected.
	pref, err := db.SearchSymbolsPrefixOnBranch(ctx, b2, "val", 1)
	if err != nil || len(pref) != 1 || pref[0].FileID != f2 || pref[0].Name != "ValidateToken" {
		t.Fatalf("prefix val limit=1: got %+v err=%v", pref, err)
	}
	prefAll, err := db.SearchSymbolsPrefixOnBranch(ctx, b2, "auth.val", 10)
	if err != nil || len(prefAll) != 2 {
		t.Fatalf("prefix auth.val: got %+v err=%v", prefAll, err)
	}
	prefLit, err := db.SearchSymbolsPrefixOnBranch(ctx, b2, "get_", 10)
	if err != nil || len(prefLit) != 1 || prefLit[0].Name != "get_user" {
		t.Fatalf("prefix get_ should be literal, got %+v err=%v", prefLit, err)
	}
	if prefPct, err := db.SearchSymbolsPrefixOnBranch(ctx, b2, "%", 10); err != nil || len(prefPct) != 0 {
		t.Fatalf("prefix %% should be literal and empty, got %+v err=%v", prefPct, err)
	}

	// ListSymbolsForFile returns only symbols in f2.
	fileSyms, err := db.ListSymbolsForFile(ctx, f2)
	if err != nil || len(fileSyms) != 5 {
		t.Fatalf("ListSymbolsForFile(f2): got %d err=%v", len(fileSyms), err)
	}
	for _, s := range fileSyms {
		if s.FileID != f2 || s.FilePath != "auth.go" {
			t.Fatalf("unexpected row in ListSymbolsForFile: %+v", s)
		}
	}
	hashes, err := db.ListFileHashes(ctx, b2)
	if err != nil {
		t.Fatal(err)
	}
	if hr := hashes["auth.go"]; hr.SizeBytes != 400 || hr.TokenCount != 100 {
		t.Fatalf("ListFileHashes(auth.go): got %+v, want SizeBytes=400 TokenCount=100", hr)
	}

	// Verify SQLite uses the lowercase expression indexes for prefix queries.
	var details []string
	planRows, err := db.SQL.QueryContext(ctx, `EXPLAIN QUERY PLAN
		SELECT s.id FROM symbols s JOIN files f ON f.id = s.file_id
		WHERE s.id IN (
			SELECT id FROM symbols WHERE LOWER(qualified_name) >= 'val' AND LOWER(qualified_name) <= 'val' || char(1114111)
			UNION
			SELECT id FROM symbols WHERE LOWER(name) >= 'val' AND LOWER(name) <= 'val' || char(1114111)
		) AND f.branch_id = ?`, b2)
	if err != nil {
		t.Fatal(err)
	}
	defer planRows.Close()
	for planRows.Next() {
		var id, parent, notused int
		var detail string
		if err := planRows.Scan(&id, &parent, &notused, &detail); err != nil {
			t.Fatal(err)
		}
		details = append(details, detail)
	}
	plan := strings.Join(details, "\n")
	if !strings.Contains(plan, "idx_symbols_qname_lower") || !strings.Contains(plan, "idx_symbols_name_lower") {
		t.Fatalf("expected query plan to use lowercase symbol indexes, got:\n%s", plan)
	}
}
