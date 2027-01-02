package cli

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/pratapP3453S/contextos/internal/graph"
	"github.com/pratapP3453S/contextos/internal/store"
	"github.com/spf13/cobra"
)

type reviewFile struct {
	Path      string             `json:"path"`
	Callers   []string           `json:"callers,omitempty"`
	Tests     []string           `json:"tests,omitempty"`
	Notes     []store.MemoryNote `json:"notes,omitempty"`
	Risk      string             `json:"risk"`
	NeedsTest bool               `json:"needs_test,omitempty"`
}

type reviewReport struct {
	Base  string       `json:"base"`
	Risk  string       `json:"risk"`
	Files []reviewFile `json:"files"`
}

func newReviewCmd() *cobra.Command {
	var staged, jsonOut bool
	var base string
	cmd := &cobra.Command{
		Use:   "review",
		Short: "Check git diff against blast radius, tests, and [AVOID] decisions before pushing",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			repo, err := resolveRepo()
			if err != nil {
				return err
			}
			return RunReview(cmd.Context(), repo, base, staged, jsonOut, os.Stdout)
		},
	}
	cmd.Flags().BoolVar(&staged, "staged", false, "review staged changes (git diff --cached)")
	cmd.Flags().StringVar(&base, "base", "", "compare HEAD against base ref (e.g. main)")
	cmd.Flags().BoolVar(&jsonOut, "json", false, "print JSON output")
	return cmd
}

func changedFilesFromGit(ctx context.Context, repo, base string, staged bool) ([]string, error) {
	args := []string{"diff", "--name-only"}
	if staged {
		args = append(args, "--cached")
	} else if strings.TrimSpace(base) != "" {
		args = append(args, base+"...HEAD")
	}
	cmd := exec.CommandContext(ctx, "git", args...)
	cmd.Dir = repo
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("git %s failed: %w", strings.Join(args, " "), err)
	}
	var files []string
	seen := map[string]bool{}
	for _, line := range strings.Split(string(out), "\n") {
		p := filepath.ToSlash(strings.TrimSpace(line))
		if p == "" || seen[p] {
			continue
		}
		seen[p] = true
		files = append(files, p)
	}
	return files, nil
}

// RunReview evaluates changed files against blast radius, related tests, and memory notes.
func RunReview(ctx context.Context, repo, base string, staged, jsonOut bool, out io.Writer) error {
	if ctx == nil {
		ctx = context.Background()
	}
	if out == nil {
		out = os.Stdout
	}
	changed, err := changedFilesFromGit(ctx, repo, base, staged)
	if err != nil {
		return err
	}
	label := "working tree"
	if staged {
		label = "staged"
	} else if strings.TrimSpace(base) != "" {
		label = base + "...HEAD"
	}
	report := reviewReport{Base: label, Risk: "LOW"}
	if len(changed) == 0 {
		if jsonOut {
			b, _ := json.MarshalIndent(report, "", "  ")
			_, err = fmt.Fprintln(out, string(b))
			return err
		}
		fmt.Fprintf(out, "Review (%s): no changed files.\n", label)
		return nil
	}

	changedSet := map[string]bool{}
	for _, p := range changed {
		changedSet[p] = true
	}

	db, err := openDB(repo)
	if err != nil {
		return err
	}
	defer db.Close()
	branch, err := currentBranchOrCreate(ctx, db)
	if err != nil {
		return err
	}
	gd, err := db.LoadBranchGraph(ctx, branch.ID)
	if err != nil {
		return err
	}
	cg := graph.Build(gd)

	maxRisk := 0
	for _, p := range changed {
		rf := reviewFile{Path: p, Risk: "LOW"}
		bt := graph.ResolveBlastTarget(cg, p)
		if bt.FileID != 0 {
			for _, imp := range cg.BlastRadius(bt.FileID, 2) {
				if imp.Path == bt.FilePath {
					continue
				}
				if imp.IsTest {
					rf.Tests = append(rf.Tests, imp.Path)
				} else {
					rf.Callers = append(rf.Callers, imp.Path)
				}
			}
		}
		if notes, err := db.ListMemoryForPath(ctx, p); err == nil {
			rf.Notes = notes
		}

		hasAvoid := false
		for _, n := range rf.Notes {
			if n.NoteKind == "rejected" {
				hasAvoid = true
				break
			}
		}
		if len(rf.Tests) > 0 {
			anyTestChanged := false
			for _, tp := range rf.Tests {
				if changedSet[tp] {
					anyTestChanged = true
					break
				}
			}
			rf.NeedsTest = !anyTestChanged
		}

		switch {
		case hasAvoid || len(rf.Callers) >= 5:
			rf.Risk = "HIGH"
			if maxRisk < 2 {
				maxRisk = 2
			}
		case len(rf.Callers) >= 2 || rf.NeedsTest:
			rf.Risk = "MEDIUM"
			if maxRisk < 1 {
				maxRisk = 1
			}
		}
		report.Files = append(report.Files, rf)
	}
	if maxRisk == 2 {
		report.Risk = "HIGH"
	} else if maxRisk == 1 {
		report.Risk = "MEDIUM"
	}

	if jsonOut {
		b, err := json.MarshalIndent(report, "", "  ")
		if err != nil {
			return err
		}
		_, err = fmt.Fprintln(out, string(b))
		return err
	}

	fmt.Fprintf(out, "Pre-PR Review (%s) — %d file(s) — Overall risk: %s\n", report.Base, len(report.Files), report.Risk)
	for _, f := range report.Files {
		fmt.Fprintf(out, "\n[%s] %s\n", f.Risk, f.Path)
		if len(f.Callers) > 0 {
			limit := len(f.Callers)
			if limit > 6 {
				limit = 6
			}
			fmt.Fprintf(out, "  Callers (%d): %s\n", len(f.Callers), strings.Join(f.Callers[:limit], ", "))
		}
		if f.NeedsTest {
			fmt.Fprintf(out, "  Tests not updated: %s\n", strings.Join(f.Tests, ", "))
		}
		for _, n := range f.Notes {
			tag := strings.ToUpper(n.NoteKind)
			if n.NoteKind == "rejected" {
				tag = "AVOID"
			}
			fmt.Fprintf(out, "  [%s] %s\n", tag, n.Title)
		}
	}
	return nil
}
