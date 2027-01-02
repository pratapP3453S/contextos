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
	"github.com/spf13/cobra"
)

// PrSummaryReport is the structured data backing `cos pr-summary`.
type PrSummaryReport struct {
	Base        string       `json:"base"`
	Risk        string       `json:"risk"`
	Commits     []string     `json:"commits,omitempty"`
	Files       []reviewFile `json:"files"`
	TotalCallers int         `json:"total_callers"`
	AvoidItems  []string     `json:"avoid_items,omitempty"`
	ADRItems    []string     `json:"adr_items,omitempty"`
	Markdown    string       `json:"markdown"`
}

func newPrSummaryCmd() *cobra.Command {
	var staged, jsonOut bool
	var base, outPath string
	cmd := &cobra.Command{
		Use:     "pr-summary",
		Aliases: []string{"pr"},
		Short:   "Generate a ready-to-paste PR description from git diff, blast radius, and [AVOID] lessons (0 AI tokens)",
		Args:    cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			repo, err := resolveRepo()
			if err != nil {
				return err
			}
			var out io.Writer = os.Stdout
			if outPath != "" {
				var sb strings.Builder
				if _, err := RunPrSummary(cmd.Context(), repo, base, staged, jsonOut, &sb); err != nil {
					return err
				}
				if err := os.MkdirAll(filepath.Dir(outPath), 0o755); err != nil {
					return err
				}
				if err := os.WriteFile(outPath, []byte(sb.String()), 0o644); err != nil {
					return err
				}
				fmt.Printf("Saved PR summary to %s\n", outPath)
				return nil
			}
			_, err = RunPrSummary(cmd.Context(), repo, base, staged, jsonOut, out)
			return err
		},
	}
	cmd.Flags().BoolVar(&staged, "staged", false, "summarize staged changes (git diff --cached)")
	cmd.Flags().StringVar(&base, "base", "", "compare HEAD against base ref (e.g. main)")
	cmd.Flags().StringVar(&outPath, "out", "", "write output to a Markdown or JSON file")
	cmd.Flags().BoolVar(&jsonOut, "json", false, "print JSON output")
	return cmd
}

func commitSubjectsBetween(ctx context.Context, repo, base string) []string {
	if strings.TrimSpace(base) == "" {
		return nil
	}
	cmd := exec.CommandContext(ctx, "git", "log", "--no-merges", "--format=%s", base+"..HEAD")
	cmd.Dir = repo
	out, err := cmd.Output()
	if err != nil {
		return nil
	}
	var subs []string
	for _, ln := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		if t := strings.TrimSpace(ln); t != "" {
			subs = append(subs, t)
		}
	}
	return subs
}

// RunPrSummary builds and writes a structured, zero-token PR description.
func RunPrSummary(ctx context.Context, repo, base string, staged, jsonOut bool, out io.Writer) (PrSummaryReport, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if out == nil {
		out = os.Stdout
	}
	label := "working tree"
	if staged {
		label = "staged"
	} else if strings.TrimSpace(base) != "" {
		label = base + "...HEAD"
	}

	report := PrSummaryReport{Base: label, Risk: "LOW"}
	changed, err := changedFilesFromGit(ctx, repo, base, staged)
	if err != nil {
		return report, err
	}
	if len(changed) == 0 {
		report.Markdown = fmt.Sprintf("## Summary\nNo changed files (%s).\n", label)
		if jsonOut {
			b, _ := json.MarshalIndent(report, "", "  ")
			_, err = fmt.Fprintln(out, string(b))
			return report, err
		}
		_, err = fmt.Fprint(out, report.Markdown)
		return report, err
	}

	report.Commits = commitSubjectsBetween(ctx, repo, base)
	changedSet := map[string]bool{}
	for _, p := range changed {
		changedSet[p] = true
	}

	db, err := openDB(repo)
	if err != nil {
		return report, err
	}
	defer db.Close()
	branch, err := currentBranchOrCreate(ctx, db)
	if err != nil {
		return report, err
	}
	gd, err := db.LoadBranchGraph(ctx, branch.ID)
	if err != nil {
		return report, err
	}
	cg := graph.Build(gd)

	callerSeen := map[string]bool{}
	avoidSeen := map[string]bool{}
	adrSeen := map[string]bool{}
	testPlan := map[string]bool{} // path -> updated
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
					testPlan[imp.Path] = testPlan[imp.Path] || changedSet[imp.Path]
				} else {
					rf.Callers = append(rf.Callers, imp.Path)
					if !callerSeen[imp.Path] {
						callerSeen[imp.Path] = true
						report.TotalCallers++
					}
				}
			}
		}
		if notes, err := db.ListMemoryForPath(ctx, p); err == nil {
			rf.Notes = notes
		}

		hasAvoid := false
		for _, n := range rf.Notes {
			switch n.NoteKind {
			case "rejected":
				hasAvoid = true
				item := fmt.Sprintf("**%s** (`%s`)", n.Title, p)
				if !avoidSeen[item] {
					avoidSeen[item] = true
					report.AvoidItems = append(report.AvoidItems, item)
				}
			case "adr":
				item := fmt.Sprintf("**%s** (`%s`)", n.Title, p)
				if !adrSeen[item] {
					adrSeen[item] = true
					report.ADRItems = append(report.ADRItems, item)
				}
			}
		}
		if len(rf.Tests) > 0 {
			anyUpdated := false
			for _, tp := range rf.Tests {
				if changedSet[tp] {
					anyUpdated = true
					break
				}
			}
			rf.NeedsTest = !anyUpdated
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

	var md strings.Builder
	md.WriteString("## Summary\n")
	if len(report.Commits) > 0 {
		for _, c := range report.Commits {
			fmt.Fprintf(&md, "- %s\n", c)
		}
	} else {
		fmt.Fprintf(&md, "- Updates %d file(s) (`%s`).\n", len(report.Files), report.Base)
	}

	fmt.Fprintf(&md, "\n## Risk & Impact\n- **Overall risk:** `%s`\n- **Files changed:** %d\n- **Downstream callers affected:** %d\n", report.Risk, len(report.Files), report.TotalCallers)

	md.WriteString("\n## Changed Files\n")
	for _, f := range report.Files {
		fmt.Fprintf(&md, "- `[%s]` `%s`\n", f.Risk, f.Path)
	}

	if len(report.AvoidItems) > 0 || len(report.ADRItems) > 0 {
		md.WriteString("\n## Decisions & [AVOID] Checks\n")
		for _, a := range report.AvoidItems {
			fmt.Fprintf(&md, "- [ ] Verify [AVOID]: %s\n", a)
		}
		for _, d := range report.ADRItems {
			fmt.Fprintf(&md, "- ADR: %s\n", d)
		}
	}

	md.WriteString("\n## Test Plan\n")
	if len(testPlan) == 0 {
		md.WriteString("- [ ] Run relevant unit/integration tests and verify changed behavior.\n")
	} else {
		for tp, updated := range testPlan {
			box := " "
			note := "(not updated in this diff)"
			if updated {
				box = "x"
				note = "(updated)"
			}
			fmt.Fprintf(&md, "- [%s] `%s` %s\n", box, tp, note)
		}
	}
	report.Markdown = md.String()

	if jsonOut {
		b, err := json.MarshalIndent(report, "", "  ")
		if err != nil {
			return report, err
		}
		_, err = fmt.Fprintln(out, string(b))
		return report, err
	}
	_, err = fmt.Fprint(out, report.Markdown)
	return report, err
}
