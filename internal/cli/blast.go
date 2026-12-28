package cli

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"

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
		Long:  "Show files affected by changing a file, or exact calling functions (with path:line) affected by changing a symbol. Accepts a file path, qualified/short symbol name, or file.go:Symbol.",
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

	bt := graph.ResolveBlastTarget(cg, target)
	if bt.FileID == 0 && len(bt.SymbolIDs) == 0 {
		return nil, fmt.Errorf("target %q not found in index (run 'cos sync' first)", target)
	}
	if bt.FileID != 0 {
		impact := cg.BlastRadius(bt.FileID, depth)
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
		fmt.Printf("Blast radius for %s (depth %d)\n", bt.FilePath, depth)
		printImpactSections(impact, printSection)
		return impact, nil
	}

	syms, files, fallback := blastSymbolOrFallback(cg, bt, depth)
	if len(files) == 0 {
		files = []graph.ImpactNode{}
	}
	if len(syms) == 0 {
		syms = []graph.SymbolImpactNode{}
	}
	if jsonOut {
		var payload any = syms
		if fallback {
			payload = files
		}
		b, err := json.MarshalIndent(payload, "", "  ")
		if err != nil {
			return nil, err
		}
		fmt.Println(string(b))
		return files, nil
	}

	fmt.Printf("Blast radius for %s (symbol, depth %d)\n", bt.Label, depth)
	if len(bt.SymbolIDs) == 1 {
		s := cg.SymbolsByID[bt.SymbolIDs[0]]
		fmt.Printf("Defined at %s:%d\n", bt.FilePath, s.StartLine)
	}
	if fallback {
		fmt.Println("(no resolved call-edge callers; showing file-level dependents)")
		printImpactSections(files, printSection)
		return files, nil
	}
	printSymbolSections(syms, printSymbolSection)
	return files, nil
}

// blastSymbolOrFallback computes symbol-level callers, or falls back to file-level
// dependents when no call edges resolve to/from the target symbols (e.g. struct types).
func blastSymbolOrFallback(cg *graph.CodeGraph, bt graph.BlastTarget, depth int) (syms []graph.SymbolImpactNode, files []graph.ImpactNode, fallback bool) {
	syms = cg.SymbolBlastRadius(bt.SymbolIDs, depth)
	if len(syms) == 0 {
		files = cg.FileBlastRadiusMulti(bt.SourceFileIDs(cg), depth)
		fallback = true
		return syms, files, true
	}
	files = graph.RollupSymbolFiles(syms)
	return syms, files, false
}

func printImpactSections(nodes []graph.ImpactNode, printFn func(string, []graph.ImpactNode)) {
	var direct, transitive, tests []graph.ImpactNode
	for _, n := range nodes {
		if n.IsTest {
			tests = append(tests, n)
		}
		if n.Depth == 1 {
			direct = append(direct, n)
		} else {
			transitive = append(transitive, n)
		}
	}
	printFn("Direct callers (depth 1)", direct)
	printFn("Transitive (depth 2+)", transitive)
	printFn("Related tests", tests)
}

func printSymbolSections(nodes []graph.SymbolImpactNode, printFn func(string, []graph.SymbolImpactNode)) {
	var direct, transitive, tests []graph.SymbolImpactNode
	for _, n := range nodes {
		if n.IsTest {
			tests = append(tests, n)
		}
		if n.Depth == 1 {
			direct = append(direct, n)
		} else {
			transitive = append(transitive, n)
		}
	}
	printFn("Direct callers (depth 1)", direct)
	printFn("Transitive (depth 2+)", transitive)
	printFn("Related tests", tests)
}

func printSymbolSection(title string, nodes []graph.SymbolImpactNode) {
	fmt.Printf("\n%s:\n", title)
	if len(nodes) == 0 {
		fmt.Println("  (none)")
		return
	}
	var rows [][]string
	for _, n := range nodes {
		name := n.QualifiedName
		if name == "" {
			name = n.Name
		}
		rows = append(rows, []string{fmt.Sprintf("%d", n.Depth), fmt.Sprintf("%s:%d", n.Path, n.Line), name})
	}
	fmt.Println(ui.RenderTable([]string{"Depth", "Location", "Caller"}, rows, 80))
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

var rebuildDBMu sync.Mutex

func openDB(repo string) (*store.DB, error) {
	cosDir := filepath.Join(repo, ".cos")
	dbPath := filepath.Join(cosDir, "index.db")
	if _, err := os.Stat(dbPath); os.IsNotExist(err) {
		if info, cerr := os.Stat(cosDir); cerr == nil && info.IsDir() {
			rebuildDBMu.Lock()
			if _, stillMissing := os.Stat(dbPath); os.IsNotExist(stillMissing) {
				_ = InitRepoWithOptions(context.Background(), repo, InitOptions{Force: true, NoRules: true, Out: io.Discard})
			}
			rebuildDBMu.Unlock()
		}
	}
	return store.Open(dbPath)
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
