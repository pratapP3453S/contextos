package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"
)

// Conversation mirrors a row in conversations.
type Conversation struct {
	ID              string
	Title           string
	BranchID        string
	ParentConvID    string
	ParentMessageID string
	AnchorExcerpt   string
	Status          string
	Model          string
	Provider       string
	Pinned         bool
	TotalInTokens  int64
	TotalOutTokens int64
	CreatedAt      int64
	UpdatedAt      int64
}

// Message mirrors a row in messages.
type Message struct {
	ID                string
	ConversationID    string
	ParentMessageID   string
	Seq               int
	Role              string
	Content           string
	ReasoningSummary  string
	Model             string
	Status            string
	ErrorMessage      string
	InTokens          int
	OutTokens         int
	LatencyMs         int64
	CreatedAt         int64
}

// ContextItem records a context item packed for a message.
type ContextItem struct {
	ItemKind      string
	FileID        int64
	SymbolID      int64
	MemoryID      string
	DisplayRef    string
	IncludeMode   string
	PriorityScore float64
	TokenCount    int
}

// ToolCall mirrors a row in tool_calls.
type ToolCall struct {
	Seq        int
	ToolName   string
	ArgsJSON   string
	ResultText string
	Status     string
	DurationMs int64
}

// SaveTurnInput holds all data saved atomically for one chat turn.
type SaveTurnInput struct {
	ConversationID     string
	ParentMessageID    string // optional: links edited/amended turns
	UserContent        string
	ContextItems       []ContextItem
	ToolCalls          []ToolCall
	AssistantContent   string
	AssistantModel     string
	AssistantStatus    string
	AssistantError     string
	ReasoningSummary   string
	InTokens           int
	OutTokens          int
	LatencyMs          int64
}

// SaveTurnResult holds the message IDs created by a saved turn.
type SaveTurnResult struct {
	UserMessageID      string
	AssistantMessageID string
}

// SaveTurn persists a turn and discards the created message IDs.
func (d *DB) SaveTurn(ctx context.Context, in SaveTurnInput) error {
	_, err := d.SaveTurnWithIDs(ctx, in)
	return err
}

