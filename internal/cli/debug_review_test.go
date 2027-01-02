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

func TestExtractTraceFrames(t *testing.T) {
	trace := "panic: boom\n\t/app/internal/auth/jwt.go:42\nFile \"services/api.py\", line 19, in handle\nTypeError at src/app.ts:12:5"
	frames := extractTraceFrames(trace)
	if len(frames) < 3 {
		t.Fatalf("expected at least 3 frames, got %#v", frames)
	}
}

func TestRunDebugAndReview(t *testing.T) {
	repo := t.TempDir()
	writeRepoFile(t, repo, "auth.go", "package main\n\nfunc CheckToken(s string) bool {\n\treturn s != \"\"\n}\n")
	writeRepoFile(t, repo, "handler.go", "package main\n\nfunc Handle() bool {\n\treturn CheckToken(\"ok\")\n}\n")

	ctx := context.Background()
	if err := initRepo(ctx, repo); err != nil {
		t.Fatal(err)
	}
	if err := runSync(ctx, repo, false); err != nil {
		t.Fatal(err)
	}

	// Seed an [AVOID] rejected note on auth.go.
	db, err := openDB(repo)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = db.UpsertMemoryNote(ctx, store.MemoryNote{
		ID:         "note-avoid-1",
		NoteKind:   "rejected",
		Title:      "Do not skip expiry check",
		Body:       "Skipped exp check previously and broke refresh flow.",
		FilePath:   ".cos/memory/decisions/avoid-exp.md",
		TargetPath: "auth.go",
		Source:     "test",
		Status:     "active",
	})
	db.Close()

	// cos debug matches auth.go:3 and surfaces the [AVOID] lesson.
	var buf bytes.Buffer
	if err := RunDebug(ctx, repo, "panic: invalid token at auth.go:3", false, &buf); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(buf.String(), "auth.go:3") || !strings.Contains(buf.String(), "[AVOID] Do not skip expiry check") {
		t.Fatalf("unexpected debug output:\n%s", buf.String())
	}

	// Initialize git repo and modify auth.go so cos review flags HIGH risk via [AVOID].
	t.Cleanup(func() {
		_ = filepath.WalkDir(filepath.Join(repo, ".git"), func(p string, d fs.DirEntry, err error) error {
			if err == nil {
				_ = os.Chmod(p, 0o666)
			}
			return nil
		})
	})
	for _, args := range [][]string{
		{"init"},
		{"config", "user.email", "test@example.com"},
		{"config", "user.name", "Test"},
		{"add", "auth.go", "handler.go"},
		{"commit", "-m", "initial"},
	} {
		cmd := exec.Command("git", args...)
		cmd.Dir = repo
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v failed: %v\n%s", args, err, string(out))
		}
	}
	writeRepoFile(t, repo, "auth.go", "package main\n\nfunc CheckToken(s string) bool {\n\treturn len(s) > 1\n}\n")

	buf.Reset()
	if err := RunReview(ctx, repo, "", false, false, &buf); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(buf.String(), "Overall risk: HIGH") || !strings.Contains(buf.String(), "[AVOID] Do not skip expiry check") {
		t.Fatalf("unexpected review output:\n%s", buf.String())
	}
}
