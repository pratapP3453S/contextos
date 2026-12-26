package cli

import (
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/pratapP3453S/contextos/internal/graph"
	"github.com/pratapP3453S/contextos/internal/store"
	"github.com/pratapP3453S/contextos/internal/ui"
	"github.com/spf13/cobra"
)

func newBlastCmd() *cobra.Command {
	var depth int
	var jsonOut bool
	cmd := &cobra.Command{
		Use:   "blast-radius <file|symbol>",
		Short: "Show files affected by changing a file or symbol",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			repo, err := resolveRepo()
			if err != nil {
				return err
			}
			_, err = RunBlastRadius(cmd.Context(), repo, args[0], depth, jsonOut)
			return err
		},
	}
	cmd.Flags().IntVar(&depth, "depth", 3, "maximum BFS depth")
	cmd.Flags().BoolVar(&jsonOut, "json", false, "print JSON output")
	return cmd
}

// RunBlastRadius computes and prints the blast radius of target.
// Exported so the chat shell (Phase 7) can call it directly.
func RunBlastRadius(ctx context.Context, repo, target string, depth int, jsonOut bool) ([]graph.ImpactNode, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	db, err := openDB(repo)
	if err != nil {
		return nil, err
	}
	defer db.Close()
	branch, err := currentBranchOrCreate(ctx, db)
	if err != nil {
		return nil, err
	}
	gd, err := db.LoadBranchGraph(ctx, branch.ID)
	if err != nil {
		return nil, err
	}
	cg := graph.Build(gd)

	fileID, resolvedPath := resolveTargetFile(cg, target)
	if fileID == 0 {
		return nil, fmt.Errorf("target %q not found in index (run 'cos sync' first)", target)
	}
	impact := cg.BlastRadius(fileID, depth)
	if impact == nil {
		impact = []graph.ImpactNode{}
	}

	if jsonOut {
		b, err := json.MarshalIndent(impact, "", "  ")
		if err != nil {
			return nil, err
		}
		fmt.Println(string(b))
		return impact, nil
	}

	fmt.Printf("Blast radius for %s (depth %d)\n", resolvedPath, depth)
	var direct, transitive, tests []graph.ImpactNode
	for _, n := range impact {
		if n.IsTest {
			tests = append(tests, n)
		}
		if n.Depth == 1 {
			direct = append(direct, n)
		} else {
			transitive = append(transitive, n)
		}
	}
	printSection("Direct callers (depth 1)", direct)
	printSection("Transitive (depth 2+)", transitive)
	printSection("Related tests", tests)
	return impact, nil
}

func printSection(title string, nodes []graph.ImpactNode) {
	fmt.Printf("\n%s:\n", title)
	if len(nodes) == 0 {
		fmt.Println("  (none)")
		return
	}
	var rows [][]string
	for _, n := range nodes {
		rows = append(rows, []string{fmt.Sprintf("%d", n.Depth), n.Path})
	}
	fmt.Println(ui.RenderTable([]string{"Depth", "Path"}, rows, 80))
}

func resolveTargetFile(cg *graph.CodeGraph, target string) (int64, string) {
	target = filepath.ToSlash(target)
	if id, ok := cg.FileIDByPath[target]; ok {
		return id, target
	}
	// Suffix match on path.
	for p, id := range cg.FileIDByPath {
		if strings.HasSuffix(p, "/"+target) || filepath.Base(p) == filepath.Base(target) && !strings.Contains(target, "/") {
			return id, p
		}
	}
	// Qualified symbol name.
	if sid, ok := cg.SymbolsByQName[target]; ok {
		s := cg.SymbolsByID[sid]
		if f, ok := cg.FilesByID[s.FileID]; ok {
			return s.FileID, f.Path
		}
	}
	// Exact short symbol name.
	if ids, ok := cg.SymbolsByName[target]; ok && len(ids) > 0 {
		s := cg.SymbolsByID[ids[0]]
		if f, ok := cg.FilesByID[s.FileID]; ok {
			return s.FileID, f.Path
		}
	}
	return 0, ""
}

func openDB(repo string) (*store.DB, error) {
	return store.Open(filepath.Join(repo, ".cos", "index.db"))
}

func currentBranchOrCreate(ctx context.Context, db *store.DB) (store.Branch, error) {
	b, err := db.GetCurrentBranch(ctx)
	if err == nil {
		return b, nil
	}
	id, uerr := db.UpsertBranch(ctx, "main", "UNBORN", true)
	if uerr != nil {
		return store.Branch{}, uerr
	}
	return store.Branch{ID: id, Name: "main", HeadSHA: "UNBORN", IsCurrent: true}, nil
}
