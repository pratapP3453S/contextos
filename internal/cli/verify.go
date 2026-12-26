package cli

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/pratapP3453S/contextos/internal/config"
	"github.com/pratapP3453S/contextos/internal/graph"
	"github.com/pratapP3453S/contextos/internal/ui"
	"github.com/pratapP3453S/contextos/internal/verify"
	"github.com/spf13/cobra"
)

func newVerifyCmd() *cobra.Command {
	var patchFile string
	var apply, runTypecheck, jsonOut bool
	cmd := &cobra.Command{
		Use:   "verify",
		Short: "Check an AI patch before applying it",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			repo, err := resolveRepo()
			if err != nil {
				return err
			}
			if patchFile == "" {
				return fmt.Errorf("--patch <file> is required")
			}
			return RunVerify(cmd.Context(), repo, patchFile, apply, runTypecheck, jsonOut, os.Stdin, os.Stdout)
		},
	}
	cmd.Flags().StringVar(&patchFile, "patch", "", "path to a unified diff file")
	cmd.Flags().BoolVar(&apply, "apply", false, "ask to apply the patch when checks pass")
	cmd.Flags().BoolVar(&runTypecheck, "run-typecheck", false, "run configured language type checkers")
	cmd.Flags().BoolVar(&jsonOut, "json", false, "print JSON report")
	return cmd
}

// RunVerify checks a patch file and optionally applies it after confirmation.
func RunVerify(ctx context.Context, repo, patchFile string, apply, runTypecheck, jsonOut bool, in io.Reader, out io.Writer) error {
	if ctx == nil {
		ctx = context.Background()
	}
	if out == nil {
		out = os.Stdout
	}
	if in == nil {
		in = os.Stdin
	}
	raw, err := os.ReadFile(patchFile)
	if err != nil {
		return err
	}
	diffText := verify.ExtractDiffFromResponse(string(raw))
	if diffText == "" {
		diffText = string(raw)
	}
	patches, err := verify.ParseUnifiedDiff(diffText)
	if err != nil {
		if jsonOut {
			b, _ := json.MarshalIndent(verify.Report{Passed: false, Issues: []verify.CheckIssue{{Gate: "parse", Message: err.Error()}}}, "", "  ")
			fmt.Fprintln(out, string(b))
			return fmt.Errorf("verification failed: %v", err)
		}
		fmt.Fprintln(out, ui.RenderBadge("FAIL"))
		fmt.Fprintf(out, "parse | :0 | %s\n", err.Error())
		return fmt.Errorf("verification failed: %v", err)
	}
	files, err := verify.BuildPatchedFiles(repo, patches)
	if err != nil {
		if jsonOut {
			b, _ := json.MarshalIndent(verify.Report{Passed: false, Issues: []verify.CheckIssue{{Gate: "apply", Message: err.Error()}}}, "", "  ")
			fmt.Fprintln(out, string(b))
			return fmt.Errorf("verification failed: %v", err)
		}
		fmt.Fprintln(out, ui.RenderBadge("FAIL"))
		fmt.Fprintf(out, "apply | :0 | %s\n", err.Error())
		return fmt.Errorf("verification failed: %v", err)
	}
	cfg, cerr := config.Load(repo + "/.cos")
	if cerr != nil {
		cfg = config.Default()
	}
	report := verify.CheckPatch(ctx, repo, patches, files, verify.CheckOptions{
		RunTypecheck: runTypecheck,
		TypeChecker:  cfg.TypeChecker,
	})

	if jsonOut {
		b, _ := json.MarshalIndent(report, "", "  ")
		fmt.Fprintln(out, string(b))
	} else if report.Passed {
		fmt.Fprintln(out, ui.RenderBadge("PASS"))
	} else {
		fmt.Fprintln(out, ui.RenderBadge("FAIL"))
		for _, is := range report.Issues {
			fmt.Fprintf(out, "%s | %s:%d | %s\n", is.Gate, is.File, is.Line, is.Message)
		}
	}

	if !apply || !report.Passed {
		if !report.Passed {
			return fmt.Errorf("verification failed: %d issue(s)", len(report.Issues))
		}
		return nil
	}

	useColor := !jsonOut && os.Getenv("NO_COLOR") == ""
	fmt.Fprintln(out, verify.FormatColoredDiff(diffText, useColor))
	// Blast radius summary for touched files.
	if db, err := openDB(repo); err == nil {
		defer db.Close()
		if branch, err := db.GetCurrentBranch(ctx); err == nil {
			if gd, err := db.LoadBranchGraph(ctx, branch.ID); err == nil {
				cg := graph.Build(gd)
				for _, p := range patches {
					t := p.TargetPath()
					fid, _ := resolveTargetFile(cg, t)
					if fid == 0 {
						continue
					}
					deps := cg.BlastRadius(fid, 2)
					if len(deps) > 0 {
						fmt.Fprintf(out, "Blast radius for %s:\n", t)
						for _, d := range deps {
							fmt.Fprintf(out, "  [%d] %s\n", d.Depth, d.Path)
						}
					}
				}
			}
		}
	}
	fmt.Fprint(out, "Apply patch? [y/N] ")
	reader := bufio.NewReader(in)
	line, _ := reader.ReadString('\n')
	ans := strings.ToLower(strings.TrimSpace(line))
	if ans != "y" && ans != "yes" {
		fmt.Fprintln(out, "Cancelled.")
		return nil
	}
	if err := verify.ApplyToDisk(repo, files); err != nil {
		return err
	}
	fmt.Fprintln(out, "Applied.")
	return nil
}
