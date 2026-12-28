package store

import (
	"context"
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
