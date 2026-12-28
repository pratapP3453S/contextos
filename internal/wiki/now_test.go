package wiki

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/pratapP3453S/contextos/internal/config"
	"github.com/pratapP3453S/contextos/internal/memory"
	"github.com/pratapP3453S/contextos/internal/parser"
	"github.com/pratapP3453S/contextos/internal/store"
)

func gitNow(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

func setupNowRepo(t *testing.T) (string, *store.DB, string) {
	t.Helper()
	repo := t.TempDir()
	gitNow(t, repo, "init", "-b", "main")
	gitNow(t, repo, "config", "user.email", "test@example.com")
	gitNow(t, repo, "config", "user.name", "Test")
	if err := os.WriteFile(filepath.Join(repo, "service.go"), []byte("package main\nfunc Run() {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	gitNow(t, repo, "add", "-A")
	gitNow(t, repo, "commit", "-m", "feat: initial service")

	db, err := store.Open(filepath.Join(repo, ".cos", "index.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	ctx := context.Background()
	branchID, err := db.UpsertBranch(ctx, "main", gitNow(t, repo, "rev-parse", "HEAD"), true)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := parser.SyncRepo(ctx, db, repo, branchID, config.Default()); err != nil {
		t.Fatal(err)
	}
	if _, err := SyncWiki(ctx, db, repo, branchID); err != nil {
		t.Fatal(err)
	}
	return repo, db, branchID
}

func TestUpdateNowLocalStateIdempotenceAndPreservation(t *testing.T) {
	repo, db, _ := setupNowRepo(t)
	ctx := context.Background()

	// Seed a conversation with an older failed turn and a newer successful user focus.
	convID := "conv1"
	if _, err := db.CreateConversation(ctx, store.Conversation{ID: convID, Title: "Auth work"}); err != nil {
		t.Fatal(err)
	}
	_, err := db.SaveTurnWithIDs(ctx, store.SaveTurnInput{
		ConversationID: convID, UserContent: "First try auth",
		AssistantContent: "boom", AssistantStatus: "error", AssistantError: "HTTP 429",
	})
	if err != nil {
		t.Fatal(err)
	}
	_, err = db.SaveTurnWithIDs(ctx, store.SaveTurnInput{
		ConversationID: convID, UserContent: "Refactor webhook retry policy for Stripe",
		AssistantContent: "Done.", AssistantStatus: "done",
	})
	if err != nil {
		t.Fatal(err)
	}
	_ = memory.AddPendingIntent(filepath.Join(repo, ".cos"), "Add exponential backoff to webhook worker", []string{"service.go"}, "human")

	// Dirty user file + dirty .cos/wiki file (wiki noise must be ignored).
	if err := os.WriteFile(filepath.Join(repo, "service.go"), []byte("package main\nfunc Run() {}\nfunc Retry() {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	extraWiki := filepath.Join(repo, ".cos", "wiki", "README.md")
	f, _ := os.OpenFile(extraWiki, os.O_APPEND|os.O_WRONLY, 0o644)
	_, _ = f.WriteString("\n")
	_ = f.Close()

	changed, err := UpdateNow(ctx, db, repo)
	if err != nil || !changed {
		t.Fatalf("first UpdateNow: changed=%v err=%v", changed, err)
	}
	readNow := func() string {
		b, err := os.ReadFile(filepath.Join(repo, ".cos", "wiki", "NOW.md"))
		if err != nil {
			t.Fatalf("read NOW.md: %v", err)
		}
		return string(b)
	}
	txt := readNow()
	for _, want := range []string{
		"# Now", "- Branch: main (`", "- Last commit: feat: initial service",
		"- Focus: Refactor webhook retry policy for Stripe",
		"- Working tree: 1 file(s): service.go",
		"- Open intents: Add exponential backoff to webhook worker",
		"- Next: Add exponential backoff to webhook worker",
		nowStartMarker, nowEndMarker,
	} {
		if !strings.Contains(txt, want) {
			t.Fatalf("NOW.md missing %q:\n%s", want, txt)
		}
	}
	// Older error was resolved by a newer turn -> must NOT be reported as a blocker.
	if strings.Contains(txt, "Blockers:") {
		t.Fatalf("stale error reported as blocker:\n%s", txt)
	}
	// index.md should now advertise NOW.md while keeping module links.
	idxB, err := os.ReadFile(filepath.Join(repo, ".cos", "wiki", "index.md"))
	if err != nil || !strings.Contains(string(idxB), "(NOW.md)") || !strings.Contains(string(idxB), "## Modules") {
		t.Fatalf("index.md missing NOW.md or module links: %v\n%s", err, string(idxB))
	}

	// Idempotent: identical state -> changed=false.
	changed2, err := UpdateNow(ctx, db, repo)
	if err != nil || changed2 {
		t.Fatalf("expected idempotent no-op, got changed=%v err=%v", changed2, err)
	}

	// Human notes outside markers survive updates, and pre-existing markerless NOW.md is preserved.
	manual := strings.Replace(txt, nowEndMarker, nowEndMarker+"\n\n## Team Note\nKEEP_HUMAN_HANDOFF_NOTE\n", 1)
	if err := os.WriteFile(filepath.Join(repo, ".cos", "wiki", "NOW.md"), []byte(manual), 0o644); err != nil {
		t.Fatal(err)
	}
	_ = memory.AddPendingIntent(filepath.Join(repo, ".cos"), "Write migration script", nil, "human")
	if _, err := UpdateNow(ctx, db, repo); err != nil {
		t.Fatal(err)
	}
	after := readNow()
	if !strings.Contains(after, "KEEP_HUMAN_HANDOFF_NOTE") || !strings.Contains(after, "Write migration script") {
		t.Fatalf("human note lost or state not refreshed:\n%s", after)
	}
	if strings.Count(after, nowStartMarker) != 1 || strings.Count(after, "## Team Note") != 1 {
		t.Fatalf("markers or preserved section duplicated:\n%s", after)
	}

	// Markerless human NOW.md on a fresh repo is preserved verbatim and never duplicated.
	nowPath := filepath.Join(repo, ".cos", "wiki", "NOW.md")
	if err := os.WriteFile(nowPath, []byte("# Now\nHAND_WRITTEN_PREEXISTING line\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	_, _ = UpdateNow(ctx, db, repo)
	_, _ = UpdateNow(ctx, db, repo)
	after2 := readNow()
	if strings.Count(after2, "HAND_WRITTEN_PREEXISTING") != 1 || strings.Count(after2, nowStartMarker) != 1 {
		t.Fatalf("markerless human content mishandled:\n%s", after2)
	}

	// Generated block stays compact so Point 1 briefing never crowds or clips it.
	s, e := strings.Index(after2, nowStartMarker), strings.Index(after2, nowEndMarker)
	blockLen := e - s
	if blockLen > 1100 {
		t.Fatalf("NOW.md managed block too large (%d bytes):\n%s", blockLen, after2[s:e])
	}
}

func TestUpdateNowErrorBlockerAndNilDB(t *testing.T) {
	repo, db, _ := setupNowRepo(t)
	ctx := context.Background()

	if _, err := db.CreateConversation(ctx, store.Conversation{ID: "conv-err", Title: "DB migration"}); err != nil {
		t.Fatal(err)
	}
	_, err := db.SaveTurnWithIDs(ctx, store.SaveTurnInput{
		ConversationID: "conv-err", UserContent: "Migrate database schema",
		AssistantContent: "", AssistantStatus: "error", AssistantError: "provider timeout after 30s",
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := UpdateNow(ctx, db, repo); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(filepath.Join(repo, ".cos", "wiki", "NOW.md"))
	s := string(b)
	if !strings.Contains(s, "- Blockers: last AI turn errored") || !strings.Contains(s, "- Next: Retry the failed request") {
		t.Fatalf("error blocker / retry next missing:\n%s", s)
	}

	// Works without passing a DB handle too (self-opens local index.db without losing focus).
	if _, err := UpdateNow(ctx, nil, repo); err != nil {
		t.Fatalf("nil DB UpdateNow failed: %v", err)
	}
	b2, _ := os.ReadFile(filepath.Join(repo, ".cos", "wiki", "NOW.md"))
	if !strings.Contains(string(b2), "- Focus: Migrate database schema") {
		t.Fatalf("nil DB UpdateNow lost DB focus:\n%s", string(b2))
	}
}
