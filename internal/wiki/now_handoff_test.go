package wiki

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/pratapP3453S/contextos/internal/memory"
	"github.com/pratapP3453S/contextos/internal/store"
)

func TestUpdateNowPinsExplicitHandoffUntilCleared(t *testing.T) {
	repo, db, _ := setupNowRepo(t)
	ctx := context.Background()
	cosDir := filepath.Join(repo, ".cos")

	// Conversation-derived focus that handoff must override.
	convID := "conv-ho"
	if _, err := db.CreateConversation(ctx, store.Conversation{ID: convID, Title: "Old topic"}); err != nil {
		t.Fatal(err)
	}
	if _, err := db.SaveTurnWithIDs(ctx, store.SaveTurnInput{
		ConversationID: convID, UserContent: "Old conversation focus", AssistantContent: "ok", AssistantStatus: "done",
	}); err != nil {
		t.Fatal(err)
	}

	if err := memory.SaveHandoff(cosDir, memory.Handoff{
		Focus:    "Finish billing webhook idempotency",
		Next:     "Add unique constraint on event_id",
		Blockers: "Waiting on staging DB access",
		Summary:  "Retry handler written, migration pending",
		Files:    []string{"service.go"},
	}); err != nil {
		t.Fatal(err)
	}

	// Repeated UpdateNow calls (sync, MCP cleanup, nil-DB hooks) must never wipe it.
	for i := 0; i < 2; i++ {
		var handle *store.DB = db
		if i == 1 {
			handle = nil
		}
		if _, err := UpdateNow(ctx, handle, repo); err != nil {
			t.Fatalf("UpdateNow pass %d: %v", i, err)
		}
		b, err := os.ReadFile(filepath.Join(repo, ".cos", "wiki", "NOW.md"))
		if err != nil {
			t.Fatal(err)
		}
		s := string(b)
		for _, want := range []string{
			"- Focus: Finish billing webhook idempotency",
			"- Next: Add unique constraint on event_id",
			"- Blockers: Waiting on staging DB access",
			"- Summary: Retry handler written, migration pending",
			"- Files: service.go",
			"- Branch: main (`",
		} {
			if !strings.Contains(s, want) {
				t.Fatalf("NOW.md missing %q on pass %d:\n%s", want, i, s)
			}
		}
		if strings.Contains(s, "- Focus: Old conversation focus") || strings.Contains(s, "no open handoff") {
			t.Fatalf("stale focus/label leaked into handoff NOW.md:\n%s", s)
		}
	}

	// Clearing restores derived conversation focus.
	if err := memory.ClearHandoff(cosDir); err != nil {
		t.Fatal(err)
	}
	if _, err := UpdateNow(ctx, db, repo); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(filepath.Join(repo, ".cos", "wiki", "NOW.md"))
	if !strings.Contains(string(b), "- Focus: Old conversation focus") || strings.Contains(string(b), "billing webhook idempotency") {
		t.Fatalf("cleared handoff still present or derived focus missing:\n%s", string(b))
	}
}
