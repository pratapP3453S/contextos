package cli

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"

	"github.com/pratapP3453S/contextos/internal/store"
	"github.com/pratapP3453S/contextos/internal/ui"
	"github.com/spf13/cobra"
)

func newGraphCmd() *cobra.Command {
	var all bool
	var limit int
	var jsonOut bool
	cmd := &cobra.Command{
		Use:   "graph",
		Short: "Show conversation branch graph",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			repo, err := resolveRepo()
			if err != nil {
				return err
			}
			return runGraph(cmd.Context(), repo, all, limit, jsonOut, os.Stdout)
		},
	}
	cmd.Flags().BoolVar(&all, "all", false, "show all root conversations")
	cmd.Flags().IntVar(&limit, "limit", 30, "max roots to show")
	cmd.Flags().BoolVar(&jsonOut, "json", false, "print JSON")
	return cmd
}

func toUIGraphNode(t store.TreeNode) *ui.GraphNode {
	n := &ui.GraphNode{
		ID:       t.ID,
		ParentID: t.ParentID,
		Title:    t.Title,
		Depth:    t.Depth,
		MsgCount: t.MsgCount,
		Anchor:   t.Anchor,
		Model:    t.Model,
		Tokens:   t.Tokens,
	}
	for _, c := range t.Children {
		if c != nil {
			n.Children = append(n.Children, toUIGraphNode(*c))
		}
	}
	return n
}

func runGraph(ctx context.Context, repo string, all bool, limit int, jsonOut bool, out io.Writer) error {
	if ctx == nil {
		ctx = context.Background()
	}
	db, err := openDB(repo)
	if err != nil {
		return err
	}
	defer db.Close()

	tree, err := db.ListConversationTree(ctx, "")
	if err != nil {
		return err
	}
	if !all && len(tree) > 10 {
		tree = tree[:10]
	}
	if limit > 0 && len(tree) > limit {
		tree = tree[:limit]
	}

	type nodeOut struct {
		ID       string `json:"id"`
		ParentID string `json:"parent_id"`
		Depth    int    `json:"depth"`
		Title    string `json:"title"`
		MsgCount int    `json:"msg_count"`
		Anchor   string `json:"anchor"`
		Tokens   int64  `json:"tokens"`
		Model    string `json:"model"`
	}
	var allNodes []nodeOut
	var uiRoots []*ui.GraphNode
	var walk func(t store.TreeNode, depth int)
	walk = func(t store.TreeNode, depth int) {
		allNodes = append(allNodes, nodeOut{
			ID: t.ID, ParentID: t.ParentID, Depth: depth, Title: t.Title,
			MsgCount: t.MsgCount, Anchor: t.Anchor, Tokens: t.Tokens, Model: t.Model,
		})
		for _, c := range t.Children {
			if c != nil {
				walk(*c, depth+1)
			}
		}
	}
	for _, t := range tree {
		walk(t, 0)
		uiRoots = append(uiRoots, toUIGraphNode(t))
	}

	if jsonOut {
		if allNodes == nil {
			allNodes = []nodeOut{}
		}
		b, err := json.MarshalIndent(allNodes, "", "  ")
		if err != nil {
			return err
		}
		fmt.Fprintln(out, string(b))
		return nil
	}
	fmt.Fprint(out, ui.RenderGraphView(uiRoots, 80, "auto"))
	return nil
}
