package cli

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/pratapP3453S/contextos/internal/config"
	"github.com/pratapP3453S/contextos/internal/graph"
	"github.com/pratapP3453S/contextos/internal/llm"
	"github.com/pratapP3453S/contextos/internal/store"
	"github.com/pratapP3453S/contextos/internal/ui"
	"github.com/spf13/cobra"
)

type whyEntry struct {
	SHA     string `json:"sha"`
	Date    int64  `json:"date"`
	Author  string `json:"author"`
	Message string `json:"message"`
	Intent  string `json:"intent"`
}

type whyResult struct {
	Target  string             `json:"target"`
	Path    string             `json:"path"`
	Commits []whyEntry         `json:"commits"`
	Notes   []store.MemoryNote `json:"notes"`
	Summary string             `json:"summary,omitempty"`
}

func newWhyCmd() *cobra.Command {
	var limit int
	var summarize, jsonOut bool
	cmd := &cobra.Command{
		Use:   "why <file|symbol>",
		Short: "Show why a file or symbol changed (commits, intents, decisions)",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			repo, err := resolveRepo()
			if err != nil {
				return err
			}
			return RunWhy(cmd.Context(), repo, args[0], limit, summarize, jsonOut, os.Stdout)
		},
	}
	cmd.Flags().IntVar(&limit, "limit", 10, "maximum commits to show")
	cmd.Flags().BoolVar(&summarize, "summarize", false, "summarize history with the AI provider")
	cmd.Flags().BoolVar(&jsonOut, "json", false, "print JSON output")
	return cmd
}

// RunWhy prints the commit/decision timeline for a file or symbol.
func RunWhy(ctx context.Context, repo, target string, limit int, summarize, jsonOut bool, out io.Writer) error {
	if ctx == nil {
		ctx = context.Background()
	}
	if out == nil {
		out = os.Stdout
	}
	if limit <= 0 {
		limit = 10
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
	_, relPath := resolveTargetFile(cg, target)
	if relPath == "" {
		relPath = filepath.ToSlash(target)
	}

	res := whyResult{Target: target, Path: relPath}
	commits, err := db.ListCommitsForFile(ctx, relPath, limit)
	if err != nil {
		return err
	}
	for _, c := range commits {
		intent := "(no intent recorded yet)"
		if note, err := db.GetMemoryByCommit(ctx, c.SHA); err == nil {
			intent = note.Title
			if strings.TrimSpace(note.Body) != "" {
				intent = note.Title + " — " + oneLineText(note.Body)
			}
		}
		res.Commits = append(res.Commits, whyEntry{
			SHA:     c.SHA,
			Date:    c.CommittedAt,
			Author:  c.AuthorName,
			Message: c.Message,
			Intent:  intent,
		})
	}
	if res.Commits == nil {
		res.Commits = []whyEntry{}
	}
	notes, err := db.ListMemoryForPath(ctx, relPath)
	if err != nil {
		return err
	}
	if notes == nil {
		notes = []store.MemoryNote{}
	}
	res.Notes = notes
	// Also include project-wide ADR notes (no target_path or matching basename).
	allNotes, _ := db.ListMemoryNotes(ctx, 200)
	for _, n := range allNotes {
		if n.NoteKind != "adr" {
			continue
		}
		projectWide := n.TargetPath == ""
		mentions := strings.Contains(strings.ToLower(n.Body), strings.ToLower(filepath.Base(relPath))) ||
			strings.Contains(strings.ToLower(n.Title), strings.ToLower(filepath.Base(relPath)))
		if !projectWide && !mentions {
			continue
		}
		dup := false
		for _, existing := range res.Notes {
			if existing.ID == n.ID {
				dup = true
				break
			}
		}
		if !dup && len(res.Notes) < 10 {
			res.Notes = append(res.Notes, n)
		}
	}

	if summarize {
		cfg, err := config.Load(filepath.Join(repo, ".cos"))
		if err != nil {
			return err
		}
		provider, _, err := resolveLLMProvider(cfg, "", "why "+relPath, "quick")
		if err != nil {
			return err
		}
		var sb strings.Builder
		sb.WriteString("Summarize the history of " + relPath + " in 3 sentences:\n")
		for _, c := range res.Commits {
			sb.WriteString(fmt.Sprintf("- %s: %s (why: %s)\n", shortSHA(c.SHA), c.Message, c.Intent))
		}
		resp, err := provider.Generate(ctx, llm.Request{
			System:   "You summarize repository history briefly.",
			Messages: []llm.ChatMessage{{Role: "user", Content: sb.String()}},
		})
		if err != nil {
			return err
		}
		res.Summary = strings.TrimSpace(resp.Content)
	}

	if jsonOut {
		b, err := json.MarshalIndent(res, "", "  ")
		if err != nil {
			return err
		}
		fmt.Fprintln(out, string(b))
		return nil
	}

	fmt.Fprintf(out, "%s %s\n", ui.RenderBadge("WHY"), relPath)
	fmt.Fprintln(out, "Commit history:")
	if len(res.Commits) == 0 {
		fmt.Fprintln(out, "  (no commits recorded for this path)")
	} else {
		var rows [][]string
		for _, c := range res.Commits {
			rows = append(rows, []string{shortSHA(c.SHA), time.UnixMilli(c.Date).Format("2006-01-02"), c.Author, firstLine(c.Message), c.Intent})
		}
		fmt.Fprintln(out, ui.RenderTable([]string{"SHA", "Date", "Author", "Message", "Why"}, rows, 110))
	}
	fmt.Fprintln(out, "Related decisions:")
	if len(res.Notes) == 0 {
		fmt.Fprintln(out, "  (none)")
	}
	for _, n := range res.Notes {
		fmt.Fprintf(out, "  %s  %s\n", n.FilePath, n.Title)
		if strings.TrimSpace(n.Body) != "" {
			fmt.Fprintf(out, "    %s\n", oneLineText(n.Body))
		}
	}
	if res.Summary != "" {
		fmt.Fprintln(out, "Summary:")
		fmt.Fprintln(out, "  "+res.Summary)
	}
	return nil
}

func shortSHA(sha string) string {
	if len(sha) > 7 {
		return sha[:7]
	}
	return sha
}

func firstLine(s string) string {
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		return s[:i]
	}
	return s
}

func oneLineText(s string) string {
	s = strings.ReplaceAll(s, "\r\n", " ")
	s = strings.ReplaceAll(s, "\n", " ")
	return strings.TrimSpace(s)
}