// SaveTurnWithIDs persists a user message, packed context, tool calls and the
// assistant reply in one transaction, then updates conversation totals.
func (d *DB) SaveTurnWithIDs(ctx context.Context, in SaveTurnInput) (SaveTurnResult, error) {
	var result SaveTurnResult
	now := time.Now().UnixMilli()
	err := d.WithTx(ctx, func(tx *sql.Tx) error {
		var maxSeq int
		if err := tx.QueryRowContext(ctx, `SELECT COALESCE(MAX(seq), 0) FROM messages WHERE conversation_id = ?`, in.ConversationID).Scan(&maxSeq); err != nil {
			return err
		}
		userMsgID := NewID()
		result.UserMessageID = userMsgID
		userSeq := maxSeq + 1
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO messages(id, conversation_id, parent_message_id, seq, role, content, status, created_at) VALUES(?, ?, ?, ?, 'user', ?, 'done', ?)`,
			userMsgID, in.ConversationID, nullStr(in.ParentMessageID), userSeq, in.UserContent, now); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO messages_fts(message_id, conversation_id, role, content) VALUES(?, ?, 'user', ?)`,
			userMsgID, in.ConversationID, in.UserContent); err != nil {
			return err
		}

		for _, ci := range in.ContextItems {
			mode := ci.IncludeMode
			if mode == "" {
				mode = "full"
			}
			if _, err := tx.ExecContext(ctx,
				`INSERT INTO message_context_items(message_id, item_kind, file_id, symbol_id, memory_id, display_ref, include_mode, priority_score, token_count)
				 VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?)`,
				userMsgID, ci.ItemKind, nullIfZero(ci.FileID), nullIfZero(ci.SymbolID), nullStr(ci.MemoryID),
				ci.DisplayRef, mode, ci.PriorityScore, ci.TokenCount); err != nil {
				return err
			}
		}

		for i, tc := range in.ToolCalls {
			args := tc.ArgsJSON
			if args == "" {
				args = "{}"
			}
			if _, err := tx.ExecContext(ctx,
				`INSERT INTO tool_calls(id, message_id, seq, tool_name, args_json, result_text, status, duration_ms, created_at)
				 VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?)`,
				NewID(), userMsgID, i+1, tc.ToolName, args, tc.ResultText, tc.Status, tc.DurationMs, now); err != nil {
				return err
			}
		}

		status := in.AssistantStatus
		if status == "" {
			status = "done"
		}
		assistantMsgID := NewID()
		result.AssistantMessageID = assistantMsgID
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO messages(id, conversation_id, seq, role, content, reasoning_summary, model, status, error_message, in_tokens, out_tokens, latency_ms, created_at)
			 VALUES(?, ?, ?, 'assistant', ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			assistantMsgID, in.ConversationID, userSeq+1, in.AssistantContent, in.ReasoningSummary,
			nullStr(in.AssistantModel), status, nullStr(in.AssistantError), in.InTokens, in.OutTokens, in.LatencyMs, now); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO messages_fts(message_id, conversation_id, role, content) VALUES(?, ?, 'assistant', ?)`,
			assistantMsgID, in.ConversationID, in.AssistantContent); err != nil {
			return err
		}

		_, err := tx.ExecContext(ctx,
			`UPDATE conversations SET total_in_tokens = total_in_tokens + ?, total_out_tokens = total_out_tokens + ?, updated_at = ? WHERE id = ?`,
			in.InTokens, in.OutTokens, now, in.ConversationID)
		return err
	})
	return result, err
}

// CreateConversation inserts a conversation and returns its ID.
func (d *DB) CreateConversation(ctx context.Context, c Conversation) (string, error) {
	if c.ID == "" {
		c.ID = NewID()
	}
	now := time.Now().UnixMilli()
	if c.CreatedAt == 0 {
		c.CreatedAt = now
	}
	if c.UpdatedAt == 0 {
		c.UpdatedAt = now
	}
	if c.Status == "" {
		c.Status = "active"
	}
	_, err := d.SQL.ExecContext(ctx,
		`INSERT INTO conversations(id, title, branch_id, parent_conv_id, parent_message_id, anchor_excerpt, status, model, provider, pinned, total_in_tokens, total_out_tokens, created_at, updated_at)
		 VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		c.ID, c.Title, nullStr(c.BranchID), nullStr(c.ParentConvID), nullStr(c.ParentMessageID), c.AnchorExcerpt, c.Status, c.Model, c.Provider,
		boolToInt(c.Pinned), c.TotalInTokens, c.TotalOutTokens, c.CreatedAt, c.UpdatedAt)
	return c.ID, err
}

func scanConversation(sc interface{ Scan(...any) error }) (Conversation, error) {
	var c Conversation
	var branchID, parentID, parentMsgID, anchor sql.NullString
	var pinned int
	err := sc.Scan(&c.ID, &c.Title, &branchID, &parentID, &parentMsgID, &anchor, &c.Status, &c.Model, &c.Provider, &pinned,
		&c.TotalInTokens, &c.TotalOutTokens, &c.CreatedAt, &c.UpdatedAt)
	if err != nil {
		return c, err
	}
	c.BranchID = branchID.String
	c.ParentConvID = parentID.String
	c.ParentMessageID = parentMsgID.String
	c.AnchorExcerpt = anchor.String
	c.Pinned = pinned == 1
	return c, nil
}

const convCols = `id, title, branch_id, parent_conv_id, parent_message_id, anchor_excerpt, status, model, provider, pinned, total_in_tokens, total_out_tokens, created_at, updated_at`

// GetConversation returns one conversation by ID.
func (d *DB) GetConversation(ctx context.Context, id string) (Conversation, error) {
	row := d.SQL.QueryRowContext(ctx, `SELECT `+convCols+` FROM conversations WHERE id = ?`, id)
	return scanConversation(row)
}

// ListConversations returns recent conversations, newest first.
func (d *DB) ListConversations(ctx context.Context, limit int) ([]Conversation, error) {
	if limit <= 0 {
		limit = 20
	}
	rows, err := d.SQL.QueryContext(ctx, `SELECT `+convCols+` FROM conversations ORDER BY updated_at DESC LIMIT ?`, limit)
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

// DeleteConversation removes FTS rows first, then the conversation
// (FK cascade removes messages, context items, tool calls and patches).
func (d *DB) DeleteConversation(ctx context.Context, convID string) error {
	return d.WithTx(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `DELETE FROM messages_fts WHERE conversation_id = ?`, convID); err != nil {
			return err
		}
		res, err := tx.ExecContext(ctx, `DELETE FROM conversations WHERE id = ?`, convID)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return errors.New("conversation not found")
		}
		return nil
	})
}

