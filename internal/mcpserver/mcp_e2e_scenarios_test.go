package mcpserver

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/pratapP3453S/contextos/internal/wiki"
)

func TestRealDevScenariosAndEdgeCases(t *testing.T) {
	// --- Scenario 1: Fresh repo -> Dev #1 builds full context ---
	repoA := newTestRepo(t)
	s1 := connectTestServer(t, repoA)

	res := callTool(t, s1, "cos_save_wiki_page", map[string]any{
		"page":    "architecture.md",
		"content": "# Architecture\n\nAuth service depends on types.User.",
	})
	if res.IsError {
		t.Fatalf("save architecture.md: %s", resultText(res))
	}
	res = callTool(t, s1, "cos_save_wiki_page", map[string]any{
		"page":    "conventions.md",
		"content": "# Conventions\n\nReturn explicit errors; keep functions small.",
	})
	if res.IsError {
		t.Fatalf("save conventions.md: %s", resultText(res))
	}
	if pk, ok := wiki.LoadKnowledge(repoA); ok {
		for _, m := range pk.Modules {
			sw := callTool(t, s1, "cos_save_wiki_summary", map[string]any{
				"module":  m.Name,
				"summary": "Handles " + m.Name + " domain logic and contracts.",
			})
			if sw.IsError {
				t.Fatalf("save summary %s: %s", m.Name, resultText(sw))
			}
		}
	}
	res = callTool(t, s1, "cos_save_decision", map[string]any{
		"title":       "Use short-lived JWT tokens",
		"body":        "15-minute access tokens keep API stateless and revoke safely.",
		"target_path": "service.go",
	})
	if res.IsError {
		t.Fatalf("save decision: %s", resultText(res))
	}
	res = callTool(t, s1, "cos_handoff", map[string]any{
		"focus":    "Add refresh token rotation",
		"next":     "Implement RotateToken in service.go",
		"blockers": "Waiting on Redis TTL decision",
		"files":    []string{"service.go"},
	})
	if res.IsError {
		t.Fatalf("save handoff: %s", resultText(res))
	}

	// --- Scenario 2: Brand-new AI (Session 2, zero chat history) takes over ---
	s2 := connectTestServer(t, repoA)
	ctx2 := resultText(callTool(t, s2, "cos_context", map[string]any{
		"query":  "refresh token rotation in service.go",
		"budget": 2000,
	}))
	for _, want := range []string{
		"Add refresh token rotation",
		"Implement RotateToken in service.go",
		"Waiting on Redis TTL decision",
		"architecture.md",
		"conventions.md",
		"service.go",
		"short-lived JWT tokens",
	} {
		if !strings.Contains(ctx2, want) {
			t.Errorf("Session 2 briefing missing %q:\n%s", want, ctx2)
		}
	}
	// Default include_code=false must NOT leak full function body implementation.
	if strings.Contains(ctx2, "return u.Name") {
		t.Errorf("cos_context leaked raw code body when include_code=false:\n%s", ctx2)
	}
	// Both prompts should say already up to date (0 AI tokens).
	if got := strings.ToLower(getPromptText(t, s2, "cos_bootstrap")); !strings.Contains(got, "already up to date") {
		t.Errorf("Session 2 cos_bootstrap should be up to date, got: %s", got)
	}
	if got := strings.ToLower(getPromptText(t, s2, "cos_sync_wiki")); !strings.Contains(got, "already up to date") {
		t.Errorf("Session 2 cos_sync_wiki should be up to date, got: %s", got)
	}

	// --- Scenario 3: Dev #2 fresh clone (git-ignored index.db & .state.json removed!) ---
	cosDir := filepath.Join(repoA, ".cos")
	for _, localOnly := range []string{
		filepath.Join(cosDir, "index.db"),
		filepath.Join(cosDir, "index.db-wal"),
		filepath.Join(cosDir, "index.db-shm"),
		filepath.Join(cosDir, "wiki", "summaries", ".state.json"),
	} {
		_ = os.Remove(localOnly)
	}
	// Re-create empty index.db (equivalent to fresh `cos init` / `cos sync` on clone).
	initTestRepo(t, repoA)
	s3 := connectTestServer(t, repoA)
	status3 := resultText(callTool(t, s3, "cos_status", map[string]any{}))
	if !strings.Contains(status3, "wiki_stale_modules: 0 (up to date)") {
		t.Errorf("Dev #2 fresh clone should hydrate shared summaries at 0 tokens, got:\n%s", status3)
	}
	if !strings.Contains(status3, "wiki_bootstrap: complete") {
		t.Errorf("Dev #2 fresh clone should detect committed architecture.md (no redundant bootstrap!), got:\n%s", status3)
	}

	// --- Scenario 4: Deleting a file removes ghost symbols from search ---
	writeTestFile(t, repoA, "temp_helper.go", "package main\n\nfunc GhostHelperXYZ() string { return \"boo\" }\n")
	if !strings.Contains(resultText(callTool(t, s3, "cos_search", map[string]any{"query": "GhostHelperXYZ"})), "GhostHelperXYZ") {
		t.Fatalf("expected GhostHelperXYZ to be indexed")
	}
	if err := os.Remove(filepath.Join(repoA, "temp_helper.go")); err != nil {
		t.Fatal(err)
	}
	searchAfterDel := resultText(callTool(t, s3, "cos_search", map[string]any{"query": "GhostHelperXYZ"}))
	if strings.Contains(searchAfterDel, "temp_helper.go") {
		t.Errorf("deleted file leaked into cos_search results:\n%s", searchAfterDel)
	}

	// --- Scenario 5: Auto-detect global mode switches cleanly between Repo A, Repo B, and empty dir ---
	repoB := t.TempDir()
	writeTestFile(t, repoB, "billing.go", "package billing\n\nfunc ChargeInvoice() bool { return true }\n")
	initTestRepo(t, repoB)

	emptyDir := t.TempDir()
	origWD, _ := os.Getwd()
	t.Cleanup(func() { _ = os.Chdir(origWD) })

	if err := os.Chdir(emptyDir); err != nil {
		t.Fatal(err)
	}
	auto := connectTestServer(t, "")
	if res := callTool(t, auto, "cos_status", map[string]any{}); !res.IsError {
		t.Fatalf("expected error in empty dir, got: %s", resultText(res))
	}
	if _, err := os.Stat(filepath.Join(emptyDir, ".cos")); err == nil {
		t.Fatalf("auto-detect created stray .cos/ directory in empty dir")
	}

	if err := os.Chdir(repoA); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(resultText(callTool(t, auto, "cos_search", map[string]any{"query": "GetUserID"})), "GetUserID") {
		t.Fatalf("auto-detect failed to find GetUserID in repoA")
	}

	if err := os.Chdir(repoB); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(resultText(callTool(t, auto, "cos_search", map[string]any{"query": "ChargeInvoice"})), "ChargeInvoice") {
		t.Fatalf("auto-detect failed to switch to repoB")
	}
	leakCheck := resultText(callTool(t, auto, "cos_search", map[string]any{"query": "GetUserID"}))
	if strings.Contains(leakCheck, "service.go") {
		t.Errorf("repoA symbol leaked into repoB after workspace switch:\n%s", leakCheck)
	}

	// --- Scenario 6: Clear handoff removes it from next session & traversal rejected ---
	if res := callTool(t, s3, "cos_handoff", map[string]any{"clear": true}); res.IsError {
		t.Fatalf("clear handoff failed: %s", resultText(res))
	}
	s4 := connectTestServer(t, repoA)
	ctx4 := resultText(callTool(t, s4, "cos_context", map[string]any{"query": "service.go", "budget": 1500}))
	if strings.Contains(ctx4, "Add refresh token rotation") {
		t.Errorf("cleared handoff leaked into Session 4:\n%s", ctx4)
	}
	for _, bad := range []string{"../config.toml", "../../etc/passwd"} {
		if res := callTool(t, s4, "cos_wiki", map[string]any{"page": bad}); !res.IsError {
			t.Errorf("cos_wiki allowed path traversal: %q", bad)
		}
	}
}
