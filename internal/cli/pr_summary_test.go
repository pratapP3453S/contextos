package cli

import (
	"bytes"
	"context"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/pratapP3453S/contextos/internal/store"
)

func TestRunPrSummary(t *testing.T) {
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

	writeRepoFile(t, repo, "auth.go", "package main\nfunc Check() bool { return true }\n")
	writeRepoFile(t, repo, "auth_test.go", "package main\nimport \"testing\"\nfunc TestCheck(t *testing.T) { Check() }\n")
	runGit("init")
	runGit("config", "user.email", "test@example.com")
	runGit("config", "user.name", "Test")
	runGit("add", "auth.go", "auth_test.go")
	runGit("commit", "-m", "init")

	ctx := context.Background()
	if err := initRepo(ctx, repo); err != nil {
		t.Fatal(err)
	}
	if err := runSync(ctx, repo, false); err != nil {
		t.Fatal(err)
	}
	db, err := openDB(repo)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = db.UpsertMemoryNote(ctx, store.MemoryNote{
		ID: "pr-avoid-1", NoteKind: "rejected", Title: "Do not disable signature check",
		Body: "Broke token validation.", FilePath: ".cos/memory/decisions/avoid-sig.md",
		TargetPath: "auth.go", Source: "test", Status: "active",
	})
	db.Close()

	// Modify auth.go without updating auth_test.go.
	writeRepoFile(t, repo, "auth.go", "package main\nfunc Check() bool { return false }\n")

	var buf bytes.Buffer
	rep, err := RunPrSummary(ctx, repo, "", false, false, &buf)
	if err != nil {
		t.Fatal(err)
	}
	if rep.Risk != "HIGH" {
		t.Fatalf("expected HIGH risk due to [AVOID], got %s", rep.Risk)
	}
	out := buf.String()
	for _, want := range []string{"## Summary", "## Risk & Impact", "Do not disable signature check", "## Test Plan", "auth_test.go"} {
		if !strings.Contains(out, want) {
			t.Fatalf("missing %q in PR summary:\n%s", want, out)
		}
	}
}