// LoadRecentMessages returns the last limit messages in chronological order.
func (d *DB) LoadRecentMessages(ctx context.Context, convID string, limit int) ([]Message, error) {
	if limit <= 0 {
		limit = 6
	}
	rows, err := d.SQL.QueryContext(ctx,
		`SELECT id, conversation_id, parent_message_id, seq, role, content, reasoning_summary, model, status, error_message, in_tokens, out_tokens, latency_ms, created_at
		 FROM messages WHERE conversation_id = ? ORDER BY seq DESC LIMIT ?`, convID, limit)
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
	// reverse to chronological order
	for i, j := 0, len(out)-1; i < j; i, j = i+1, j-1 {
		out[i], out[j] = out[j], out[i]
	}
	return out, rows.Err()
}

func scanMessage(sc interface{ Scan(...any) error }) (Message, error) {
	var m Message
	var parentID, model, errMsg sql.NullString
	err := sc.Scan(&m.ID, &m.ConversationID, &parentID, &m.Seq, &m.Role, &m.Content, &m.ReasoningSummary, &model, &m.Status, &errMsg, &m.InTokens, &m.OutTokens, &m.LatencyMs, &m.CreatedAt)
	if err != nil {
		return m, err
	}
	m.ParentMessageID = parentID.String
	m.Model = model.String
	m.ErrorMessage = errMsg.String
	return m, nil
}

// SearchMessagesFTS searches message content ordered by bm25.
func (d *DB) SearchMessagesFTS(ctx context.Context, query string, limit int) ([]Message, error) {
	match := sanitizeFTSTokens(query)
	if match == "" {
		return nil, nil
	}
	if limit <= 0 {
		limit = 10
	}
	rows, err := d.SQL.QueryContext(ctx,
		`SELECT m.id, m.conversation_id, m.parent_message_id, m.seq, m.role, m.content, m.reasoning_summary, m.model, m.status, m.error_message, m.in_tokens, m.out_tokens, m.latency_ms, m.created_at
		 FROM messages_fts JOIN messages m ON m.id = CAST(messages_fts.message_id AS TEXT)
		 WHERE messages_fts MATCH ? ORDER BY bm25(messages_fts) LIMIT ?`, match, limit)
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

// ListMessages returns all messages for a conversation in order (used by tests/tools).
func (d *DB) ListMessages(ctx context.Context, convID string) ([]Message, error) {
	rows, err := d.SQL.QueryContext(ctx,
		`SELECT id, conversation_id, parent_message_id, seq, role, content, reasoning_summary, model, status, error_message, in_tokens, out_tokens, latency_ms, created_at
		 FROM messages WHERE conversation_id = ? ORDER BY seq ASC`, convID)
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

// LoadStageCalls returns persisted stage:* tool_calls for the latest turn in a conversation.
func (d *DB) LoadStageCalls(ctx context.Context, convID string) ([]ToolCall, error) {
	rows, err := d.SQL.QueryContext(ctx, `
		SELECT tc.seq, tc.tool_name, tc.args_json, tc.result_text, tc.status, tc.duration_ms
		FROM tool_calls tc
		JOIN messages m ON m.id = tc.message_id
		WHERE m.conversation_id = ?
		  AND tc.tool_name LIKE 'stage:%'
		  AND m.seq = (
		      SELECT MAX(m2.seq) FROM messages m2
		      JOIN tool_calls tc2 ON tc2.message_id = m2.id
		      WHERE m2.conversation_id = ? AND tc2.tool_name LIKE 'stage:%'
		  )
		ORDER BY tc.seq ASC`, convID, convID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []ToolCall
	for rows.Next() {
		var tc ToolCall
		if err := rows.Scan(&tc.Seq, &tc.ToolName, &tc.ArgsJSON, &tc.ResultText, &tc.Status, &tc.DurationMs); err != nil {
			return nil, err
		}
		out = append(out, tc)
	}
	return out, rows.Err()
}

// JSONList is a small helper to marshal string slices for DB storage.
func JSONList(items []string) string {
	if items == nil {
		items = []string{}
	}
	b, _ := json.Marshal(items)
	return string(b)
}
