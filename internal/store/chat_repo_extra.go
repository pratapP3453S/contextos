package store

import (
	"context"
	"database/sql"
)

// BreadcrumbItem is one node in a conversation breadcrumb.
type BreadcrumbItem struct {
	ID    string
	Title string
}

// TreeNode is one node in a conversation tree.
type TreeNode struct {
	ID       string      `json:"id"`
	ParentID string      `json:"parent_id"`
	Depth    int         `json:"depth"`
	Title    string      `json:"title"`
	MsgCount int         `json:"msg_count"`
	Anchor   string      `json:"anchor"`
	Tokens   int64       `json:"tokens"`
	Model    string      `json:"model"`
	Children []*TreeNode `json:"children,omitempty"`
}

// CreateSubConversation creates a child conversation anchored to a parent message.
func (d *DB) CreateSubConversation(ctx context.Context, parentConvID, parentMsgID, anchorExcerpt, title, branchID, provider, model string) (string, error) {
	c := Conversation{
		Title:           title,
		BranchID:        branchID,
		ParentConvID:    parentConvID,
		ParentMessageID: parentMsgID,
		AnchorExcerpt:   anchorExcerpt,
		Status:          "active",
		Model:           model,
		Provider:        provider,
	}
	return d.CreateConversation(ctx, c)
}

// ListChildConversations returns direct children of a conversation in creation order.
func (d *DB) ListChildConversations(ctx context.Context, parentConvID string) ([]Conversation, error) {
	rows, err := d.SQL.QueryContext(ctx, `SELECT `+convCols+` FROM conversations WHERE parent_conv_id = ? ORDER BY created_at ASC`, parentConvID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Conversation
	for rows.Next() {
		c, err := scanConversation(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// GetBreadcrumb walks parent_conv_id up to root with a 32-hop cycle guard.
func (d *DB) GetBreadcrumb(ctx context.Context, convID string) ([]BreadcrumbItem, error) {
	var out []BreadcrumbItem
	cur := convID
	visited := map[string]bool{}
	for cur != "" && len(visited) < 32 {
		if visited[cur] {
			break
		}
		visited[cur] = true
		c, err := d.GetConversation(ctx, cur)
		if err != nil {
			if err == sql.ErrNoRows {
				break
			}
			return nil, err
		}
		out = append([]BreadcrumbItem{{ID: c.ID, Title: c.Title}}, out...)
		cur = c.ParentConvID
	}
	return out, nil
}

// ListConversationTree returns a nested tree rooted at rootConvID (or all roots
// when rootConvID is empty). Uses a single query per table to avoid SQLite
// single-connection deadlock, with cycle guard and depth cap 32.
func (d *DB) ListConversationTree(ctx context.Context, rootConvID string) ([]TreeNode, error) {
	rows, err := d.SQL.QueryContext(ctx, `SELECT `+convCols+` FROM conversations ORDER BY created_at ASC`)
	if err != nil {
		return nil, err
	}
	byParent := map[string][]Conversation{}
	var root *Conversation
	for rows.Next() {
		c, err := scanConversation(rows)
		if err != nil {
			rows.Close()
			return nil, err
		}
		if c.ID == rootConvID {
			cc := c
			root = &cc
		}
		byParent[c.ParentConvID] = append(byParent[c.ParentConvID], c)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, err
	}
	rows.Close()

	// Load message counts in a separate query after closing rows.
	msgCounts := map[string]int{}
	crows, err := d.SQL.QueryContext(ctx, `SELECT conversation_id, COUNT(*) FROM messages GROUP BY conversation_id`)
	if err == nil {
		for crows.Next() {
			var cid string
			var cnt int
			if scanErr := crows.Scan(&cid, &cnt); scanErr == nil {
				msgCounts[cid] = cnt
			}
		}
		crows.Close()
	}

	visited := map[string]bool{}
	var build func(c Conversation, depth int) *TreeNode
	build = func(c Conversation, depth int) *TreeNode {
		if depth > 32 || visited[c.ID] {
			return nil
		}
		visited[c.ID] = true
		node := &TreeNode{
			ID:       c.ID,
			ParentID: c.ParentConvID,
			Depth:    depth,
			Title:    c.Title,
			MsgCount: msgCounts[c.ID],
			Anchor:   c.AnchorExcerpt,
			Tokens:   c.TotalInTokens + c.TotalOutTokens,
			Model:    c.Model,
		}
		for _, ch := range byParent[c.ID] {
			if child := build(ch, depth+1); child != nil {
				node.Children = append(node.Children, child)
			}
		}
		return node
	}

	var out []TreeNode
	if rootConvID != "" && root != nil {
		if n := build(*root, 0); n != nil {
			out = append(out, *n)
		}
		return out, nil
	}
	for _, c := range byParent[""] {
		if n := build(c, 0); n != nil {
			out = append(out, *n)
		}
	}
	return out, nil
}

// DeleteConversationTree deletes a conversation and all descendants inside a
// single transaction, clearing messages_fts for every descendant first.
func (d *DB) DeleteConversationTree(ctx context.Context, convID string) error {
	return d.WithTx(ctx, func(tx *sql.Tx) error {
		ids := []string{}
		visited := map[string]bool{}
		var collect func(id string) error
		collect = func(id string) error {
			if visited[id] || len(visited) >= 4096 {
				return nil
			}
			visited[id] = true
			ids = append(ids, id)
			rows, err := tx.QueryContext(ctx, `SELECT id FROM conversations WHERE parent_conv_id = ?`, id)
			if err != nil {
				return err
			}
			var children []string
			for rows.Next() {
				var cid string
				if err := rows.Scan(&cid); err != nil {
					rows.Close()
					return err
				}
				children = append(children, cid)
			}
			if err := rows.Err(); err != nil {
				rows.Close()
				return err
			}
			rows.Close()
			for _, c := range children {
				if err := collect(c); err != nil {
					return err
				}
			}
			return nil
		}
		if err := collect(convID); err != nil {
			return err
		}
		for _, id := range ids {
			if _, err := tx.ExecContext(ctx, `DELETE FROM messages_fts WHERE conversation_id = ?`, id); err != nil {
				return err
			}
		}
		for i := len(ids) - 1; i >= 0; i-- {
			if _, err := tx.ExecContext(ctx, `DELETE FROM conversations WHERE id = ?`, ids[i]); err != nil {
				return err
			}
		}
		return nil
	})
}
