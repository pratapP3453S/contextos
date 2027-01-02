package cli

import (
	"context"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/pratapP3453S/contextos/internal/store"
)

func TestLoadViewHistoryAndMermaidGitGraph(t *testing.T) {
	repo := t.TempDir()
	t.Cleanup(func() {
		_ = filepath.WalkDir(filepath.Join(repo, ".git"), func(p string, d fs.DirEntry, err error) error {
			if err == nil {
				_ = os.Chmod(p, 0o666)
			}
			return nil
		})
	})
	runGit := func(args ...string) {
		cmd := exec.Command("git", args...)
		cmd.Dir = repo
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v failed: %v\n%s", args, err, string(out))
		}
	}

	writeRepoFile(t, repo, "api/handler.go", "package api\nfunc Handle() {}\n")
	runGit("init")
	runGit("config", "user.email", "test@example.com")
	runGit("config", "user.name", "Test")
	runGit("add", "api/handler.go")
	runGit("commit", "-m", "feat: add api handler")

	shaBytes, err := exec.Command("git", "-C", repo, "rev-parse", "HEAD").Output()
	if err != nil {
		t.Fatal(err)
	}
	sha := strings.TrimSpace(string(shaBytes))

	ctx := context.Background()
	if err := initRepo(ctx, repo); err != nil {
		t.Fatal(err)
	}
	db, err := openDB(repo)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	_, _ = db.UpsertMemoryNote(ctx, store.MemoryNote{
		ID:        "ci-1",
		NoteKind:  "commit_intent",
		Title:     "Expose initial API handler",
		Body:      "Wired base endpoint for health checks.",
		FilePath:  ".cos/memory/commits/ci-1.md",
		CommitSHA: sha,
		Source:    "test",
		Status:    "active",
	})

	commits, gg := loadViewHistory(ctx, repo, db, 10)
	if len(commits) != 1 {
		t.Fatalf("expected 1 commit, got %d", len(commits))
	}
	if !strings.Contains(commits[0].Intent, "Expose initial API handler") {
		t.Fatalf("expected commit intent attached, got %q", commits[0].Intent)
	}
	if len(commits[0].Files) != 1 || commits[0].Files[0].Status != "A" || commits[0].Modules[0] != "api" {
		t.Fatalf("unexpected changed files/modules: %+v / %+v", commits[0].Files, commits[0].Modules)
	}
	if !strings.Contains(gg, "gitGraph") || !strings.Contains(gg, commits[0].ShortSHA) {
		t.Fatalf("unexpected mermaid gitGraph:\n%s", gg)
	}
}
