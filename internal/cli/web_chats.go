package cli

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/spf13/cobra"
)

func newWebChatsCmd() *cobra.Command {
	var jsonOut bool
	var limit int
	cmd := &cobra.Command{
		Use:     "web-chats [session-id]",
		Aliases: []string{"web"},
		Short:   "List or inspect saved browser-extension web AI chats",
		Args:    cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			repo, err := resolveRepo()
			if err != nil {
				return err
			}
			sid := ""
			if len(args) == 1 {
				sid = args[0]
			}
			return RunWebChats(cmd.Context(), repo, sid, limit, jsonOut, os.Stdout)
		},
	}
	cmd.Flags().IntVar(&limit, "limit", 20, "maximum saved chats to list")
	cmd.Flags().BoolVar(&jsonOut, "json", false, "print JSON output")
	return cmd
}

// RunWebChats lists saved browser-extension web AI chats or prints one session's working set.
func RunWebChats(ctx context.Context, repo, sessionID string, limit int, jsonOut bool, out io.Writer) error {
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

	if sid := strings.TrimSpace(sessionID); sid != "" {
		st, ok, err := db.GetConversationState(ctx, sid)
		if err != nil {
			return err
		}
		if !ok {
			return fmt.Errorf("web chat %q not found", sid)
		}
		if jsonOut {
			b, _ := json.MarshalIndent(st, "", "  ")
			_, err = fmt.Fprintln(out, string(b))
			return err
		}
		fmt.Fprintf(out, "Session: %s (%s)\n", st.ConversationID, st.Source)
		if st.Topic != "" {
			fmt.Fprintf(out, "Topic:   %s\n", st.Topic)
		}
		if len(st.ActiveFiles) > 0 {
			fmt.Fprintf(out, "Files:   %s\n", strings.Join(st.ActiveFiles, ", "))
		}
		if len(st.ActiveSymbols) > 0 {
			fmt.Fprintf(out, "Symbols: %s\n", strings.Join(st.ActiveSymbols, ", "))
		}
		if st.UpdatedAt > 0 {
			fmt.Fprintf(out, "Updated: %s\n", time.UnixMilli(st.UpdatedAt).Format("2006-01-02 15:04"))
		}
		return nil
	}

	chats, err := db.ListConversationStates(ctx, "web", limit)
	if err != nil {
		return err
	}
	if jsonOut {
		b, _ := json.MarshalIndent(chats, "", "  ")
		_, err = fmt.Fprintln(out, string(b))
		return err
	}
	if len(chats) == 0 {
		fmt.Fprintln(out, "No saved web AI extension chats yet.")
		return nil
	}
	fmt.Fprintf(out, "Saved web AI chats (%d):\n", len(chats))
	for i, c := range chats {
		ts := ""
		if c.UpdatedAt > 0 {
			ts = time.UnixMilli(c.UpdatedAt).Format("2006-01-02 15:04")
		}
		fmt.Fprintf(out, "  %d. [%s] %s · %d file(s) · %s\n     id: %s\n", i+1, c.Source, c.Topic, len(c.ActiveFiles), ts, c.ConversationID)
	}
	return nil
}
