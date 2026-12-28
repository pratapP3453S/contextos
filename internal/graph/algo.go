package graph

import (
	"sort"
	"strings"

	"gonum.org/v1/gonum/graph"
	"gonum.org/v1/gonum/graph/simple"
	"gonum.org/v1/gonum/graph/topo"
)

// ImpactNode is a file reached during BFS.
type ImpactNode struct {
	FileID int64  `json:"file_id"`
	Path   string `json:"path"`
	Depth  int    `json:"depth"`
	IsTest bool   `json:"is_test"`
}

// BlastRadius returns upstream files (callers/importers) that would be affected
// by changing startFileID, walking reverse edges via BFS.
func (cg *CodeGraph) BlastRadius(startFileID int64, maxDepth int) []ImpactNode {
	return cg.bfs(startFileID, maxDepth, true)
}

// Dependencies returns downstream files that startFileID imports or calls.
func (cg *CodeGraph) Dependencies(startFileID int64, maxDepth int) []ImpactNode {
	return cg.bfs(startFileID, maxDepth, false)
}

// SymbolImpactNode is a caller symbol reached during symbol-level reverse BFS.
type SymbolImpactNode struct {
	SymbolID      int64  `json:"symbol_id"`
	Name          string `json:"name"`
	QualifiedName string `json:"qualified_name"`
	Kind          string `json:"kind"`
	FileID        int64  `json:"file_id"`
	Path          string `json:"path"`
	Line          int    `json:"line"`
	Depth         int    `json:"depth"`
	IsTest        bool   `json:"is_test"`
}

// SymbolBlastRadius returns upstream caller symbols that call any of startSymbolIDs,
// walking reverse edges on SymbolGraph. Importers that never call the symbol are excluded.
func (cg *CodeGraph) SymbolBlastRadius(startSymbolIDs []int64, maxDepth int) []SymbolImpactNode {
	if len(startSymbolIDs) == 0 || maxDepth <= 0 {
		return nil
	}
	type item struct {
		id    int64
		depth int
	}
	visited := map[int64]bool{}
	var queue []item
	for _, id := range startSymbolIDs {
		if visited[id] || cg.SymbolGraph.Node(id) == nil {
			continue
		}
		visited[id] = true
		queue = append(queue, item{id: id, depth: 0})
	}
	var out []SymbolImpactNode
	for len(queue) > 0 {
		cur := queue[0]
		queue = queue[1:]
		if cur.depth >= maxDepth {
			continue
		}
		for it := cg.SymbolGraph.To(cur.id); it.Next(); {
			nid := it.Node().ID()
			if visited[nid] {
				continue
			}
			visited[nid] = true
			s, ok := cg.SymbolsByID[nid]
			if !ok {
				continue
			}
			f := cg.FilesByID[s.FileID]
			out = append(out, SymbolImpactNode{
				SymbolID:      nid,
				Name:          s.Name,
				QualifiedName: s.QualifiedName,
				Kind:          s.Kind,
				FileID:        s.FileID,
				Path:          f.Path,
				Line:          s.StartLine,
				Depth:         cur.depth + 1,
				IsTest:        IsTestFile(f.Path),
			})
			queue = append(queue, item{id: nid, depth: cur.depth + 1})
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Depth != out[j].Depth {
			return out[i].Depth < out[j].Depth
		}
		if out[i].Path != out[j].Path {
			return out[i].Path < out[j].Path
		}
		if out[i].Line != out[j].Line {
			return out[i].Line < out[j].Line
		}
		return out[i].SymbolID < out[j].SymbolID
	})
	return out
}

// FileBlastRadiusMulti merges file blast radii from multiple start files at minimum depth,
// excluding the start files themselves from the result.
func (cg *CodeGraph) FileBlastRadiusMulti(startFileIDs []int64, maxDepth int) []ImpactNode {
	best := map[int64]ImpactNode{}
	for _, fid := range startFileIDs {
		for _, n := range cg.BlastRadius(fid, maxDepth) {
			if prev, ok := best[n.FileID]; !ok || n.Depth < prev.Depth {
				best[n.FileID] = n
			}
		}
	}
	out := make([]ImpactNode, 0, len(best))
	for _, n := range best {
		out = append(out, n)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Depth != out[j].Depth {
			return out[i].Depth < out[j].Depth
		}
		return out[i].Path < out[j].Path
	})
	return out
}

