package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"time"
)

const (
	maxStateFiles   = 12
	maxStateSymbols = 16
	maxStateMemory  = 8
	maxStateTopic   = 160
	// DefaultSessionStateMaxAge prunes idle web/MCP working states older than 30 days.
	DefaultSessionStateMaxAge = 30 * 24 * time.Hour
)

// ConversationState stores the compact, persistent working set for one chat
// (CLI conversation, MCP session, or browser-extension chat tab) so follow-ups
// stay anchored to exact files/symbols/decisions even after 20+ turns.
type ConversationState struct {
	ConversationID string
	Source         string // cli | mcp | web:chatgpt | web:claude | web:gemini | web:<host>
	BranchID       string
	Topic          string
	ActiveFiles    []string
	ActiveSymbols  []string
	ActiveMemory   []string
	UpdatedAt      int64
}

// InferSessionSource normalizes a session source from an explicit tag or session ID prefix.
func InferSessionSource(sessionID, explicit string) string {
	id := strings.ToLower(strings.TrimSpace(sessionID))
	if strings.HasPrefix(id, "web:") {
		rest := strings.TrimPrefix(id, "web:")
		host := rest
		if i := strings.IndexByte(rest, ':'); i >= 0 {
			host = rest[:i]
		}
		switch {
		case strings.Contains(host, "chatgpt") || strings.Contains(host, "openai"):
			return "web:chatgpt"
		case strings.Contains(host, "claude"):
			return "web:claude"
		case strings.Contains(host, "gemini"):
			return "web:gemini"
		case strings.Contains(host, "deepseek"):
			return "web:deepseek"
		case strings.Contains(host, "perplexity"):
			return "web:perplexity"
		case strings.Contains(host, "grok"):
			return "web:grok"
		case host != "":
			return "web:" + host
		default:
			return "web"
		}
	}
	if strings.HasPrefix(id, "mcp:") {
		return "mcp"
	}
	if e := strings.ToLower(strings.TrimSpace(explicit)); e != "" && e != "bridge" {
		return e
	}
	if strings.EqualFold(strings.TrimSpace(explicit), "bridge") {
		return "web"
	}
	return "cli"
}

func capUniqueStrings(items []string, limit int) []string {
	if limit <= 0 || len(items) == 0 {
		return []string{}
	}
	seen := make(map[string]bool, len(items))
	out := make([]string, 0, min(len(items), limit))
	for _, s := range items {
		s = strings.TrimSpace(s)
		if s == "" || seen[s] {
			continue
		}
		seen[s] = true
		out = append(out, s)
		if len(out) >= limit {
			break
		}
	}
	return out
}

// GetConversationState returns the stored working set for convID, or an empty
// state with ok=false when none exists yet.
func (d *DB) GetConversationState(ctx context.Context, convID string) (ConversationState, bool, error) {
	convID = strings.TrimSpace(convID)
	if convID == "" {
		return ConversationState{}, false, nil
	}
	var st ConversationState
	var branchID sql.NullString
	var filesJSON, symsJSON, memJSON string
	err := d.reader().QueryRowContext(ctx,
		`SELECT conversation_id, source, branch_id, topic, active_files_json, active_syms_json, active_mem_json, updated_at
		 FROM conversation_state WHERE conversation_id = ?`, convID).Scan(
		&st.ConversationID, &st.Source, &branchID, &st.Topic, &filesJSON, &symsJSON, &memJSON, &st.UpdatedAt,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return ConversationState{}, false, nil
	}
	if err != nil {
		return ConversationState{}, false, err
	}
	st.BranchID = branchID.String
	if st.Source == "" {
		st.Source = InferSessionSource(st.ConversationID, "")
	}
	_ = json.Unmarshal([]byte(filesJSON), &st.ActiveFiles)
	_ = json.Unmarshal([]byte(symsJSON), &st.ActiveSymbols)
	_ = json.Unmarshal([]byte(memJSON), &st.ActiveMemory)
	return st, true, nil
}

