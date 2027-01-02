package compiler

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"github.com/pratapP3453S/contextos/internal/store"
)

const (
	crossAgentMaxAge    = 48 * time.Hour
	crossAgentMaxLines  = 4
	crossAgentMaxTokens = 120
)

// buildCrossAgentMemory returns a tiny, strictly scoped summary of recent work
// from OTHER AI agents/sessions (web extension, MCP, CLI) on the SAME branch
// that overlaps activePaths. Returns "" (0 tokens) when nothing matches.
func buildCrossAgentMemory(ctx context.Context, db *store.DB, branchID, currentSessionID string, activePaths []string, budget int) string {
	if db == nil || len(activePaths) == 0 || budget <= 0 {
		return ""
	}
	pathSet := map[string]bool{}
	modSet := map[string]bool{}
	for _, p := range activePaths {
		norm := filepath.ToSlash(strings.TrimSpace(p))
		if norm == "" {
			continue
		}
		pathSet[norm] = true
		if dir := filepath.ToSlash(filepath.Dir(norm)); dir != "" && dir != "." {
			modSet[dir] = true
		}
	}
	if len(pathSet) == 0 {
		return ""
	}

	cutoff := time.Now().Add(-crossAgentMaxAge).UnixMilli()
	states, err := db.ListConversationStates(ctx, "", 20)
	if err != nil || len(states) == 0 {
		return ""
	}

	seen := map[string]bool{}
	var lines []string
	curID := strings.TrimSpace(currentSessionID)
	for _, st := range states {
		if len(lines) >= crossAgentMaxLines {
			break
		}
		// Never echo the current session or leak across branches or stale chats.
		if curID != "" && st.ConversationID == curID {
			continue
		}
		if st.BranchID != "" && branchID != "" && st.BranchID != branchID {
			continue
		}
		if st.UpdatedAt > 0 && st.UpdatedAt < cutoff {
			continue
		}
		topic := strings.TrimSpace(st.Topic)
		if topic == "" {
			continue
		}
		var shared []string
		for _, f := range st.ActiveFiles {
			nf := filepath.ToSlash(strings.TrimSpace(f))
			if pathSet[nf] {
				shared = append(shared, nf)
				continue
			}
			if dir := filepath.ToSlash(filepath.Dir(nf)); dir != "" && dir != "." && modSet[dir] && len(shared) == 0 {
				shared = append(shared, nf)
			}
		}
		if len(shared) == 0 {
			continue
		}
		if len(topic) > 72 {
			topic = topic[:69] + "..."
		}
		src := st.Source
		if src == "" {
			src = store.InferSessionSource(st.ConversationID, "")
		}
		dedupKey := strings.ToLower(src + "|" + topic + "|" + shared[0])
		if seen[dedupKey] {
			continue
		}
		seen[dedupKey] = true
		lines = append(lines, fmt.Sprintf("- [%s] %s (%s)", src, topic, shared[0]))
	}
	if len(lines) == 0 {
		return ""
	}
	capTok := crossAgentMaxTokens
	if budget/8 < capTok {
		capTok = budget / 8
	}
	return fitWholeLines(strings.Join(lines, "\n"), capTok)
}