// RollupSymbolFiles converts symbol impact nodes to affected files at minimum depth.
func RollupSymbolFiles(nodes []SymbolImpactNode) []ImpactNode {
	best := map[int64]ImpactNode{}
	for _, n := range nodes {
		if prev, ok := best[n.FileID]; !ok || n.Depth < prev.Depth {
			best[n.FileID] = ImpactNode{FileID: n.FileID, Path: n.Path, Depth: n.Depth, IsTest: n.IsTest}
		}
	}
	out := make([]ImpactNode, 0, len(best))
	for _, n := range best {
		out = append(out, n)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Depth != out[j].Depth {
			return out[i].Depth < out[j].Depth
		}
		return out[i].Path < out[j].Path
	})
	return out
}

func (cg *CodeGraph) bfs(startID int64, maxDepth int, reverse bool) []ImpactNode {
	if cg.FileGraph.Node(startID) == nil || maxDepth <= 0 {
		return nil
	}
	type item struct {
		id    int64
		depth int
	}
	visited := map[int64]bool{startID: true}
	queue := []item{{id: startID, depth: 0}}
	var out []ImpactNode
	for len(queue) > 0 {
		cur := queue[0]
		queue = queue[1:]
		if cur.depth >= maxDepth {
			continue
		}
		var iter graph.Nodes
		if reverse {
			iter = cg.FileGraph.To(cur.id)
		} else {
			iter = cg.FileGraph.From(cur.id)
		}
		for iter.Next() {
			nid := iter.Node().ID()
			if visited[nid] {
				continue
			}
			visited[nid] = true
			d := cur.depth + 1
			f := cg.FilesByID[nid]
			out = append(out, ImpactNode{
				FileID: nid,
				Path:   f.Path,
				Depth:  d,
				IsTest: IsTestFile(f.Path),
			})
			queue = append(queue, item{id: nid, depth: d})
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Depth != out[j].Depth {
			return out[i].Depth < out[j].Depth
		}
		return out[i].Path < out[j].Path
	})
	return out
}

// TopoOrder orders the given files so dependencies come before their callers
// (B before A when A -> B). Cycles are handled via Tarjan SCC; nodes inside a
// cycle are sorted by file ID.
func (cg *CodeGraph) TopoOrder(fileIDs []int64) []int64 {
	if len(fileIDs) == 0 {
		return nil
	}
	include := map[int64]bool{}
	for _, id := range fileIDs {
		include[id] = true
	}
	sub := simple.NewDirectedGraph()
	for id := range include {
		if cg.FileGraph.Node(id) != nil && sub.Node(id) == nil {
			sub.AddNode(simple.Node(id))
		}
	}
	// Add edges A -> B present in the original graph.
	nodes := sub.Nodes()
	var present []int64
	for nodes.Next() {
		present = append(present, nodes.Node().ID())
	}
	for _, a := range present {
		it := cg.FileGraph.From(a)
		for it.Next() {
			b := it.Node().ID()
			if include[b] && a != b && sub.Edge(a, b) == nil {
				sub.SetEdge(simple.Edge{F: simple.Node(a), T: simple.Node(b)})
			}
		}
	}
	sccs := topo.TarjanSCC(sub)
	// TarjanSCC returns sink SCCs first: dependencies before callers.
	var out []int64
	for _, scc := range sccs {
		ids := make([]int64, 0, len(scc))
		for _, n := range scc {
			ids = append(ids, n.ID())
		}
		sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
		out = append(out, ids...)
	}
	// Any requested IDs that were not in the graph (no node) go last.
	seen := map[int64]bool{}
	for _, id := range out {
		seen[id] = true
	}
	var missing []int64
	for _, id := range fileIDs {
		if !seen[id] && !includeMarked(seen, id) {
			if cg.FileGraph.Node(id) == nil {
				missing = append(missing, id)
				seen[id] = true
			}
		}
	}
	sort.Slice(missing, func(i, j int) bool { return missing[i] < missing[j] })
	return append(out, missing...)
}

func includeMarked(seen map[int64]bool, id int64) bool {
	return seen[id]
}

// IsTestFile reports whether path follows common test naming conventions.
func IsTestFile(path string) bool {
	base := path
	if i := strings.LastIndex(base, "/"); i >= 0 {
		base = base[i+1:]
	}
	lower := strings.ToLower(base)
	if strings.HasSuffix(lower, "_test.go") {
		return true
	}
	if strings.Contains(lower, ".test.") || strings.Contains(lower, ".spec.") {
		return true
	}
	if strings.HasPrefix(lower, "test_") && strings.HasSuffix(lower, ".py") {
		return true
	}
	if strings.HasSuffix(lower, "_test.py") {
		return true
	}
	if strings.HasSuffix(base, "Test.java") || strings.HasSuffix(base, "Tests.cs") {
		return true
	}
	return false
}
