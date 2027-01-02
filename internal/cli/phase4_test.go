package cli

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPhase4AskDryRunAndMock(t *testing.T) {
	repo := t.TempDir()
	writeRepoFile(t, repo, "service.go", "package main\n\n// ValidateToken checks a token.\nfunc ValidateToken(t string) bool {\n\treturn t != \"\"\n}\n")

	ctx := context.Background()
	if err := initRepo(ctx, repo); err != nil {
		t.Fatal(err)
	}
	if err := runSync(ctx, repo, false); err != nil {
		t.Fatal(err)
	}

	var out bytes.Buffer
	dry, err := RunAsk(ctx, AskOptions{Repo: repo, Query: "how does ValidateToken work", DryRun: true, Out: &out})
	if err != nil {
		t.Fatalf("dry-run: %v", err)
	}
	if dry.Prompt == "" || !strings.Contains(dry.Prompt, "ValidateToken") {
		t.Fatalf("dry-run prompt missing symbol: %q", dry.Prompt)
	}
	if dry.UsedTokens > dry.Budget {
		t.Fatalf("used %d > budget %d", dry.UsedTokens, dry.Budget)
	}
	if !strings.Contains(out.String(), "Context:") || !strings.Contains(out.String(), "budget") {
		t.Fatalf("stats line missing: %s", out.String())
	}

	// Dry-run must not write conversations.
	db, err := openDB(repo)
	if err != nil {
		t.Fatal(err)
	}
	convs, _ := db.ListConversations(ctx, 10)
	db.Close()
	if len(convs) != 0 {
		t.Fatalf("dry-run wrote %d conversations", len(convs))
	}

	// Mock provider turn.
	out.Reset()
	res, err := RunAsk(ctx, AskOptions{Repo: repo, Query: "how does ValidateToken work", Provider: "mock", Model: "mock", JSON: true, Out: &out})
	if err != nil {
		t.Fatalf("mock ask: %v", err)
	}
	if res.ConversationID == "" || res.Answer == "" {
		t.Fatalf("bad result: %+v", res)
	}

	// Continue the same conversation.
	res2, err := RunAsk(ctx, AskOptions{Repo: repo, Query: "and what does it return", Provider: "mock", Model: "mock", Continue: true, JSON: true, Out: &out})
	if err != nil {
		t.Fatalf("continue ask: %v", err)
	}
	if res2.ConversationID != res.ConversationID {
		t.Fatalf("continue created new conversation: %s vs %s", res2.ConversationID, res.ConversationID)
	}

	// History list.
	var hist bytes.Buffer
	if err := RunHistory(ctx, repo, "", "", strings.NewReader(""), &hist); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(hist.String(), res.ConversationID) {
		t.Fatalf("history missing conversation: %s", hist.String())
	}

	// History search.
	hist.Reset()
	if err := RunHistory(ctx, repo, "ValidateToken", "", strings.NewReader(""), &hist); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(hist.String(), res.ConversationID) {
		t.Fatalf("search missing hit: %s", hist.String())
	}

	// Delete: default N keeps it; then y deletes it.
	hist.Reset()
	if err := RunHistory(ctx, repo, "", res.ConversationID, strings.NewReader("\n"), &hist); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(hist.String(), "Cancelled") {
		t.Fatalf("expected cancel: %s", hist.String())
	}
	hist.Reset()
	if err := RunHistory(ctx, repo, "", res.ConversationID, strings.NewReader("y\n"), &hist); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(hist.String(), "Deleted") {
		t.Fatalf("expected delete: %s", hist.String())
	}

	// Ensure no conversation rows remain.
	db, _ = openDB(repo)
	defer db.Close()
	convs, _ = db.ListConversations(ctx, 10)
	if len(convs) != 0 {
		t.Fatalf("conversations remain: %d", len(convs))
	}
	_ = os.Remove(filepath.Join(repo, "nothing"))
}
