package mcpserver

import (
	"context"
	"encoding/json"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/pratapP3453S/contextos/internal/config"
	"github.com/pratapP3453S/contextos/internal/parser"
	"github.com/pratapP3453S/contextos/internal/store"
)

// initTestRepo scaffolds .cos and indexes the repo without importing cli.
func initTestRepo(t *testing.T, repo string) {
	t.Helper()
	ctx := context.Background()
	cosDir := filepath.Join(repo, ".cos")
	for _, d := range []string{
		filepath.Join(cosDir, "cache"),
		filepath.Join(cosDir, "memory", "decisions"),
		filepath.Join(cosDir, "memory", "commits"),
	} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := config.WriteDefault(filepath.Join(cosDir, "config.toml")); err != nil {
		t.Fatal(err)
	}
	db, err := store.Open(filepath.Join(cosDir, "index.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	branchID, err := db.UpsertBranch(ctx, "main", "UNBORN", true)
	if err != nil {
		t.Fatal(err)
	}
	branch, err := db.GetCurrentBranch(ctx)
	if err != nil {
		t.Fatal(err)
	}
	_ = branchID
	cfg := config.Default()
	if _, err := parser.SyncRepo(ctx, db, repo, branch.ID, cfg); err != nil {
		t.Fatalf("sync: %v", err)
	}
	if _, err := db.ResolveEdges(ctx, branch.ID); err != nil {
		t.Fatal(err)
	}
}

// newTestRepo creates a small initialized repository.
func newTestRepo(t *testing.T) string {
	t.Helper()
	repo := t.TempDir()
	writeTestFile(t, repo, "types/types.go", "package types\n\ntype User struct {\n\tName string\n}\n")
	writeTestFile(t, repo, "service.go", "package main\n\nimport \"demo/types\"\n\n// GetUserID returns the user id.\nfunc GetUserID(u types.User) string {\n\treturn u.Name\n}\n")
	writeTestFile(t, repo, "service_test.go", "package main\n\nimport \"testing\"\n\nfunc TestGetUserID(t *testing.T) {\n\t_ = GetUserID(types.User{Name: \"a\"})\n}\n")
	initTestRepo(t, repo)
	return repo
}

func writeTestFile(t *testing.T, repo, rel, content string) {
	t.Helper()
	p := filepath.Join(repo, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

// connectTestServer starts an in-memory MCP client/server pair.
func connectTestServer(t *testing.T, repo string) *mcp.ClientSession {
	t.Helper()
	srv, cleanup, err := NewServer(repo)
	if err != nil {
		t.Fatalf("NewServer: %v", err)
	}
	t.Cleanup(func() { _ = cleanup() })
	serverTransport, clientTransport := mcp.NewInMemoryTransports()
	ctx := context.Background()
	serverSession, err := srv.Connect(ctx, serverTransport, nil)
	if err != nil {
		t.Fatalf("server connect: %v", err)
	}
	t.Cleanup(func() { _ = serverSession.Close() })
	client := mcp.NewClient(&mcp.Implementation{Name: "test-client", Version: "1.0.0"}, nil)
	session, err := client.Connect(ctx, clientTransport, nil)
	if err != nil {
		t.Fatalf("client connect: %v", err)
	}
	t.Cleanup(func() { _ = session.Close() })
	return session
}

func callTool(t *testing.T, session *mcp.ClientSession, name string, args map[string]any) *mcp.CallToolResult {
	t.Helper()
	res, err := session.CallTool(context.Background(), &mcp.CallToolParams{Name: name, Arguments: args})
	if err != nil {
		t.Fatalf("CallTool %s: %v", name, err)
	}
	return res
}

func resultText(res *mcp.CallToolResult) string {
	var sb strings.Builder
	for _, c := range res.Content {
		if tc, ok := c.(*mcp.TextContent); ok {
			sb.WriteString(tc.Text)
		}
	}
	return sb.String()
}

func TestMCPServerInitializeAndListTools(t *testing.T) {
	repo := newTestRepo(t)
	session := connectTestServer(t, repo)

	initRes := session.InitializeResult()
	if initRes == nil || strings.TrimSpace(initRes.Instructions) == "" {
		t.Fatalf("Initialize instructions missing: %+v", initRes)
	}
	if !strings.Contains(initRes.Instructions, "cos_context") {
		t.Fatalf("instructions missing tool names: %q", initRes.Instructions)
	}

	lt, err := session.ListTools(context.Background(), &mcp.ListToolsParams{})
	if err != nil {
		t.Fatalf("ListTools: %v", err)
	}
	wantNames := map[string]bool{
		"cos_context": false, "cos_blast_radius": false, "cos_why": false,
		"cos_search": false, "cos_verify_patch": false, "cos_save_decision": false,
		"cos_status": false, "cos_web_chats": false, "cos_wiki": false, "cos_save_wiki_summary": false,
		"cos_save_wiki_page": false, "cos_handoff": false,
	}
	wantReadOnly := map[string]bool{
		"cos_context": true, "cos_blast_radius": true, "cos_why": true,
		"cos_search": true, "cos_verify_patch": true, "cos_save_decision": false,
		"cos_status": true, "cos_web_chats": true, "cos_wiki": true, "cos_save_wiki_summary": false,
		"cos_save_wiki_page": false, "cos_handoff": false,
	}
	if len(lt.Tools) != len(wantNames) {
		t.Fatalf("got %d tools, want %d", len(lt.Tools), len(wantNames))
	}
	for _, tool := range lt.Tools {
		_, ok := wantNames[tool.Name]
		if !ok {
			t.Fatalf("unexpected tool %q", tool.Name)
		}
		wantNames[tool.Name] = true
		if tool.Annotations == nil {
			t.Fatalf("tool %q has no annotations", tool.Name)
		}
		if tool.Annotations.ReadOnlyHint != wantReadOnly[tool.Name] {
			t.Errorf("tool %q ReadOnlyHint = %v, want %v", tool.Name, tool.Annotations.ReadOnlyHint, wantReadOnly[tool.Name])
		}
		if tool.Annotations.DestructiveHint == nil || *tool.Annotations.DestructiveHint {
			t.Errorf("tool %q DestructiveHint should be false", tool.Name)
		}
	}
	for name, seen := range wantNames {
		if !seen {
			t.Errorf("tool %q missing", name)
		}
	}
}

func TestMCPServerTools(t *testing.T) {
	repo := newTestRepo(t)
	session := connectTestServer(t, repo)

	// cos_context
	res := callTool(t, session, "cos_context", map[string]any{"query": "how does GetUserID work", "budget": 2000})
	if res.IsError {
		t.Fatalf("cos_context error: %s", resultText(res))
	}
	text := resultText(res)
	for _, want := range []string{"used_tokens:", "baseline_tokens:", "saved_pct:", "skipped_count:", "GetUserID", "## Task"} {
		if !strings.Contains(text, want) {
			t.Errorf("cos_context output missing %q:\n%s", want, text)
		}
	}

	// cos_blast_radius
	res = callTool(t, session, "cos_blast_radius", map[string]any{"target": "types/types.go"})
	if res.IsError {
		t.Fatalf("cos_blast_radius error: %s", resultText(res))
	}
	text = resultText(res)
	if !strings.Contains(text, "Direct callers (depth 1)") || !strings.Contains(text, "service.go") {
		t.Errorf("cos_blast_radius output missing caller:\n%s", text)
	}
	if !strings.Contains(text, "Related test files") || !strings.Contains(text, "service_test.go") {
		t.Errorf("cos_blast_radius output missing test:\n%s", text)
	}

	// cos_why (works even without commit history)
	res = callTool(t, session, "cos_why", map[string]any{"target": "service.go"})
	if res.IsError {
		t.Fatalf("cos_why error: %s", resultText(res))
	}
	if !strings.Contains(resultText(res), "Why service.go") || !strings.Contains(resultText(res), "Notes and decisions") {
		t.Errorf("cos_why output:\n%s", resultText(res))
	}

	// cos_search
	res = callTool(t, session, "cos_search", map[string]any{"query": "GetUser"})
	if res.IsError {
		t.Fatalf("cos_search error: %s", resultText(res))
	}
	text = resultText(res)
	if !strings.Contains(text, "GetUserID") || !strings.Contains(text, "service.go:") {
		t.Errorf("cos_search output:\n%s", text)
	}

	// cos_save_decision + search finds it.
	res = callTool(t, session, "cos_save_decision", map[string]any{
		"title": "Use JWT for stateless auth", "body": "JWT keeps the API stateless for mobile clients.", "target_path": "service.go",
	})
	if res.IsError {
		t.Fatalf("cos_save_decision error: %s", resultText(res))
	}
	notePath := filepath.Join(repo, ".cos", "memory", "decisions", "use-jwt-for-stateless-auth.md")
	if _, err := os.Stat(notePath); err != nil {
		t.Fatalf("decision file not written: %v", err)
	}
	res = callTool(t, session, "cos_search", map[string]any{"query": "JWT", "scope": "memory"})
	if res.IsError || !strings.Contains(resultText(res), "Use JWT") {
		t.Fatalf("cos_search memory missing decision: err=%v text=%s", res.IsError, resultText(res))
	}

	// Path traversal title is rejected.
	res = callTool(t, session, "cos_save_decision", map[string]any{"title": "../evil", "body": "nope"})
	if !res.IsError {
		t.Fatalf("cos_save_decision accepted traversal title")
	}
	if !strings.Contains(resultText(res), "invalid title") {
		t.Errorf("error text = %q", resultText(res))
	}
	if _, err := os.Stat(filepath.Join(repo, ".cos", "memory", "evil.md")); err == nil {
		t.Fatal("traversal file was created")
	}

	// cos_verify_patch: clean diff.
	writeTestFile(t, repo, "calc.go", "package main\n\nfunc Add(a, b int) int {\n\treturn a + b\n}\n")
	cleanDiff := "--- a/calc.go\n+++ b/calc.go\n@@ -1,5 +1,5 @@\n package main\n \n func Add(a, b int) int {\n-\treturn a + b\n+\treturn a + b + 0\n }\n"
	res = callTool(t, session, "cos_verify_patch", map[string]any{"diff": cleanDiff})
	if res.IsError {
		t.Fatalf("cos_verify_patch clean error: %s", resultText(res))
	}
	if !strings.Contains(resultText(res), "passed: true") {
		t.Errorf("clean diff should pass:\n%s", resultText(res))
	}
	before, _ := os.ReadFile(filepath.Join(repo, "calc.go"))
	brokenDiff := "--- a/calc.go\n+++ b/calc.go\n@@ -1,5 +1,5 @@\n package main\n \n func Add(a, b int) int {\n-\treturn a + b\n+\treturn a + \n }\n"
	res = callTool(t, session, "cos_verify_patch", map[string]any{"diff": brokenDiff})
	if res.IsError {
		t.Fatalf("cos_verify_patch broken returned tool error: %s", resultText(res))
	}
	text = resultText(res)
	if !strings.Contains(text, "passed: false") || !strings.Contains(text, "syntax") {
		t.Errorf("broken diff should fail syntax:\n%s", text)
	}
	after, _ := os.ReadFile(filepath.Join(repo, "calc.go"))
	if string(before) != string(after) {
		t.Fatal("cos_verify_patch wrote to disk")
	}

	// cos://sitemap resource.
	rr, err := session.ReadResource(context.Background(), &mcp.ReadResourceParams{URI: "cos://sitemap"})
	if err != nil {
		t.Fatalf("ReadResource: %v", err)
	}
	if len(rr.Contents) != 1 {
		t.Fatalf("resource contents = %d", len(rr.Contents))
	}
	var sm map[string]any
	if err := json.Unmarshal([]byte(rr.Contents[0].Text), &sm); err != nil {
		t.Fatalf("sitemap not JSON: %v\n%s", err, rr.Contents[0].Text)
	}
	for _, key := range []string{"branch", "head_sha", "frameworks", "dirs", "total_symbols", "total_edges", "adr_count"} {
		if _, ok := sm[key]; !ok {
			t.Errorf("sitemap missing %q: %v", key, sm)
		}
	}
	// cos_status and cos_wiki (plus path traversal rejection).
	stRes := callTool(t, session, "cos_status", map[string]any{})
	if stRes.IsError || !strings.Contains(resultText(stRes), "patterns:") {
		t.Fatalf("cos_status failed: err=%v text=%s", stRes.IsError, resultText(stRes))
	}
	wRes := callTool(t, session, "cos_wiki", map[string]any{})
	if wRes.IsError || !strings.Contains(resultText(wRes), "ContextOS Wiki Router") {
		t.Fatalf("cos_wiki failed: err=%v text=%s", wRes.IsError, resultText(wRes))
	}
	badWiki := callTool(t, session, "cos_wiki", map[string]any{"page": "../config.toml"})
	if !badWiki.IsError {
		t.Fatalf("expected path traversal rejection from cos_wiki")
	}

	// cos_save_wiki_summary + cos_wiki returns the AI summary (and rejects traversal).
	swRes := callTool(t, session, "cos_save_wiki_summary", map[string]any{
		"module":  "types",
		"summary": "Shared domain types including the User struct used by service.go.",
	})
	if swRes.IsError || !strings.Contains(resultText(swRes), ".cos/wiki/summaries/") {
		t.Fatalf("cos_save_wiki_summary failed: err=%v text=%s", swRes.IsError, resultText(swRes))
	}
	modWiki := callTool(t, session, "cos_wiki", map[string]any{"page": "modules/types.md"})
	if modWiki.IsError || !strings.Contains(resultText(modWiki), "Shared domain types") {
		t.Fatalf("cos_wiki modules/types.md missing AI summary: err=%v text=%s", modWiki.IsError, resultText(modWiki))
	}
	badSum := callTool(t, session, "cos_save_wiki_summary", map[string]any{"module": "../evil", "summary": "nope"})
	if !badSum.IsError {
		t.Fatalf("expected traversal rejection from cos_save_wiki_summary")
	}

	// One-time bootstrap notice appears on README before architecture.md is saved, and disappears after.
	if !strings.Contains(resultText(wRes), "One-Time LLM Wiki Bootstrap Needed") {
		t.Fatalf("expected bootstrap notice on initial README.md:\n%s", resultText(wRes))
	}
	pgRes := callTool(t, session, "cos_save_wiki_page", map[string]any{
		"page":    "architecture.md",
		"content": "# Architecture Overview\n\nSimple Go service backed by shared types package.",
	})
	if pgRes.IsError || !strings.Contains(resultText(pgRes), ".cos/wiki/architecture.md") {
		t.Fatalf("cos_save_wiki_page failed: err=%v text=%s", pgRes.IsError, resultText(pgRes))
	}
	wRes2 := callTool(t, session, "cos_wiki", map[string]any{})
	if wRes2.IsError || strings.Contains(resultText(wRes2), "One-Time LLM Wiki Bootstrap Needed") {
		t.Fatalf("expected bootstrap notice cleared after architecture.md saved:\n%s", resultText(wRes2))
	}
	badPg := callTool(t, session, "cos_save_wiki_page", map[string]any{"page": "../evil.md", "content": "nope"})
	if !badPg.IsError {
		t.Fatalf("expected traversal rejection from cos_save_wiki_page")
	}
}

func TestMCPServerUninitialized(t *testing.T) {
	repo := t.TempDir()
	writeTestFile(t, repo, "main.go", "package main\n\nfunc main() {}\n")
	session := connectTestServer(t, repo)
	res := callTool(t, session, "cos_context", map[string]any{"query": "anything"})
	if res == nil || !res.IsError {
		t.Fatalf("expected IsError for uninitialized repo, got %+v", res)
	}
	if !strings.Contains(resultText(res), "cos init") {
		t.Errorf("error should mention cos init: %q", resultText(res))
	}
}

func TestSlugifyDecisionTitle(t *testing.T) {
	good, err := SlugifyDecisionTitle("Use JWT for auth!")
	if err != nil || good != "use-jwt-for-auth" {
		t.Fatalf("slug = %q, err = %v", good, err)
	}
	for _, bad := range []string{"", "../evil", "a/b", `a\b`, "..."} {
		if _, err := SlugifyDecisionTitle(bad); err == nil {
			t.Errorf("SlugifyDecisionTitle(%q) should fail", bad)
		}
	}
}

func pathToFileURI(p string) string {
	slash := filepath.ToSlash(p)
	if runtime.GOOS == "windows" && !strings.HasPrefix(slash, "/") {
		slash = "/" + slash
	}
	return (&url.URL{Scheme: "file", Path: slash}).String()
}

func TestMCPServerAutoDetect(t *testing.T) {
	// Outside any .cos/ repo: server stays passive and reports uninitialized cleanly.
	emptyDir := t.TempDir()
	origWD, _ := os.Getwd()
	if err := os.Chdir(emptyDir); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chdir(origWD) })

	session := connectTestServer(t, "")
	if got := session.InitializeResult().Instructions; got != InstructionsPassive {
		t.Fatalf("expected passive instructions, got %q", got)
	}
	res := callTool(t, session, "cos_status", map[string]any{})
	if res == nil || !res.IsError || !strings.Contains(resultText(res), "cos init") {
		t.Fatalf("expected cos init message outside .cos repo, got %+v", res)
	}

	// Inside an initialized repo (even from a nested subdir): activates automatically via cwd.
	repo := newTestRepo(t)
	nested := filepath.Join(repo, "types")
	if err := os.Chdir(nested); err != nil {
		t.Fatal(err)
	}
	active := connectTestServer(t, "")
	if got := active.InitializeResult().Instructions; got != Instructions {
		t.Fatalf("expected active instructions inside .cos repo, got %q", got)
	}
	res = callTool(t, active, "cos_status", map[string]any{})
	if res.IsError || !strings.Contains(resultText(res), "branch:") {
		t.Fatalf("expected auto-detected cos_status to succeed: err=%v text=%s", res.IsError, resultText(res))
	}

	// Verify Windows/Unix file URI parsing used by the MCP roots fallback.
	if got, ok := fileURIToPath(pathToFileURI(repo)); !ok || filepath.Clean(got) != filepath.Clean(repo) {
		t.Fatalf("fileURIToPath round-trip = (%q, %v), want %q", got, ok, repo)
	}
}
