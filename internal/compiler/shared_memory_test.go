package compiler

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/pratapP3453S/contextos/internal/store"
)

func TestBuildCrossAgentMemoryScoping(t *testing.T) {
	db, err := store.Open(filepath.Join(t.TempDir(), "index.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx := context.Background()
	now := time.Now().UnixMilli()
	old := time.Now().Add(-72 * time.Hour).UnixMilli()

	mainID, err := db.UpsertBranch(ctx, "main", "aaa111", true)
	if err != nil {
		t.Fatal(err)
	}
	otherID, err := db.UpsertBranch(ctx, "feat/other", "bbb222", false)
	if err != nil {
		t.Fatal(err)
	}

	mustSave := func(st store.ConversationState) {
		t.Helper()
		if err := db.SaveConversationState(ctx, st); err != nil {
			t.Fatalf("SaveConversationState(%s): %v", st.ConversationID, err)
		}
	}

	// 1. Valid match: web:chatgpt, same branch, fresh, overlapping file.
	mustSave(store.ConversationState{
		ConversationID: "web:chatgpt.com:/c/1", Source: "bridge", BranchID: mainID,
		Topic: "Fixed JWT expiry bug", ActiveFiles: []string{"apps/auth/jwt.go"}, UpdatedAt: now,
	})
	// 2. Duplicate of #1 -> must be deduplicated.
	mustSave(store.ConversationState{
		ConversationID: "web:chatgpt.com:/c/dup", Source: "bridge", BranchID: mainID,
		Topic: "Fixed JWT expiry bug", ActiveFiles: []string{"apps/auth/jwt.go"}, UpdatedAt: now - 1000,
	})
	// 3. Wrong branch -> must be excluded.
	mustSave(store.ConversationState{
		ConversationID: "web:claude.ai:/c/2", Source: "bridge", BranchID: otherID,
		Topic: "Other branch refactor", ActiveFiles: []string{"apps/auth/jwt.go"}, UpdatedAt: now,
	})
	// 4. Stale (>48h) -> must be excluded.
	mustSave(store.ConversationState{
		ConversationID: "web:gemini:/c/3", Source: "bridge", BranchID: mainID,
		Topic: "Old auth discussion", ActiveFiles: []string{"apps/auth/jwt.go"}, UpdatedAt: old,
	})
	// 5. Same session -> must be excluded.
	mustSave(store.ConversationState{
		ConversationID: "mcp:current", Source: "mcp", BranchID: mainID,
		Topic: "Current echo", ActiveFiles: []string{"apps/auth/jwt.go"}, UpdatedAt: now,
	})
	// 6. Unrelated file -> must be excluded.
	mustSave(store.ConversationState{
		ConversationID: "web:claude.ai:/c/4", Source: "bridge", BranchID: mainID,
		Topic: "Billing invoice fix", ActiveFiles: []string{"apps/billing/inv.go"}, UpdatedAt: now,
	})

	out := buildCrossAgentMemory(ctx, db, mainID, "mcp:current", []string{"apps/auth/jwt.go"}, 8000)
	if !strings.Contains(out, "[web:chatgpt] Fixed JWT expiry bug (apps/auth/jwt.go)") {
		t.Fatalf("expected web:chatgpt match, got:\n%s", out)
	}
	if strings.Count(out, "\n") != 0 {
		t.Fatalf("expected exactly 1 deduplicated line, got:\n%s", out)
	}
	for _, bad := range []string{"Other branch", "Old auth", "Current echo", "Billing invoice"} {
		if strings.Contains(out, bad) {
			t.Fatalf("should have excluded %q, got:\n%s", bad, out)
		}
	}

	// Freshness notice stays silent (0 tokens) when no knowledge.json / stale modules exist.
	if got := buildFreshnessNotice(t.TempDir(), []string{"apps/auth/jwt.go"}); got != "" {
		t.Fatalf("expected empty freshness notice without stale modules, got %q", got)
	}
}
