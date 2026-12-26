package graph

import (
	"testing"

	"github.com/pratapP3453S/contextos/internal/store"
)

func makeChainGraph() *CodeGraph {
	gd := store.GraphData{
		Files: []store.GraphFile{
			{ID: 1, Path: "routes.go", Language: "go"},
			{ID: 2, Path: "service.go", Language: "go"},
			{ID: 3, Path: "types.go", Language: "go"},
		},
		// routes -> service -> types
		Edges: []store.GraphEdge{
			{ID: 1, SrcFileID: 1, DstFileID: 2, Kind: "imports"},
			{ID: 2, SrcFileID: 2, DstFileID: 3, Kind: "imports"},
		},
	}
	return Build(gd)
}

func TestBlastRadiusChain(t *testing.T) {
	cg := makeChainGraph()
	impact := cg.BlastRadius(3, 3)
	if len(impact) != 2 {
		t.Fatalf("expected 2 nodes, got %+v", impact)
	}
	if impact[0].Path != "service.go" || impact[0].Depth != 1 {
		t.Fatalf("first = %+v", impact[0])
	}
	if impact[1].Path != "routes.go" || impact[1].Depth != 2 {
		t.Fatalf("second = %+v", impact[1])
	}
	deps := cg.Dependencies(1, 3)
	if len(deps) != 2 || deps[0].Path != "service.go" || deps[1].Path != "types.go" {
		t.Fatalf("deps = %+v", deps)
	}
}

func TestBlastRadiusCycle(t *testing.T) {
	gd := store.GraphData{
		Files: []store.GraphFile{
			{ID: 1, Path: "a.go"},
			{ID: 2, Path: "b.go"},
		},
		Edges: []store.GraphEdge{
			{ID: 1, SrcFileID: 1, DstFileID: 2, Kind: "imports"},
			{ID: 2, SrcFileID: 2, DstFileID: 1, Kind: "imports"},
		},
	}
	cg := Build(gd)
	impact := cg.BlastRadius(1, 5)
	if len(impact) != 1 || impact[0].Path != "b.go" || impact[0].Depth != 1 {
		t.Fatalf("cycle blast radius = %+v", impact)
	}
	order := cg.TopoOrder([]int64{1, 2})
	if len(order) != 2 {
		t.Fatalf("topo order cycle = %v", order)
	}
}

func TestTopoOrderOrientation(t *testing.T) {
	cg := makeChainGraph()
	order := cg.TopoOrder([]int64{1, 2, 3})
	// types(3) before service(2) before routes(1)
	pos := map[int64]int{}
	for i, id := range order {
		pos[id] = i
	}
	if !(pos[3] < pos[2] && pos[2] < pos[1]) {
		t.Fatalf("wrong topo order: %v", order)
	}
}

func TestIsTestFile(t *testing.T) {
	yes := []string{"pkg/x_test.go", "src/app.test.ts", "src/app.spec.tsx", "test_auth.py", "auth_test.py", "AppTest.java", "AppTests.cs"}
	no := []string{"pkg/x.go", "src/app.ts", "auth.py", "App.java", "App.cs", "testdata/main.go"}
	for _, p := range yes {
		if !IsTestFile(p) {
			t.Errorf("expected test file: %s", p)
		}
	}
	for _, p := range no {
		if IsTestFile(p) {
			t.Errorf("expected non-test file: %s", p)
		}
	}
}
