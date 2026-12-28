package mcpserver

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/pratapP3453S/contextos/internal/store"
)

func TestMCPSessionEndUpdatesNowLocally(t *testing.T) {
	repo := newTestRepo(t)
	ctx := context.Background()

	// Seed a prior handoff turn in DB before server opens it.
	db, err := store.Open(filepath.Join(repo, ".cos", "index.db"))
	if err != nil {
		t.Fatal(err)
	}
	convID, err := db.CreateConversation(ctx, store.Conversation{Title: "MCP handoff session"})
	if err != nil {
		db.Close()
		t.Fatal(err)
	}
	if _, err := db.SaveTurnWithIDs(ctx, store.SaveTurnInput{
		ConversationID: convID, UserContent: "Migrate webhook queue to Redis streams",
		AssistantContent: "Outlined migration steps.", AssistantStatus: "done",
	}); err != nil {
		db.Close()
		t.Fatal(err)
	}
	db.Close()

	// Path 1: session cleanup with warm DB handle (e.db != nil).
	srv, cleanup, err := NewServer(repo)
	if err != nil {
		t.Fatalf("NewServer: %v", err)
	}
	serverTransport, clientTransport := mcp.NewInMemoryTransports()
	serverSession, err := srv.Connect(ctx, serverTransport, nil)
	if err != nil {
		t.Fatalf("server connect: %v", err)
	}
	defer serverSession.Close()
	client := mcp.NewClient(&mcp.Implementation{Name: "test-client", Version: "1.0.0"}, nil)
	session, err := client.Connect(ctx, clientTransport, nil)
	if err != nil {
		t.Fatalf("client connect: %v", err)
	}
	defer session.Close()

	res := callTool(t, session, "cos_status", map[string]any{})
	if res.IsError {
		t.Fatalf("cos_status failed: %s", resultText(res))
	}
	if err := cleanup(); err != nil {
		t.Fatalf("cleanup with warm DB: %v", err)
	}

	nowB, err := os.ReadFile(filepath.Join(repo, ".cos", "wiki", "NOW.md"))
	if err != nil {
		t.Fatalf("cleanup did not write NOW.md: %v", err)
	}
	now := string(nowB)
	if !strings.Contains(now, "<!-- cos:now:start -->") ||
		!strings.Contains(now, "Migrate webhook queue to Redis streams") ||
		!strings.Contains(now, "- Next:") {
		t.Fatalf("NOW.md missing session handoff content after MCP cleanup:\n%s", now)
	}

	// Path 2: cleanup without warm DB handle (e.db == nil) is still safe & idempotent.
	_, cleanupCold, err := NewServer(repo)
	if err != nil {
		t.Fatal(err)
	}
	if err := cleanupCold(); err != nil {
		t.Fatalf("cold cleanup: %v", err)
	}
	nowB2, _ := os.ReadFile(filepath.Join(repo, ".cos", "wiki", "NOW.md"))
	if string(nowB2) != now {
		t.Fatalf("cold cleanup non-idempotently rewrote NOW.md:\n%s", string(nowB2))
	}
}
