package store

import (
	"context"
	"testing"
)

func TestCallsEdgesSurviveTargetReindexAndDelete(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	branchID, err := db.UpsertBranch(ctx, "main", "abc", true)
	if err != nil {
		t.Fatal(err)
	}

	svcRec := func(hash, bodyHash string) ParsedFileRecord {
		return ParsedFileRecord{
			Path: "pkg/service.go", Language: "go", ContentHash: hash, SizeBytes: 40, IndexedAt: 1,
			Symbols: []ParsedSymbolRecord{
				{LocalIdx: 0, ParentLocalIdx: -1, Name: "GetUser", QualifiedName: "GetUser", Kind: "function", Signature: "func GetUser() string", StartLine: 3, EndLine: 5, BodyHash: bodyHash},
			},
		}
	}
	callerRec := ParsedFileRecord{
		Path: "pkg/caller.go", Language: "go", ContentHash: "c1", SizeBytes: 40, IndexedAt: 1,
		Symbols: []ParsedSymbolRecord{
			{LocalIdx: 0, ParentLocalIdx: -1, Name: "Run", QualifiedName: "Run", Kind: "function", Signature: "func Run()", StartLine: 1, EndLine: 3, BodyHash: "cb"},
		},
		Edges: []ParsedEdgeRecord{{SrcSymbolLocalIdx: 0, EdgeKind: "calls", DstRawName: "GetUser"}},
	}
	otherRec := ParsedFileRecord{
		Path: "other/service.go", Language: "go", ContentHash: "o1", SizeBytes: 40, IndexedAt: 1,
		Symbols: []ParsedSymbolRecord{
			{LocalIdx: 0, ParentLocalIdx: -1, Name: "GetUser", QualifiedName: "GetUser", Kind: "function", Signature: "func GetUser() string", StartLine: 1, EndLine: 3, BodyHash: "ob"},
		},
	}

	serviceFileID, err := db.ReplaceParsedFile(ctx, branchID, svcRec("s1", "b1"))
	if err != nil {
		t.Fatal(err)
	}
	callerFileID, err := db.ReplaceParsedFile(ctx, branchID, callerRec)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.ReplaceParsedFile(ctx, branchID, otherRec); err != nil {
		t.Fatal(err)
	}

	findCallEdge := func() GraphEdge {
		gd, err := db.LoadBranchGraph(ctx, branchID)
		if err != nil {
			t.Fatal(err)
		}
		for _, e := range gd.Edges {
			if e.Kind == "calls" && e.SrcFileID == callerFileID {
				return e
			}
		}
		return GraphEdge{}
	}
	findSymID := func(fileID int64, name string) int64 {
		gd, err := db.LoadBranchGraph(ctx, branchID)
		if err != nil {
			t.Fatal(err)
		}
		for _, s := range gd.Symbols {
			if s.FileID == fileID && s.Name == name {
				return s.ID
			}
		}
		return 0
	}

	// Initial resolve: global name is ambiguous (2 GetUser symbols), must resolve via same-dir package.
	if n, err := db.ResolveEdges(ctx, branchID); err != nil || n != 1 {
		t.Fatalf("initial ResolveEdges = %d, %v; want 1", n, err)
	}
	oldSymID := findSymID(serviceFileID, "GetUser")
	e := findCallEdge()
	if e.ID == 0 || e.DstSymbolID != oldSymID || e.DstFileID != serviceFileID {
		t.Fatalf("initial call edge not resolved to same-dir GetUser: %+v (oldSymID=%d)", e, oldSymID)
	}

	// Re-index ONLY the target file (caller hash unchanged so SyncRepo would skip it).
	serviceFileID2, err := db.ReplaceParsedFile(ctx, branchID, svcRec("s2", "b2"))
	if err != nil {
		t.Fatal(err)
	}
	if serviceFileID2 != serviceFileID {
		t.Fatalf("file id changed: %d -> %d", serviceFileID, serviceFileID2)
	}
	e = findCallEdge()
	if e.ID == 0 {
		t.Fatal("incoming call edge row was deleted when target symbols were replaced")
	}
	if e.DstSymbolID != 0 {
		t.Fatalf("expected dst_symbol_id unlinked to NULL after reindex, got %d", e.DstSymbolID)
	}
	if _, err := db.ResolveEdges(ctx, branchID); err != nil {
		t.Fatal(err)
	}
	newSymID := findSymID(serviceFileID, "GetUser")
	if newSymID == 0 || newSymID == oldSymID {
		t.Fatalf("expected new symbol id after reindex, old=%d new=%d", oldSymID, newSymID)
	}
	if e = findCallEdge(); e.DstSymbolID != newSymID {
		t.Fatalf("call edge not relinked to new symbol id: got %d want %d", e.DstSymbolID, newSymID)
	}

	// Remove the target symbol everywhere: edge must remain unresolved with stale links cleared.
	emptySvc := svcRec("s3", "")
	emptySvc.Symbols = nil
	if _, err := db.ReplaceParsedFile(ctx, branchID, emptySvc); err != nil {
		t.Fatal(err)
	}
	emptyOther := otherRec
	emptyOther.ContentHash = "o2"
	emptyOther.Symbols = nil
	if _, err := db.ReplaceParsedFile(ctx, branchID, emptyOther); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ResolveEdges(ctx, branchID); err != nil {
		t.Fatal(err)
	}
	if e = findCallEdge(); e.ID == 0 || e.DstSymbolID != 0 || e.DstFileID != 0 {
		t.Fatalf("expected unresolved edge with cleared links after symbol removal, got %+v", e)
	}

	// Delete target file entirely, then recreate it: unchanged caller edge must survive and re-resolve.
	if _, err := db.DeleteMissingFiles(ctx, branchID, map[string]bool{"pkg/caller.go": true, "other/service.go": true}); err != nil {
		t.Fatal(err)
	}
	if e = findCallEdge(); e.ID == 0 || e.DstFileID != 0 || e.DstSymbolID != 0 {
		t.Fatalf("expected caller edge to survive target file deletion unresolved, got %+v", e)
	}
	recreatedFileID, err := db.ReplaceParsedFile(ctx, branchID, svcRec("s4", "b4"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.ResolveEdges(ctx, branchID); err != nil {
		t.Fatal(err)
	}
	recreatedSymID := findSymID(recreatedFileID, "GetUser")
	if e = findCallEdge(); recreatedSymID == 0 || e.DstSymbolID != recreatedSymID || e.DstFileID != recreatedFileID {
		t.Fatalf("edge not re-resolved after target file recreated: %+v (sym=%d)", e, recreatedSymID)
	}
}