// SaveConversationState upserts a bounded per-chat working set.
func (d *DB) SaveConversationState(ctx context.Context, st ConversationState) error {
	convID := strings.TrimSpace(st.ConversationID)
	if convID == "" {
		return nil
	}
	source := InferSessionSource(convID, st.Source)
	topic := strings.TrimSpace(st.Topic)
	if len(topic) > maxStateTopic {
		topic = topic[:maxStateTopic]
	}
	filesJSON, _ := json.Marshal(capUniqueStrings(st.ActiveFiles, maxStateFiles))
	symsJSON, _ := json.Marshal(capUniqueStrings(st.ActiveSymbols, maxStateSymbols))
	memJSON, _ := json.Marshal(capUniqueStrings(st.ActiveMemory, maxStateMemory))
	now := st.UpdatedAt
	if now <= 0 {
		now = time.Now().UnixMilli()
	}
	_, err := d.SQL.ExecContext(ctx,
		`INSERT INTO conversation_state(conversation_id, source, branch_id, topic, active_files_json, active_syms_json, active_mem_json, updated_at)
		 VALUES(?, ?, ?, ?, ?, ?, ?, ?)
		 ON CONFLICT(conversation_id) DO UPDATE SET
		   source = excluded.source,
		   branch_id = excluded.branch_id,
		   topic = excluded.topic,
		   active_files_json = excluded.active_files_json,
		   active_syms_json = excluded.active_syms_json,
		   active_mem_json = excluded.active_mem_json,
		   updated_at = excluded.updated_at`,
		convID, source, nullStr(st.BranchID), topic, string(filesJSON), string(symsJSON), string(memJSON), now)
	return err
}

// DeleteConversationState removes stored working memory for convID.
func (d *DB) DeleteConversationState(ctx context.Context, convID string) error {
	convID = strings.TrimSpace(convID)
	if convID == "" {
		return nil
	}
	_, err := d.SQL.ExecContext(ctx, `DELETE FROM conversation_state WHERE conversation_id = ?`, convID)
	return err
}

// ListConversationStates returns saved working states newest first, optionally
// filtered by source prefix (e.g. "web" for all browser-extension chats).
func (d *DB) ListConversationStates(ctx context.Context, sourcePrefix string, limit int) ([]ConversationState, error) {
	if limit <= 0 {
		limit = 20
	}
	q := `SELECT conversation_id, source, branch_id, topic, active_files_json, active_syms_json, active_mem_json, updated_at
		FROM conversation_state`
	var args []any
	if p := strings.ToLower(strings.TrimSpace(sourcePrefix)); p != "" {
		q += ` WHERE LOWER(source) LIKE ?`
		args = append(args, p+"%")
	}
	q += ` ORDER BY updated_at DESC LIMIT ?`
	args = append(args, limit)
	rows, err := d.reader().QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []ConversationState
	for rows.Next() {
		var st ConversationState
		var branchID sql.NullString
		var filesJSON, symsJSON, memJSON string
		if err := rows.Scan(&st.ConversationID, &st.Source, &branchID, &st.Topic, &filesJSON, &symsJSON, &memJSON, &st.UpdatedAt); err != nil {
			return nil, err
		}
		st.BranchID = branchID.String
		_ = json.Unmarshal([]byte(filesJSON), &st.ActiveFiles)
		_ = json.Unmarshal([]byte(symsJSON), &st.ActiveSymbols)
		_ = json.Unmarshal([]byte(memJSON), &st.ActiveMemory)
		out = append(out, st)
	}
	return out, rows.Err()
}

// ListConversationStatesBySource returns counts of stored working states grouped by source.
func (d *DB) ListConversationStatesBySource(ctx context.Context) (map[string]int, error) {
	rows, err := d.reader().QueryContext(ctx,
		`SELECT COALESCE(NULLIF(source, ''), 'cli'), COUNT(*) FROM conversation_state GROUP BY 1`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]int{}
	for rows.Next() {
		var src string
		var n int
		if err := rows.Scan(&src, &n); err != nil {
			return nil, err
		}
		out[src] = n
	}
	return out, rows.Err()
}

// PruneOldConversationStates deletes idle non-CLI (web/mcp) working states older
// than maxAge so .cos/index.db stays lean without touching CLI conversations.
func (d *DB) PruneOldConversationStates(ctx context.Context, maxAge time.Duration) (int64, error) {
	if maxAge <= 0 {
		maxAge = DefaultSessionStateMaxAge
	}
	cutoff := time.Now().Add(-maxAge).UnixMilli()
	res, err := d.SQL.ExecContext(ctx,
		`DELETE FROM conversation_state WHERE source <> 'cli' AND updated_at > 0 AND updated_at < ?`, cutoff)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}
