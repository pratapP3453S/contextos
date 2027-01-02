package mcpserver

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/pratapP3453S/contextos/internal/store"
	"github.com/pratapP3453S/contextos/internal/wiki"
)

func TestWebChatsToolAndPrompt(t *testing.T) {
	repo := t.TempDir()
	initTestRepo(t, repo)
	session := connectTestServer(t, repo)

	// Empty state reports cleanly.
	empty := resultText(callTool(t, session, "cos_web_chats", map[string]any{}))
	if !strings.Contains(empty, "No saved web AI extension chats") {
		t.Fatalf("expected empty message, got:\n%s", empty)
	}

	// Seed one CLI row (must be excluded) and one ChatGPT web row.
	db, err := store.Open(repo + "/.cos/index.db")
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	now := time.Now().UnixMilli()
	_ = db.SaveConversationState(ctx, store.ConversationState{
		ConversationID: "01JQCLI", Source: "cli", Topic: "CLI only topic", ActiveFiles: []string{"cli.go"}, UpdatedAt: now,
	})
	_ = db.SaveConversationState(ctx, store.ConversationState{
		ConversationID: "web:chatgpt.com:/c/notif-1",
		Source:         "bridge",
		Topic:          "FabLab notifications trigger flow",
		ActiveFiles:    []string{"apps/notifications/producer.ts"},
		ActiveSymbols:  []string{"NotificationProducer.enqueue"},
		UpdatedAt:      now,
	})
	db.Close()

	// List shows web chat only, NOT cli chat.
	list := resultText(callTool(t, session, "cos_web_chats", map[string]any{}))
	if !strings.Contains(list, "web:chatgpt") || !strings.Contains(list, "FabLab notifications") || !strings.Contains(list, "web:chatgpt.com:/c/notif-1") {
		t.Fatalf("list missing web chat:\n%s", list)
	}
	if strings.Contains(list, "CLI only topic") {
		t.Fatalf("list should not include CLI chat:\n%s", list)
	}

	// Load specific chat by session_id returns its working set.
	detail := resultText(callTool(t, session, "cos_web_chats", map[string]any{"session_id": "web:chatgpt.com:/c/notif-1"}))
	if !strings.Contains(detail, "apps/notifications/producer.ts") || !strings.Contains(detail, "NotificationProducer.enqueue") {
		t.Fatalf("detail missing active files/symbols:\n%s", detail)
	}

	// Prompt guides host AI cleanly.
	p := getPromptText(t, session, "cos_resume_web")
	if !strings.Contains(p, "cos_web_chats") {
		t.Fatalf("unexpected cos_resume_web prompt:\n%s", p)
	}
	pw := getPromptText(t, session, "cos-web")
	if !strings.Contains(pw, "cos_web_chats") {
		t.Fatalf("unexpected cos-web prompt:\n%s", pw)
	}
	pc := getPromptText(t, session, "cos")
	if !strings.Contains(pc, "ContextOS status on branch") || !strings.Contains(pc, "cos_context") || !strings.Contains(pc, "silently") {
		t.Fatalf("unexpected cos prompt:\n%s", pc)
	}
	po := getPromptText(t, session, "cos-orchestrator")
	if !strings.Contains(po, "orchestrator mode=") || !strings.Contains(po, "Effort AUTO") {
		t.Fatalf("unexpected cos-orchestrator prompt:\n%s", po)
	}
	if init := session.InitializeResult(); init == nil || !strings.Contains(init.Instructions, "Treat .cos/ like .git/") {
		t.Fatalf("Instructions missing silent .cos rule: %+v", init)
	}

	refs := moduleRefs([]wiki.ModuleKnowledge{
		{Name: "apps/dms", Slug: "apps-dms"},
		{Name: "plain"},
	})
	if len(refs) != 2 || refs[0] != "apps/dms (`modules/apps-dms.md`)" || refs[1] != "plain" {
		t.Fatalf("unexpected moduleRefs: %#v", refs)
	}
}
