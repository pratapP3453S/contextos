package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestGitHooksInstallIdempotentPreserveAndRemove(t *testing.T) {
	repo := t.TempDir()
	hooksDir := filepath.Join(repo, ".git", "hooks")
	if err := os.MkdirAll(hooksDir, 0o755); err != nil {
		t.Fatal(err)
	}
	custom := "#!/bin/sh\necho custom-hook\n"
	if err := os.WriteFile(filepath.Join(hooksDir, "post-merge"), []byte(custom), 0o755); err != nil {
		t.Fatal(err)
	}

	msg, err := InstallGitHooks(repo)
	if err != nil || !strings.Contains(msg, "post-merge") || !strings.Contains(msg, "post-checkout") {
		t.Fatalf("install: msg=%q err=%v", msg, err)
	}
	raw, _ := os.ReadFile(filepath.Join(hooksDir, "post-merge"))
	if !strings.Contains(string(raw), "echo custom-hook") || !strings.Contains(string(raw), cosHookStart) {
		t.Fatalf("custom hook not preserved:\n%s", string(raw))
	}
	if msg2, _ := InstallGitHooks(repo); !strings.Contains(msg2, "already installed") {
		t.Fatalf("expected idempotent install, got %q", msg2)
	}
	if st := GitHooksStatus(repo); !strings.Contains(st, "post-merge") {
		t.Fatalf("unexpected status: %s", st)
	}
	if _, err := RemoveGitHooks(repo); err != nil {
		t.Fatalf("remove: %v", err)
	}
	after, _ := os.ReadFile(filepath.Join(hooksDir, "post-merge"))
	if !strings.Contains(string(after), "echo custom-hook") || strings.Contains(string(after), cosHookStart) {
		t.Fatalf("remove damaged custom hook or left marker:\n%s", string(after))
	}
	if _, err := os.Stat(filepath.Join(hooksDir, "post-checkout")); !os.IsNotExist(err) {
		t.Fatal("expected empty post-checkout hook deleted")
	}
}
