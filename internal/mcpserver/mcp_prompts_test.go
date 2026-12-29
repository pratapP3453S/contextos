package mcpserver

import (
	"context"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/pratapP3453S/contextos/internal/wiki"
)

func getPromptText(t *testing.T, session *mcp.ClientSession, name string) string {
	t.Helper()
	res, err := session.GetPrompt(context.Background(), &mcp.GetPromptParams{Name: name})
	if err != nil {
		t.Fatalf("GetPrompt %s: %v", name, err)
	}
	var sb strings.Builder
	for _, m := range res.Messages {
		if tc, ok := m.Content.(*mcp.TextContent); ok {
			sb.WriteString(tc.Text)
		}
	}
	return sb.String()
}

func TestMCPPromptsAndPacedWikiHint(t *testing.T) {
	repo := newTestRepo(t)
	session := connectTestServer(t, repo)

	lp, err := session.ListPrompts(context.Background(), &mcp.ListPromptsParams{})
	if err != nil {
		t.Fatalf("ListPrompts: %v", err)
	}
	got := map[string]bool{}
	for _, p := range lp.Prompts {
		got[p.Name] = true
	}
	for _, want := range []string{"cos_bootstrap", "cos_sync_wiki", "cos_handoff"} {
		if !got[want] {
			t.Fatalf("missing MCP prompt %q (got %v)", want, got)
		}
	}

	// Before bootstrap: cos_bootstrap guides paced setup, and cos_context nudges once (not every call).
	bootBefore := getPromptText(t, session, "cos_bootstrap")
	if !strings.Contains(bootBefore, "architecture.md") {
		t.Fatalf("expected bootstrap instructions, got:\n%s", bootBefore)
	}
	ctx1 := resultText(callTool(t, session, "cos_context", map[string]any{"query": "GetUserID", "budget": 1200}))
	if !strings.Contains(ctx1, "wiki_hint:") {
		t.Fatalf("expected first cos_context to include wiki_hint:\n%s", ctx1)
	}
	ctx2 := resultText(callTool(t, session, "cos_context", map[string]any{"query": "GetUserID", "budget": 1200}))
	if strings.Contains(ctx2, "wiki_hint:") {
		t.Fatalf("expected second cos_context within cooldown to suppress wiki_hint:\n%s", ctx2)
	}

	// Complete bootstrap + summarize every module.
	res := callTool(t, session, "cos_save_wiki_page", map[string]any{
		"page":    "architecture.md",
		"content": "# Architecture\n\nSimple Go service.",
	})
	if res.IsError {
		t.Fatalf("save architecture.md: %s", resultText(res))
	}
	if pk, ok := wiki.LoadKnowledge(repo); ok {
		for _, m := range pk.Modules {
			sw := callTool(t, session, "cos_save_wiki_summary", map[string]any{
				"module":  m.Name,
				"summary": "Core module summary for " + m.Name,
			})
			if sw.IsError {
				t.Fatalf("save summary %s: %s", m.Name, resultText(sw))
			}
		}
	}

	// After everything is current: prompts report up-to-date (0 tokens needed).
	bootAfter := getPromptText(t, session, "cos_bootstrap")
	if !strings.Contains(strings.ToLower(bootAfter), "already up to date") {
		t.Fatalf("expected cos_bootstrap already up to date, got:\n%s", bootAfter)
	}
	syncAfter := getPromptText(t, session, "cos_sync_wiki")
	if !strings.Contains(strings.ToLower(syncAfter), "already up to date") {
		t.Fatalf("expected cos_sync_wiki already up to date, got:\n%s", syncAfter)
	}
	status := resultText(callTool(t, session, "cos_status", map[string]any{}))
	if !strings.Contains(status, "wiki_stale_modules: 0 (up to date)") {
		t.Fatalf("expected status to show 0 stale modules, got:\n%s", status)
	}
	handoff := getPromptText(t, session, "cos_handoff")
	if !strings.Contains(handoff, "cos_handoff") {
		t.Fatalf("expected cos_handoff guidance, got:\n%s", handoff)
	}

	// Body-only edit (no structural/symbol/import change): stays silent (0 AI tokens).
	writeTestFile(t, repo, "service.go", "package main\n\nimport \"demo/types\"\n\n// GetUserID returns the user id.\nfunc GetUserID(u types.User) string {\n\tif u.Name == \"\" {\n\t\treturn \"anon\"\n\t}\n\treturn u.Name\n}\n")
	ctxBody := resultText(callTool(t, session, "cos_context", map[string]any{"query": "GetUserID", "budget": 1200}))
	if strings.Contains(ctxBody, "wiki_hint:") {
		t.Fatalf("expected body-only edit to keep wiki_hint silent:\n%s", ctxBody)
	}
	syncBody := getPromptText(t, session, "cos_sync_wiki")
	if !strings.Contains(strings.ToLower(syncBody), "already up to date") {
		t.Fatalf("expected body-only edit to keep cos_sync_wiki up to date:\n%s", syncBody)
	}

	// Real structural change (new exported symbol): resets cooldown and surfaces immediately.
	writeTestFile(t, repo, "service.go", "package main\n\nimport \"demo/types\"\n\nfunc GetUserID(u types.User) string { return u.Name }\n\nfunc ResetUserSession(u types.User) bool { return u.Name != \"\" }\n")
	ctxStruct := resultText(callTool(t, session, "cos_context", map[string]any{"query": "ResetUserSession", "budget": 1200}))
	if !strings.Contains(ctxStruct, "wiki_hint:") {
		t.Fatalf("expected structural change to trigger wiki_hint immediately:\n%s", ctxStruct)
	}
}
