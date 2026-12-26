package git

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func runGit(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(),
		"GIT_AUTHOR_NAME=Test User",
		"GIT_AUTHOR_EMAIL=test@example.com",
		"GIT_COMMITTER_NAME=Test User",
		"GIT_COMMITTER_EMAIL=test@example.com",
	)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return string(out)
}

func TestUnbornRepo(t *testing.T) {
	dir := t.TempDir()
	runGit(t, dir, "init")
	c, err := Open(dir)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	branch, sha, err := c.CurrentBranchAndHEAD()
	if err != nil {
		t.Fatalf("CurrentBranchAndHEAD: %v", err)
	}
	if sha != "UNBORN" {
		t.Fatalf("expected UNBORN, got %q (branch %q)", sha, branch)
	}
	commits, err := c.ListCommits(10)
	if err != nil {
		t.Fatalf("ListCommits: %v", err)
	}
	if len(commits) != 0 {
		t.Fatalf("expected 0 commits, got %d", len(commits))
	}
}

func TestRepoWithCommits(t *testing.T) {
	dir := t.TempDir()
	runGit(t, dir, "init", "-b", "main")
	if err := os.WriteFile(filepath.Join(dir, "a.go"), []byte("package main\n\nfunc A() {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runGit(t, dir, "add", "-A")
	runGit(t, dir, "commit", "-m", "first commit")
	if err := os.WriteFile(filepath.Join(dir, "a.go"), []byte("package main\n\nfunc A() { B() }\n\nfunc B() {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runGit(t, dir, "add", "-A")
	runGit(t, dir, "commit", "-m", "second commit")

	c, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	branch, sha, err := c.CurrentBranchAndHEAD()
	if err != nil {
		t.Fatal(err)
	}
	if branch != "main" {
		t.Fatalf("branch = %q", branch)
	}
	if len(sha) != 40 {
		t.Fatalf("sha = %q", sha)
	}
	commits, err := c.ListCommits(10)
	if err != nil {
		t.Fatal(err)
	}
	if len(commits) != 2 {
		t.Fatalf("expected 2 commits, got %d", len(commits))
	}
	if commits[0].Message != "second commit" {
		t.Fatalf("first commit msg = %q", commits[0].Message)
	}
	if len(commits[0].FilesChanged) == 0 || commits[0].FilesChanged[0] != "a.go" {
		t.Fatalf("files changed = %v", commits[0].FilesChanged)
	}
	// root commit should still list files
	if len(commits[1].FilesChanged) == 0 {
		t.Fatalf("root commit files changed empty")
	}
	blame, err := c.BlameFile("a.go")
	if err != nil {
		t.Fatalf("BlameFile: %v", err)
	}
	if len(blame) < 3 {
		t.Fatalf("blame lines = %d", len(blame))
	}
	if blame[0].Author != "Test User" || len(blame[0].SHA) != 40 {
		t.Fatalf("blame[0] = %+v", blame[0])
	}
}

func TestDiffAndUncommitted(t *testing.T) {
	dir := t.TempDir()
	runGit(t, dir, "init", "-b", "main")
	_ = os.WriteFile(filepath.Join(dir, "a.txt"), []byte("hello\n"), 0o644)
	runGit(t, dir, "add", "-A")
	runGit(t, dir, "commit", "-m", "init")
	c, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	dirty, err := c.HasUncommittedChanges()
	if err != nil {
		t.Fatal(err)
	}
	if dirty {
		t.Fatal("expected clean repo after commit")
	}
	_ = os.WriteFile(filepath.Join(dir, "a.txt"), []byte("hello world\n"), 0o644)
	dirty, _ = c.HasUncommittedChanges()
	if !dirty {
		t.Fatal("expected uncommitted changes after edit")
	}
	diff, err := c.DiffWorkingTree(false)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(diff, "hello world") {
		t.Fatalf("diff missing content: %q", diff)
	}
}
