package mcpserver

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/pratapP3453S/contextos/internal/memory"
)

func connectHandoffSession(t *testing.T, repo string) (*mcp.ClientSession, func()) {
	t.Helper()
	srv, cleanup, err := NewServer(repo)
	if err != nil {
		t.Fatalf("NewServer: %v", err)
	}
	srvTr, cliTr := mcp.NewInMemoryTransports()
	ctx := context.Background()
	srvSess, err := srv.Connect(ctx, srvTr, nil)
	if err != nil {
		t.Fatalf("server connect: %v", err)
	}
	cli := mcp.NewClient(&mcp.Implementation{Name: "handoff-test", Version: "1.0.0"}, nil)
	sess, err := cli.Connect(ctx, cliTr, nil)
	if err != nil {
		t.Fatalf("client connect: %v", err)
	}
	done := func() {
		_ = sess.Close()
		_ = srvSess.Close()
		_ = cleanup()
	}
	return sess, done
}

func TestMCPHandoffSurvivesSessionRestartIntoBriefing(t *testing.T) {
	repo := newTestRepo(t)

	// Session 1: write handoff.
	sess1, end1 := connectHandoffSession(t, repo)
	if init := sess1.InitializeResult(); init == nil || !strings.Contains(init.Instructions, "cos_handoff") {
		t.Fatalf("Instructions missing cos_handoff mention: %+v", init)
	}
	res := callTool(t, sess1, "cos_handoff", map[string]any{
		"focus":    "HANDOFF_FOCUS_SENTINEL migrate billing webhooks",
		"next":     "HANDOFF_NEXT_SENTINEL wire Redis consumer group",
		"blockers": "HANDOFF_BLOCKER_SENTINEL staging TLS cert expired",
		"summary":  "Producer published to stream; consumer ack logic half done",
		"files":    []string{"service.go", "types/types.go"},
	})
	if res.IsError {
		t.Fatalf("cos_handoff failed: %s", resultText(res))
	}
	// Invalid handoff calls fail cleanly and keep the saved handoff.
	if bad := callTool(t, sess1, "cos_handoff", map[string]any{}); !bad.IsError {
		t.Fatal("expected error for empty cos_handoff")
	}
	if bad := callTool(t, sess1, "cos_handoff", map[string]any{"focus": "x", "files": []string{"../escape.go"}}); !bad.IsError {
		t.Fatal("expected error for traversal file in cos_handoff")
	}
	end1() // includes server cleanup() -> wiki.UpdateNow

	// Session 2 (fresh MCP server, fresh client): handoff must appear in Project Briefing.
	sess2, end2 := connectHandoffSession(t, repo)
	defer end2()

	out := resultText(callTool(t, sess2, "cos_context", map[string]any{
		"query": "what should I work on", "budget": 2000,
	}))
	for _, want := range []string{
		"## Project Briefing",
		"HANDOFF_FOCUS_SENTINEL migrate billing webhooks",
		"HANDOFF_NEXT_SENTINEL wire Redis consumer group",
		"HANDOFF_BLOCKER_SENTINEL staging TLS cert expired",
		"Producer published to stream; consumer ack logic half done",
		"service.go",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("fresh session cos_context missing %q:\n%s", want, out)
		}
	}
	used, budget := parseUsedAndBudget(t, out)
	if used <= 0 || used > budget || budget != 2000 {
		t.Fatalf("budget accounting broken after handoff: used=%d budget=%d", used, budget)
	}

	// Clear handoff: disappears from NOW.md and subsequent briefings.
	clr := callTool(t, sess2, "cos_handoff", map[string]any{"clear": true})
	if clr.IsError {
		t.Fatalf("cos_handoff clear failed: %s", resultText(clr))
	}
	if memory.LoadHandoff(filepath.Join(repo, ".cos")) != nil {
		t.Fatal("handoff file still present after clear")
	}
	nowB, err := os.ReadFile(filepath.Join(repo, ".cos", "wiki", "NOW.md"))
	if err != nil || strings.Contains(string(nowB), "HANDOFF_FOCUS_SENTINEL") {
		t.Fatalf("NOW.md still contains cleared handoff (err=%v):\n%s", err, string(nowB))
	}
	outAfter := resultText(callTool(t, sess2, "cos_context", map[string]any{
		"query": "what should I work on", "budget": 2000,
	}))
	if strings.Contains(outAfter, "HANDOFF_FOCUS_SENTINEL") {
		t.Fatalf("cleared handoff still in cos_context briefing:\n%s", outAfter)
	}
}
