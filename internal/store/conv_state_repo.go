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
)

// ConversationState stores the compact, persistent working set for one chat
// (CLI conversation, MCP session, or browser-extension chat tab) so follow-ups
// stay anchored to exact files/symbols/decisions even after 20+ turns.
type ConversationState struct {
	ConversationID string
	BranchID       string
	Topic          string
	ActiveFiles    []string
	ActiveSymbols  []string
	ActiveMemory   []string
	UpdatedAt      int64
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
		`SELECT conversation_id, branch_id, topic, active_files_json, active_syms_json, active_mem_json, updated_at
		 FROM conversation_state WHERE conversation_id = ?`, convID).Scan(
		&st.ConversationID, &branchID, &st.Topic, &filesJSON, &symsJSON, &memJSON, &st.UpdatedAt,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return ConversationState{}, false, nil
	}
	if err != nil {
		return ConversationState{}, false, err
	}
	st.BranchID = branchID.String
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
		`INSERT INTO conversation_state(conversation_id, branch_id, topic, active_files_json, active_syms_json, active_mem_json, updated_at)
		 VALUES(?, ?, ?, ?, ?, ?, ?)
		 ON CONFLICT(conversation_id) DO UPDATE SET
		   branch_id = excluded.branch_id,
		   topic = excluded.topic,
		   active_files_json = excluded.active_files_json,
		   active_syms_json = excluded.active_syms_json,
		   active_mem_json = excluded.active_mem_json,
		   updated_at = excluded.updated_at`,
		convID, nullStr(st.BranchID), topic, string(filesJSON), string(symsJSON), string(memJSON), now)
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
