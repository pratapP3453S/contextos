package cli

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/pratapP3453S/contextos/internal/memory"
	"github.com/pratapP3453S/contextos/internal/wiki"
)

type denyAllTransport struct{ calls *atomic.Int32 }

func (d denyAllTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	d.calls.Add(1)
	return nil, fmt.Errorf("unexpected outbound HTTP request in local PM flow: %s %s", req.Method, req.URL)
}

// blockOutboundAI sets fake API keys (so old eager AI code would attempt calls)
// and routes http.DefaultTransport to a counting error transport.
func blockOutboundAI(t *testing.T) *atomic.Int32 {
	t.Helper()
	for _, k := range []string{"OPENROUTER_API_KEY", "GEMINI_API_KEY", "ANTHROPIC_API_KEY", "OPENAI_API_KEY", "GROQ_API_KEY"} {
		t.Setenv(k, "test-key-that-must-never-be-used")
	}
	calls := &atomic.Int32{}
	old := http.DefaultTransport
	http.DefaultTransport = denyAllTransport{calls: calls}
	t.Cleanup(func() { http.DefaultTransport = old })
	return calls
}

func gitRunNow(t *testing.T, repo string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = repo
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

func setupNowLifecycleRepo(t *testing.T) (string, *atomic.Int32) {
	t.Helper()
	repo := t.TempDir()
	gitRunNow(t, repo, "init", "-b", "main")
	gitRunNow(t, repo, "config", "user.email", "now@example.com")
	gitRunNow(t, repo, "config", "user.name", "Now Test")
	if err := os.WriteFile(filepath.Join(repo, "service.go"), []byte("package main\n\nfunc Run() {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	gitRunNow(t, repo, "add", "service.go")
	gitRunNow(t, repo, "commit", "-m", "chore: initial")

	calls := blockOutboundAI(t)
	var out bytes.Buffer
	if err := initRepoWithOptions(context.Background(), repo, InitOptions{
		Yes: true, In: strings.NewReader(""), Out: &out,
	}); err != nil {
		t.Fatalf("initRepoWithOptions: %v", err)
	}
	// Keep later test commits hermetic: do not let them spawn a globally installed
	// `cos` binary via the newly installed post-commit hook.
	hookB, herr := os.ReadFile(filepath.Join(repo, ".git", "hooks", "post-commit"))
	if herr != nil || !strings.Contains(string(hookB), cosHookStart) {
		t.Fatalf("init --yes did not install post-commit hook: %v\n%s", herr, string(hookB))
	}
	_ = os.Remove(filepath.Join(repo, ".git", "hooks", "post-commit"))
	return repo, calls
}

func TestInitSyncCommitMaintainNowLocallyZeroAI(t *testing.T) {
	repo, calls := setupNowLifecycleRepo(t)
	ctx := context.Background()
	nowPath := filepath.Join(repo, ".cos", "wiki", "NOW.md")

	nowB, err := os.ReadFile(nowPath)
	if err != nil {
		t.Fatalf("NOW.md not created by init: %v", err)
	}
	now := string(nowB)
	for _, want := range []string{"# Now", "<!-- cos:now:start -->", "<!-- cos:now:end -->", "- Branch: main", "- Last commit: chore: initial"} {
		if !strings.Contains(now, want) {
			t.Fatalf("NOW.md after init missing %q:\n%s", want, now)
		}
	}
	// init must NOT have run eager AI wiki bootstrap.
	if !wiki.NeedsBootstrap(repo) {
		t.Fatalf("init unexpectedly bootstrapped AI wiki summaries")
	}
	idxB, _ := os.ReadFile(filepath.Join(repo, ".cos", "wiki", "index.md"))
	if !strings.Contains(string(idxB), "(NOW.md)") {
		t.Fatalf("index.md not linking NOW.md after init:\n%s", string(idxB))
	}
	giB, _ := os.ReadFile(filepath.Join(repo, ".gitignore"))
	if !strings.Contains(string(giB), ".cos/wiki/NOW.md") {
		t.Fatalf(".gitignore missing .cos/wiki/NOW.md:\n%s", string(giB))
	}
	if calls.Load() != 0 {
		t.Fatalf("init made %d outbound HTTP calls, want 0", calls.Load())
	}

	// Sync after code edit: updates NOW.md working tree, still zero AI calls.
	if err := os.WriteFile(filepath.Join(repo, "service.go"), []byte("package main\n\nfunc Run() {}\nfunc Retry() {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := runSync(ctx, repo, false); err != nil {
		t.Fatalf("runSync: %v", err)
	}
	nowB, _ = os.ReadFile(nowPath)
	if !strings.Contains(string(nowB), "service.go") {
		t.Fatalf("NOW.md after sync missing dirty file service.go:\n%s", string(nowB))
	}

	// Commit with NoAI=false explicitly (proves post-commit RunWikiEnrich is gone).
	if err := memory.AddPendingIntent(filepath.Join(repo, ".cos"), "Handle transient webhook retries", []string{"service.go"}, "human"); err != nil {
		t.Fatal(err)
	}
	sha, committed, err := RunSmartCommit(ctx, SmartCommitOptions{
		Repo: repo, Message: "feat: add webhook retries", Intent: "Retry transient webhook failures",
		Yes: true, NoAI: false, In: strings.NewReader(""), Out: io.Discard,
	})
	if err != nil || !committed || sha == "" {
		t.Fatalf("RunSmartCommit: committed=%v sha=%q err=%v", committed, sha, err)
	}
	nowB, _ = os.ReadFile(nowPath)
	now = string(nowB)
	if !strings.Contains(now, "- Last commit: feat: add webhook retries") {
		t.Fatalf("NOW.md after commit missing new last commit subject:\n%s", now)
	}
	if strings.Contains(now, "- Open intents:") || strings.Contains(now, "Handle transient webhook retries") {
		t.Fatalf("NOW.md still lists cleared committed intents:\n%s", now)
	}
	committedFiles := gitRunNow(t, repo, "show", "--name-only", "--format=", "HEAD")
	if strings.Contains(committedFiles, ".cos/wiki/NOW.md") {
		t.Fatalf("RunSmartCommit committed local-only NOW.md:\n%s", committedFiles)
	}
	if calls.Load() != 0 {
		t.Fatalf("sync/commit made %d outbound HTTP calls, want 0", calls.Load())
	}
}

func TestRunAskUpdatesNowLocallyWithoutPostTurnAI(t *testing.T) {
	repo, calls := setupNowLifecycleRepo(t)
	ctx := context.Background()

	var out bytes.Buffer
	_, err := RunAsk(ctx, AskOptions{
		Repo: repo, Query: "Plan rate limiting for public webhook endpoints",
		Provider: "mock", Model: "mock",
		OnChunk: func(string) {}, Out: &out,
	})
	if err != nil {
		t.Fatalf("RunAsk with mock: %v\n%s", err, out.String())
	}

	nowB, err := os.ReadFile(filepath.Join(repo, ".cos", "wiki", "NOW.md"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(nowB), "- Focus: Plan rate limiting for public webhook endpoints") {
		t.Fatalf("NOW.md not updated with latest focus after ask turn:\n%s", string(nowB))
	}

	db, err := openDB(repo)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	notes, _ := db.ListMemoryNotes(ctx, 50)
	for _, n := range notes {
		if n.NoteKind == "wiki_summary" || n.NoteKind == "wiki_page" {
			t.Fatalf("RunAsk eagerly wrote AI wiki note %q (%s)", n.Title, n.NoteKind)
		}
	}
	if calls.Load() != 0 {
		t.Fatalf("RunAsk made %d unexpected HTTP calls, want 0", calls.Load())
	}
}
