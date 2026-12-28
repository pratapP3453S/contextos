package graph

import (
	"testing"

	"github.com/pratapP3453S/contextos/internal/store"
)

func TestSymbolBlastRadiusAndTargetResolution(t *testing.T) {
	gd := store.GraphData{
		Files: []store.GraphFile{
			{ID: 1, Path: "routes.go", Language: "go"},
			{ID: 2, Path: "service.go", Language: "go"},
			{ID: 3, Path: "importer_only.go", Language: "go"},
			{ID: 4, Path: "service_test.go", Language: "go"},
			{ID: 5, Path: "chain.go", Language: "go"},
		},
		Symbols: []store.GraphSymbol{
			{ID: 10, FileID: 2, Name: "GetUser", QualifiedName: "GetUser", Kind: "function", StartLine: 5},
			{ID: 11, FileID: 1, Name: "Handle", QualifiedName: "Handle", Kind: "function", StartLine: 10},
			{ID: 12, FileID: 4, Name: "TestGetUser", QualifiedName: "TestGetUser", Kind: "function", StartLine: 4},
			{ID: 13, FileID: 5, Name: "Top", QualifiedName: "Top", Kind: "function", StartLine: 2},
		},
		Edges: []store.GraphEdge{
			{ID: 1, SrcFileID: 1, DstFileID: 2, SrcSymbolID: 11, DstSymbolID: 10, Kind: "calls"},
			{ID: 2, SrcFileID: 4, DstFileID: 2, SrcSymbolID: 12, DstSymbolID: 10, Kind: "calls"},
			{ID: 3, SrcFileID: 5, DstFileID: 1, SrcSymbolID: 13, DstSymbolID: 11, Kind: "calls"},
			{ID: 4, SrcFileID: 3, DstFileID: 2, Kind: "imports"},
		},
	}
	cg := Build(gd)

	symImpact := cg.SymbolBlastRadius([]int64{10}, 3)
	byID := map[int64]SymbolImpactNode{}
	for _, n := range symImpact {
		byID[n.SymbolID] = n
	}
	if len(symImpact) != 3 {
		t.Fatalf("expected 3 symbol callers, got %+v", symImpact)
	}
	if n, ok := byID[11]; !ok || n.Depth != 1 || n.Path != "routes.go" || n.Line != 10 {
		t.Fatalf("Handle caller wrong: %+v", n)
	}
	if n, ok := byID[12]; !ok || n.Depth != 1 || !n.IsTest || n.Line != 4 {
		t.Fatalf("TestGetUser caller wrong: %+v", n)
	}
	if n, ok := byID[13]; !ok || n.Depth != 2 || n.Path != "chain.go" {
		t.Fatalf("Top transitive caller wrong: %+v", n)
	}
	for _, n := range symImpact {
		if n.Path == "importer_only.go" || n.SymbolID == 10 {
			t.Fatalf("non-caller file or target symbol leaked into symbol blast: %+v", n)
		}
	}

	// File blast still includes importer_only.go (behavior preserved).
	fileImpact := cg.BlastRadius(2, 3)
	sawImporter := false
	for _, n := range fileImpact {
		if n.Path == "importer_only.go" {
			sawImporter = true
		}
	}
	if !sawImporter {
		t.Fatalf("file blast lost importer_only.go: %+v", fileImpact)
	}

	// Cycle safety and multi-source BFS (seeds themselves excluded; 12 and 13 are callers).
	if got := cg.SymbolBlastRadius([]int64{10, 11}, 2); len(got) != 2 {
		t.Fatalf("multi-source SymbolBlastRadius = %+v, want TestGetUser and Top", got)
	}

	// Target resolution.
	if bt := ResolveBlastTarget(cg, "service.go"); bt.FileID != 2 || len(bt.SymbolIDs) != 0 {
		t.Fatalf("file target = %+v", bt)
	}
	if bt := ResolveBlastTarget(cg, "service.go:GetUser"); bt.FileID != 0 || len(bt.SymbolIDs) != 1 || bt.SymbolIDs[0] != 10 {
		t.Fatalf("file:sym target = %+v", bt)
	}
	if bt := ResolveBlastTarget(cg, "GetUser"); bt.FileID != 0 || len(bt.SymbolIDs) != 1 || bt.SymbolIDs[0] != 10 {
		t.Fatalf("short symbol target = %+v", bt)
	}
	if bt := ResolveBlastTarget(cg, "does_not_exist"); bt.FileID != 0 || len(bt.SymbolIDs) != 0 {
		t.Fatalf("missing target = %+v", bt)
	}
}
