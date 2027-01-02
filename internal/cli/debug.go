package cli

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"github.com/pratapP3453S/contextos/internal/graph"
	"github.com/pratapP3453S/contextos/internal/store"
	"github.com/spf13/cobra"
)

type traceFrame struct {
	RawPath string `json:"raw_path"`
	Line    int    `json:"line,omitempty"`
}

type debugMatch struct {
	Path    string             `json:"path"`
	Line    int                `json:"line,omitempty"`
	Callers []string           `json:"callers,omitempty"`
	Commits []string           `json:"commits,omitempty"`
	Notes   []store.MemoryNote `json:"notes,omitempty"`
}

type debugReport struct {
	Query   string                  `json:"query"`
	Matches []debugMatch            `json:"matches,omitempty"`
	Symbols []store.SymbolSearchHit `json:"symbols,omitempty"`
}

var (
	rePyTrace   = regexp.MustCompile(`File "([^"]+\.[A-Za-z0-9]+)",\s*line\s*(\d+)`)
	reColonPath = regexp.MustCompile(`([A-Za-z0-9_./\\-]+\.(?:go|ts|tsx|js|jsx|mjs|cjs|py|rs|java|kt|cs|rb|php|c|cc|cpp|h|hpp)):(\d+)`)
)

func newDebugCmd() *cobra.Command {
	var jsonOut bool
	cmd := &cobra.Command{
		Use:   "debug [error-or-stack-trace]",
		Short: "Map an error or stack trace to files, callers, recent commits, and [AVOID] lessons",
		Long:  "Pass an error message or stack trace as an argument, or '-' to read from stdin. Zero AI tokens.",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			repo, err := resolveRepo()
			if err != nil {
				return err
			}
			input := ""
			if len(args) == 0 || args[0] == "-" {
				b, err := io.ReadAll(io.LimitReader(os.Stdin, 256*1024))
				if err != nil {
					return err
				}
				input = string(b)
			} else {
				input = args[0]
			}
			input = strings.TrimSpace(input)
			if input == "" {
				return fmt.Errorf("provide an error message or stack trace (or pipe via stdin)")
			}
			return RunDebug(cmd.Context(), repo, input, jsonOut, os.Stdout)
		},
	}
	cmd.Flags().BoolVar(&jsonOut, "json", false, "print JSON output")
	return cmd
}

func extractTraceFrames(text string) []traceFrame {
	seen := map[string]bool{}
	var out []traceFrame
	add := func(raw, lineStr string) {
		p := filepath.ToSlash(strings.TrimSpace(raw))
		if p == "" {
			return
		}
		line, _ := strconv.Atoi(lineStr)
		key := fmt.Sprintf("%s:%d", p, line)
		if seen[key] {
			return
		}
		seen[key] = true
		out = append(out, traceFrame{RawPath: p, Line: line})
	}
	for _, m := range rePyTrace.FindAllStringSubmatch(text, -1) {
		add(m[1], m[2])
	}
	for _, m := range reColonPath.FindAllStringSubmatch(text, -1) {
		add(m[1], m[2])
	}
	return out
}

// RunDebug maps an error/stack trace to indexed files, callers, commits, and memory notes.
func RunDebug(ctx context.Context, repo, input string, jsonOut bool, out io.Writer) error {
	if ctx == nil {
		ctx = context.Background()
	}
	if out == nil {
		out = os.Stdout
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

	frames := extractTraceFrames(input)
	report := debugReport{Query: input}
	matched := map[string]bool{}
	for _, fr := range frames {
		bt := graph.ResolveBlastTarget(cg, fr.RawPath)
		if bt.FileID == 0 || matched[bt.FilePath] {
			continue
		}
		matched[bt.FilePath] = true
		dm := debugMatch{Path: bt.FilePath, Line: fr.Line}
		for _, imp := range cg.BlastRadius(bt.FileID, 1) {
			if imp.Path != bt.FilePath && len(dm.Callers) < 6 {
				dm.Callers = append(dm.Callers, imp.Path)
			}
		}
		if commits, err := db.ListCommitsForFile(ctx, bt.FilePath, 3); err == nil {
			for _, c := range commits {
				sha := c.SHA
				if len(sha) > 7 {
					sha = sha[:7]
				}
				msg := strings.SplitN(c.Message, "\n", 2)[0]
				dm.Commits = append(dm.Commits, fmt.Sprintf("%s %s", sha, msg))
			}
		}
		if notes, err := db.ListMemoryForPath(ctx, bt.FilePath); err == nil {
			dm.Notes = notes
		}
		report.Matches = append(report.Matches, dm)
		if len(report.Matches) >= 5 {
			break
		}
	}

	if len(report.Matches) == 0 {
		if hits, err := db.SearchSymbolsFTSOnBranch(ctx, branch.ID, input, 8); err == nil {
			report.Symbols = hits
		}
	}

	if jsonOut {
		b, err := json.MarshalIndent(report, "", "  ")
		if err != nil {
			return err
		}
		_, err = fmt.Fprintln(out, string(b))
		return err
	}

	if len(report.Matches) > 0 {
		fmt.Fprintf(out, "Debug context (%d matched file(s)):\n", len(report.Matches))
		for _, m := range report.Matches {
			if m.Line > 0 {
				fmt.Fprintf(out, "\n%s:%d\n", m.Path, m.Line)
			} else {
				fmt.Fprintf(out, "\n%s\n", m.Path)
			}
			if len(m.Callers) > 0 {
				fmt.Fprintf(out, "  Callers: %s\n", strings.Join(m.Callers, ", "))
			}
			if len(m.Commits) > 0 {
				fmt.Fprintf(out, "  Recent:  %s\n", strings.Join(m.Commits, " | "))
			}
			for _, n := range m.Notes {
				tag := strings.ToUpper(n.NoteKind)
				if n.NoteKind == "rejected" {
					tag = "AVOID"
				}
				fmt.Fprintf(out, "  [%s] %s\n", tag, n.Title)
			}
		}
		return nil
	}
	if len(report.Symbols) > 0 {
		fmt.Fprintf(out, "No stack-trace file matched; closest symbols:\n")
		for _, s := range report.Symbols {
			fmt.Fprintf(out, "  %s:%d (%s)\n", s.FilePath, s.StartLine, s.Name)
		}
		return nil
	}
	fmt.Fprintln(out, "No matching files or symbols found in index (try passing a file:line trace or run 'cos sync').")
	return nil
}
