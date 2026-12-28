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

// LoadMessagesUpTo returns messages in convID up to and including upToMsgID.
// When upToMsgID points to a user message, its paired assistant reply (seq+1)
// is also included so a branched sub-chat inherits the full Q&A turn.
func (d *DB) loadMessagesUpTo(ctx context.Context, convID, upToMsgID string) ([]Message, error) {
	if upToMsgID == "" {
		return d.ListMessages(ctx, convID)
	}
	var seq int
	var role string
	err := d.SQL.QueryRowContext(ctx,
		`SELECT seq, role FROM messages WHERE id = ? AND conversation_id = ?`, upToMsgID, convID).Scan(&seq, &role)
	if err != nil {
		if err == sql.ErrNoRows {
			return d.ListMessages(ctx, convID)
		}
		return nil, err
	}
	cutoff := seq
	if role == "user" {
		cutoff = seq + 1
	}
	rows, err := d.SQL.QueryContext(ctx,
		`SELECT id, conversation_id, parent_message_id, seq, role, content, reasoning_summary, model, status, error_message, in_tokens, out_tokens, latency_ms, created_at
		 FROM messages WHERE conversation_id = ? AND seq <= ? ORDER BY seq ASC`, convID, cutoff)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Message
	for rows.Next() {
		m, err := scanMessage(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

// LoadMessagesWithInheritance returns chronological messages for convID,
// prepending ancestor conversation context up to each branch's parent_message_id
// (supporting arbitrarily nested sub-chats with cycle guard and depth cap 32).
func (d *DB) LoadMessagesWithInheritance(ctx context.Context, convID string, limit int) ([]Message, error) {
	if limit <= 0 {
		limit = 12
	}
	type segment struct {
		convID    string
		upToMsgID string
	}
	var chain []segment
	visited := map[string]bool{}
	curID := convID
	childUpTo := ""
	for curID != "" && len(visited) < 32 {
		if visited[curID] {
			break
		}
		visited[curID] = true
		chain = append(chain, segment{convID: curID, upToMsgID: childUpTo})
		c, err := d.GetConversation(ctx, curID)
		if err != nil {
			if err == sql.ErrNoRows {
				break
			}
			return nil, err
		}
		curID = c.ParentConvID
		childUpTo = c.ParentMessageID
	}
	var out []Message
	for i := len(chain) - 1; i >= 0; i-- {
		seg := chain[i]
		msgs, err := d.loadMessagesUpTo(ctx, seg.convID, seg.upToMsgID)
		if err != nil {
			return nil, err
		}
		out = append(out, msgs...)
	}
	if len(out) > limit {
		out = out[len(out)-limit:]
	}
	return out, nil
}

// MessageInfo holds metadata for a prompt turn and its linked sub-chats.
type MessageInfo struct {
	UserMsgID string
	ConvID    string
	Seq       int
	Model     string
	Status    string
	InTokens  int
	OutTokens int
	LatencyMs int64
	CreatedAt int64
	SubChats  int
}

// GetMessageInfo returns turn metadata for a user message plus its paired
// assistant reply (if present) and count of sub-chats branched from it.
func (d *DB) GetMessageInfo(ctx context.Context, userMsgID string) (MessageInfo, error) {
	var info MessageInfo
	err := d.SQL.QueryRowContext(ctx,
		`SELECT id, conversation_id, seq, COALESCE(model, ''), status, in_tokens, out_tokens, latency_ms, created_at
		 FROM messages WHERE id = ?`, userMsgID).
		Scan(&info.UserMsgID, &info.ConvID, &info.Seq, &info.Model, &info.Status, &info.InTokens, &info.OutTokens, &info.LatencyMs, &info.CreatedAt)
	if err != nil {
		return info, err
	}
	var aModel, aStatus string
	var aIn, aOut int
	var aLat int64
	if aerr := d.SQL.QueryRowContext(ctx,
		`SELECT COALESCE(model, ''), status, in_tokens, out_tokens, latency_ms
		 FROM messages WHERE conversation_id = ? AND seq = ? AND role = 'assistant'`, info.ConvID, info.Seq+1).
		Scan(&aModel, &aStatus, &aIn, &aOut, &aLat); aerr == nil {
		if aModel != "" {
			info.Model = aModel
		}
		info.Status = aStatus
		info.InTokens += aIn
		info.OutTokens += aOut
		info.LatencyMs = aLat
	}
	_ = d.SQL.QueryRowContext(ctx, `SELECT COUNT(*) FROM conversations WHERE parent_message_id = ?`, userMsgID).Scan(&info.SubChats)
	return info, nil
}

// DeleteTurn deletes a user message and its paired assistant reply (if any),
// cleans messages_fts, and decrements conversation token totals atomically.
func (d *DB) DeleteTurn(ctx context.Context, convID, userMsgID string) error {
	return d.WithTx(ctx, func(tx *sql.Tx) error {
		var seq, uIn, uOut int
		if err := tx.QueryRowContext(ctx,
			`SELECT seq, in_tokens, out_tokens FROM messages WHERE id = ? AND conversation_id = ?`, userMsgID, convID).
			Scan(&seq, &uIn, &uOut); err != nil {
			return err
		}
		ids := []string{userMsgID}
		totalIn, totalOut := uIn, uOut
		var aID string
		var aIn, aOut int
		if err := tx.QueryRowContext(ctx,
			`SELECT id, in_tokens, out_tokens FROM messages WHERE conversation_id = ? AND seq = ? AND role = 'assistant'`, convID, seq+1).
			Scan(&aID, &aIn, &aOut); err == nil && aID != "" {
			ids = append(ids, aID)
			totalIn += aIn
			totalOut += aOut
		}
		for _, id := range ids {
			if _, err := tx.ExecContext(ctx, `DELETE FROM messages_fts WHERE message_id = ?`, id); err != nil {
				return err
			}
			if _, err := tx.ExecContext(ctx, `DELETE FROM messages WHERE id = ?`, id); err != nil {
				return err
			}
		}
		_, err := tx.ExecContext(ctx,
			`UPDATE conversations SET total_in_tokens = MAX(0, total_in_tokens - ?), total_out_tokens = MAX(0, total_out_tokens - ?) WHERE id = ?`,
			totalIn, totalOut, convID)
		return err
	})
}

// ListUserMessageIDs returns user message IDs for a conversation in seq order.
func (d *DB) ListUserMessageIDs(ctx context.Context, convID string) ([]string, error) {
	rows, err := d.SQL.QueryContext(ctx,
		`SELECT id FROM messages WHERE conversation_id = ? AND role = 'user' ORDER BY seq ASC`, convID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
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
