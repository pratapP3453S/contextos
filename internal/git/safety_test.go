package git

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func runGitSafety(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(),
		"GIT_AUTHOR_NAME=Test User",
		"GIT_AUTHOR_EMAIL=test@example.com",
		"GIT_COMMITTER_NAME=Test User",
		"GIT_COMMITTER_EMAIL=test@example.com",
	)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
}

func TestFindSensitiveFiles(t *testing.T) {
	sensitive := []string{".env", "server.key", "id_rsa", ".env.local", "certs/app.pem", "keystore.p12", "credentials.json", "secrets.toml", "ID_ED25519", "a/.env.production"}
	allowed := []string{".env.example", ".env.sample", ".env.template", "main.go", "docs/readme.md", "keyboard.layout"}
	got := FindSensitiveFiles(append(append([]string{}, sensitive...), allowed...))
	gotSet := map[string]bool{}
	for _, g := range got {
		gotSet[g] = true
	}
	for _, s := range sensitive {
		if !gotSet[s] {
			t.Errorf("expected sensitive: %s", s)
		}
	}
	for _, a := range allowed {
		if gotSet[a] {
			t.Errorf("expected allowed: %s", a)
		}
	}
}

func TestListChangedStageCommitPush(t *testing.T) {
	work := t.TempDir()
	bare := t.TempDir()
	runGitSafety(t, bare, "init", "--bare")
	runGitSafety(t, work, "init", "-b", "main")
	runGitSafety(t, work, "remote", "add", "origin", bare)

	if err := os.WriteFile(filepath.Join(work, "main.go"), []byte("package main\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	changed, err := ListChangedFiles(work)
	if err != nil {
		t.Fatal(err)
	}
	if len(changed) != 1 || changed[0] != "main.go" {
		t.Fatalf("changed = %v", changed)
	}
	if err := StageFiles(work, changed); err != nil {
		t.Fatal(err)
	}
	sha, err := Commit(work, "feat: init")
	if err != nil {
		t.Fatal(err)
	}
	if len(sha) != 40 {
		t.Fatalf("sha = %q", sha)
	}
	branch, err := PushCurrentBranch(work)
	if err != nil {
		t.Fatalf("push: %v", err)
	}
	if branch != "main" {
		t.Fatalf("branch = %q", branch)
	}
	cmd := exec.Command("git", "rev-parse", "refs/heads/main")
	cmd.Dir = bare
	out, err := cmd.Output()
	if err != nil {
		t.Fatal(err)
	}
	if string(out) != sha+"\n" {
		t.Fatalf("remote sha = %q, want %q", string(out), sha)
	}
}
