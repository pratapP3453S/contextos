package graph

import (
	"gonum.org/v1/gonum/graph/simple"
	"github.com/pratapP3453S/contextos/internal/store"
)

// CodeGraph is the in-memory dependency graph for one branch.
// Edge orientation: A -> B means "A imports or calls B".
type CodeGraph struct {
	FileGraph      *simple.DirectedGraph
	SymbolGraph    *simple.DirectedGraph
	FilesByID      map[int64]store.GraphFile
	FileIDByPath   map[string]int64
	SymbolsByID    map[int64]store.GraphSymbol
	SymbolsByQName map[string]int64
	SymbolsByName  map[string][]int64
}

// Build constructs a CodeGraph from loaded GraphData.
func Build(gd store.GraphData) *CodeGraph {
	cg := &CodeGraph{
		FileGraph:      simple.NewDirectedGraph(),
		SymbolGraph:    simple.NewDirectedGraph(),
		FilesByID:      map[int64]store.GraphFile{},
		FileIDByPath:   map[string]int64{},
		SymbolsByID:    map[int64]store.GraphSymbol{},
		SymbolsByQName: map[string]int64{},
		SymbolsByName:  map[string][]int64{},
	}
	for _, f := range gd.Files {
		cg.FilesByID[f.ID] = f
		cg.FileIDByPath[f.Path] = f.ID
		if cg.FileGraph.Node(f.ID) == nil {
			cg.FileGraph.AddNode(simple.Node(f.ID))
		}
	}
	for _, s := range gd.Symbols {
		cg.SymbolsByID[s.ID] = s
		cg.SymbolsByQName[s.QualifiedName] = s.ID
		cg.SymbolsByName[s.Name] = append(cg.SymbolsByName[s.Name], s.ID)
		if cg.SymbolGraph.Node(s.ID) == nil {
			cg.SymbolGraph.AddNode(simple.Node(s.ID))
		}
	}
	for _, e := range gd.Edges {
		if e.SrcFileID != 0 && e.DstFileID != 0 && e.SrcFileID != e.DstFileID {
			if cg.FileGraph.Node(e.SrcFileID) != nil && cg.FileGraph.Node(e.DstFileID) != nil &&
				cg.FileGraph.Edge(e.SrcFileID, e.DstFileID) == nil {
				cg.FileGraph.SetEdge(simple.Edge{F: simple.Node(e.SrcFileID), T: simple.Node(e.DstFileID)})
			}
		}
		if e.SrcSymbolID != 0 && e.DstSymbolID != 0 && e.SrcSymbolID != e.DstSymbolID {
			if cg.SymbolGraph.Node(e.SrcSymbolID) != nil && cg.SymbolGraph.Node(e.DstSymbolID) != nil &&
				cg.SymbolGraph.Edge(e.SrcSymbolID, e.DstSymbolID) == nil {
				cg.SymbolGraph.SetEdge(simple.Edge{F: simple.Node(e.SrcSymbolID), T: simple.Node(e.DstSymbolID)})
			}
		}
	}
	return cg
}
