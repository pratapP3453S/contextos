package cli

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/pratapP3453S/contextos/internal/config"
	"github.com/pratapP3453S/contextos/internal/parser"
	"github.com/pratapP3453S/contextos/internal/store"
	"github.com/pratapP3453S/contextos/internal/wiki"
)

func TestAskWithBriefingPersistsAndReusesConversation(t *testing.T) {
	repo := t.TempDir()
	ctx := context.Background()
	write := func(rel, content string) {
		p := filepath.Join(repo, filepath.FromSlash(rel))
		_ = os.MkdirAll(filepath.Dir(p), 0o755)
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("auth/token.go", "package auth\n\n// ValidateToken checks a token.\nfunc ValidateToken(tok string) bool {\n\treturn tok != \"\"\n}\n")
	write("auth/session.go", "package auth\n\nfunc NewSession(tok string) bool {\n\treturn ValidateToken(tok)\n}\n")

	dbPath := filepath.Join(repo, ".cos", "index.db")
	db, err := store.Open(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	branchID, err := db.UpsertBranch(ctx, "main", "UNBORN", true)
	if err != nil {
		db.Close()
		t.Fatal(err)
	}
	if _, err := parser.SyncRepo(ctx, db, repo, branchID, config.Default()); err != nil {
		db.Close()
		t.Fatal(err)
	}
	if _, err := db.ResolveEdges(ctx, branchID); err != nil {
		db.Close()
		t.Fatal(err)
	}
	if _, err := wiki.SyncWiki(ctx, db, repo, branchID); err != nil {
		db.Close()
		t.Fatal(err)
	}
	write(".cos/wiki/NOW.md", "# Now\n\n- E2E_GOAL_MARKER: adding refresh tokens to auth\n")
	db.Close()

	var out bytes.Buffer
	res, err := RunAsk(ctx, AskOptions{
		Repo: repo, Query: "how does ValidateToken work", Provider: "mock", Model: "mock",
		JSON: true, Out: &out,
	})
	if err != nil {
		t.Fatalf("mock ask: %v\n%s", err, out.String())
	}
	if !strings.Contains(res.Prompt, "## Project Briefing") || !strings.Contains(res.Prompt, "E2E_GOAL_MARKER") {
		t.Fatalf("compiled prompt missing briefing:\n%s", res.Prompt)
	}

	// Verify briefing rows persisted without violating memory_id foreign keys.
	db, err = openDB(repo)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var n int
	err = db.SQL.QueryRow(`SELECT COUNT(*) FROM message_context_items WHERE item_kind = 'briefing'`).Scan(&n)
	if err != nil {
		t.Fatalf("query briefing context items: %v", err)
	}
	if n < 1 {
		t.Fatalf("expected briefing items saved to message_context_items, got %d", n)
	}

	// Second turn in the same conversation still gets a briefing and succeeds.
	res2, err := RunAsk(ctx, AskOptions{
		Repo: repo, Query: "and where is it called", Provider: "mock", Model: "mock",
		Continue: true, ConversationID: res.ConversationID, JSON: true, Out: &out,
	})
	if err != nil {
		t.Fatalf("continued ask: %v", err)
	}
	if !strings.Contains(res2.Prompt, "## Project Briefing") {
		t.Fatalf("continued turn missing briefing")
	}
}
