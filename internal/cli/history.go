package cli

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/pratapP3453S/contextos/internal/ui"
	"github.com/spf13/cobra"
)

func newHistoryCmd() *cobra.Command {
	var search string
	var deleteID string
	cmd := &cobra.Command{
		Use:   "history",
		Short: "List or search saved conversations",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			repo, err := resolveRepo()
			if err != nil {
				return err
			}
			return RunHistory(cmd.Context(), repo, search, deleteID, os.Stdin, os.Stdout)
		},
	}
	cmd.Flags().StringVar(&search, "search", "", "search message content")
	cmd.Flags().StringVar(&deleteID, "delete", "", "delete a conversation by ID")
	return cmd
}

// RunHistory lists, searches or deletes conversations.
func RunHistory(ctx context.Context, repo, search, deleteID string, in io.Reader, out io.Writer) error {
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

	if deleteID != "" {
		fmt.Fprintf(out, "Delete conversation %s? [y/N] ", deleteID)
		reader := bufio.NewReader(in)
		line, _ := reader.ReadString('\n')
		answer := strings.ToLower(strings.TrimSpace(line))
		if answer != "y" && answer != "yes" {
			fmt.Fprintln(out, "Cancelled.")
			return nil
		}
		if err := db.DeleteConversation(ctx, deleteID); err != nil {
			return err
		}
		fmt.Fprintln(out, "Deleted conversation", deleteID)
		return nil
	}

	if search != "" {
		hits, err := db.SearchMessagesFTS(ctx, search, 20)
		if err != nil {
			return err
		}
		if len(hits) == 0 {
			fmt.Fprintf(out, "No messages match %q.\n", search)
			return nil
		}
		var rows [][]string
		for _, m := range hits {
			snippet := strings.ReplaceAll(m.Content, "\n", " ")
			if len(snippet) > 80 {
				snippet = snippet[:80] + "..."
			}
			rows = append(rows, []string{m.ConversationID, m.Role, snippet})
		}
		fmt.Fprintln(out, ui.RenderTable([]string{"ID", "Role", "Snippet"}, rows, 100))
		return nil
	}

	convs, err := db.ListConversations(ctx, 20)
	if err != nil {
		return err
	}
	if len(convs) == 0 {
		fmt.Fprintln(out, "No conversations yet.")
		return nil
	}
	var rows [][]string
	for _, c := range convs {
		branch := "-"
		if c.BranchID != "" {
			branch = c.BranchID
			if b, err := db.GetCurrentBranch(ctx); err == nil && b.ID == c.BranchID {
				branch = b.Name
			}
		}
		updated := time.UnixMilli(c.UpdatedAt).Format("2006-01-02 15:04")
		tokens := fmt.Sprintf("in=%d out=%d", c.TotalInTokens, c.TotalOutTokens)
		rows = append(rows, []string{c.ID, updated, branch, c.Model, tokens, c.Title})
	}
	fmt.Fprintln(out, ui.RenderTable([]string{"ID", "Updated", "Branch", "Model", "Tokens", "Title"}, rows, 110))
	return nil
}
