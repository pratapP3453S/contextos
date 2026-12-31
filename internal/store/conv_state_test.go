package store

import (
	"context"
	"testing"
	"time"
)

func TestInferSessionSource(t *testing.T) {
	cases := []struct {
		id, explicit, want string
	}{
		{"web:chatgpt.com:/c/123", "bridge", "web:chatgpt"},
		{"web:claude.ai:/chat/abc", "bridge", "web:claude"},
		{"web:gemini.google.com:/app", "bridge", "web:gemini"},
		{"web:custom.ai:/chat", "bridge", "web:custom.ai"},
		{"mcp:cursor-1", "mcp", "mcp"},
		{"01JQXYZ", "cli", "cli"},
		{"custom-session", "mcp", "mcp"},
	}
	for _, tc := range cases {
		if got := InferSessionSource(tc.id, tc.explicit); got != tc.want {
			t.Errorf("InferSessionSource(%q, %q) = %q, want %q", tc.id, tc.explicit, got, tc.want)
		}
	}
}

func TestConversationStateSourceCountsAndPrune(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()

	old := time.Now().Add(-45 * 24 * time.Hour).UnixMilli()
	recent := time.Now().Add(-1 * time.Hour).UnixMilli()

	// Old CLI row must NEVER be pruned.
	if err := db.SaveConversationState(ctx, ConversationState{
		ConversationID: "01JQOLDCLI", Source: "cli", Topic: "legacy", UpdatedAt: old,
	}); err != nil {
		t.Fatal(err)
	}
	// Old web & mcp rows must be pruned.
	if err := db.SaveConversationState(ctx, ConversationState{
		ConversationID: "web:chatgpt.com:/c/old", Source: "bridge", Topic: "old gpt", UpdatedAt: old,
	}); err != nil {
		t.Fatal(err)
	}
	if err := db.SaveConversationState(ctx, ConversationState{
		ConversationID: "mcp:old-session", Source: "mcp", Topic: "old mcp", UpdatedAt: old,
	}); err != nil {
		t.Fatal(err)
	}
	// Recent web row must be kept.
	if err := db.SaveConversationState(ctx, ConversationState{
		ConversationID: "web:claude.ai:/chat/new", Source: "bridge", Topic: "new claude", UpdatedAt: recent,
	}); err != nil {
		t.Fatal(err)
	}

	counts, err := db.ListConversationStatesBySource(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if counts["cli"] != 1 || counts["web:chatgpt"] != 1 || counts["web:claude"] != 1 || counts["mcp"] != 1 {
		t.Fatalf("unexpected source counts: %+v", counts)
	}

	pruned, err := db.PruneOldConversationStates(ctx, 30*24*time.Hour)
	if err != nil || pruned != 2 {
		t.Fatalf("expected 2 pruned (old web + old mcp), got %d (err=%v)", pruned, err)
	}
	countsAfter, _ := db.ListConversationStatesBySource(ctx)
	if countsAfter["cli"] != 1 || countsAfter["web:claude"] != 1 || len(countsAfter) != 2 {
		t.Fatalf("unexpected counts after prune: %+v", countsAfter)
	}
}
