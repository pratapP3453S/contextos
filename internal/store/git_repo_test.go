package store

import (
	"context"
	"testing"
)

func TestUpsertCommitAndListForFile(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	c := CommitRecord{
		SHA: "abc123", BranchName: "main", AuthorName: "A", AuthorEmail: "a@x.com",
		Message: "msg", FilesChanged: []string{"internal/auth/jwt.go", "other.go"}, CommittedAt: 100,
	}
	if err := db.UpsertCommit(ctx, c); err != nil {
		t.Fatal(err)
	}
	// Duplicate insert is ignored.
	if err := db.UpsertCommit(ctx, c); err != nil {
		t.Fatal(err)
	}
	list, err := db.ListCommitsForFile(ctx, "internal/auth/jwt.go", 5)
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 1 || list[0].SHA != "abc123" {
		t.Fatalf("list = %+v", list)
	}
	// Partial path must not match via LIKE.
	list2, _ := db.ListCommitsForFile(ctx, "auth/jwt.go", 5)
	for _, r := range list2 {
		if r.SHA == "abc123" {
			t.Fatal("LIKE false positive matched partial path")
		}
	}
}

func TestResolveEdges(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	branchID, _ := db.UpsertBranch(ctx, "main", "abc", true)

	if _, err := db.ReplaceParsedFile(ctx, branchID, ParsedFileRecord{
		Path: "types/types.go", Language: "go", ContentHash: "h1", SizeBytes: 1, IndexedAt: 1,
		Symbols: []ParsedSymbolRecord{{LocalIdx: 0, ParentLocalIdx: -1, Name: "User", QualifiedName: "types.User", Kind: "type", Signature: "type User struct", StartLine: 1, EndLine: 3, BodyHash: "b1"}},
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ReplaceParsedFile(ctx, branchID, ParsedFileRecord{
		Path: "service.go", Language: "go", ContentHash: "h2", SizeBytes: 1, IndexedAt: 1,
		Symbols: []ParsedSymbolRecord{{LocalIdx: 0, ParentLocalIdx: -1, Name: "GetUser", QualifiedName: "GetUser", Kind: "function", Signature: "func GetUser()", StartLine: 1, EndLine: 5, BodyHash: "b2"}},
		Edges:   []ParsedEdgeRecord{{SrcSymbolLocalIdx: 0, EdgeKind: "imports", DstRawName: `"demo/types"`}},
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ReplaceParsedFile(ctx, branchID, ParsedFileRecord{
		Path: "web/app.ts", Language: "ts", ContentHash: "h3", SizeBytes: 1, IndexedAt: 1,
		Symbols: []ParsedSymbolRecord{{LocalIdx: 0, ParentLocalIdx: -1, Name: "run", QualifiedName: "run", Kind: "function", Signature: "function run()", StartLine: 1, EndLine: 3, BodyHash: "b3"}},
		Edges:   []ParsedEdgeRecord{{SrcSymbolLocalIdx: 0, EdgeKind: "imports", DstRawName: "import { x } from './util';"}},
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ReplaceParsedFile(ctx, branchID, ParsedFileRecord{
		Path: "web/util.ts", Language: "ts", ContentHash: "h4", SizeBytes: 1, IndexedAt: 1,
		Symbols: []ParsedSymbolRecord{{LocalIdx: 0, ParentLocalIdx: -1, Name: "x", QualifiedName: "x", Kind: "function", Signature: "function x()", StartLine: 1, EndLine: 3, BodyHash: "b4"}},
	}); err != nil {
		t.Fatal(err)
	}

	n, err := db.ResolveEdges(ctx, branchID)
	if err != nil {
		t.Fatal(err)
	}
	if n != 2 {
		t.Fatalf("resolved = %d, want 2", n)
	}
	gd, err := db.LoadBranchGraph(ctx, branchID)
	if err != nil {
		t.Fatal(err)
	}
	byID := map[int64]GraphFile{}
	for _, f := range gd.Files {
		byID[f.ID] = f
	}
	resolved := 0
	for _, e := range gd.Edges {
		if e.Kind == "imports" && e.DstFileID != 0 {
			resolved++
			if byID[e.SrcFileID].Path == "service.go" && byID[e.DstFileID].Path != "types/types.go" {
				t.Errorf("service.go resolved to %s", byID[e.DstFileID].Path)
			}
			if byID[e.SrcFileID].Path == "web/app.ts" && byID[e.DstFileID].Path != "web/util.ts" {
				t.Errorf("app.ts resolved to %s", byID[e.DstFileID].Path)
			}
		}
	}
	if resolved != 2 {
		t.Fatalf("resolved edges in graph = %d", resolved)
	}
}
