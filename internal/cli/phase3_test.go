package cli

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func gitRun(t *testing.T, dir string, args ...string) {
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

func TestPhase3BlastRadius(t *testing.T) {
	repo := t.TempDir()
	gitRun(t, repo, "init", "-b", "main")

	writeRepoFile(t, repo, "types/types.go", "package types\n\ntype User struct {\n\tName string\n}\n")
	writeRepoFile(t, repo, "service.go", "package main\n\nimport \"demo/types\"\n\nfunc GetUserID(u types.User) string {\n\treturn u.Name\n}\n")
	writeRepoFile(t, repo, "service_test.go", "package main\n\nimport \"testing\"\n\nfunc TestGetUserID(t *testing.T) {\n\t_ = GetUserID(types.User{Name: \"a\"})\n}\n")
	gitRun(t, repo, "add", "-A")
	gitRun(t, repo, "commit", "-m", "initial commit")

	ctx := context.Background()
	if err := initRepo(ctx, repo); err != nil {
		t.Fatalf("init: %v", err)
	}
	if err := runSync(ctx, repo, false); err != nil {
		t.Fatalf("sync: %v", err)
	}

	impact, err := RunBlastRadius(ctx, repo, "types/types.go", 3, true)
	if err != nil {
		t.Fatalf("blast-radius: %v", err)
	}
	found := map[string]bool{}
	for _, n := range impact {
		found[n.Path] = true
	}
	if !found["service.go"] {
		t.Errorf("expected service.go in blast radius, got %+v", impact)
	}
	if !found["service_test.go"] {
		t.Errorf("expected service_test.go in blast radius, got %+v", impact)
	}
}

func TestPhase3BranchSwitch(t *testing.T) {
	repo := t.TempDir()
	gitRun(t, repo, "init", "-b", "main")
	writeRepoFile(t, repo, "a.go", "package main\n\nfunc A() {}\n")
	gitRun(t, repo, "add", "-A")
	gitRun(t, repo, "commit", "-m", "init")

	ctx := context.Background()
	if err := initRepo(ctx, repo); err != nil {
		t.Fatal(err)
	}
	db, err := openDB(repo)
	if err != nil {
		t.Fatal(err)
	}
	mainBranch, err := db.GetCurrentBranch(ctx)
	db.Close()
	if err != nil || mainBranch.Name != "main" {
		t.Fatalf("main branch: %+v err=%v", mainBranch, err)
	}

	gitRun(t, repo, "checkout", "-b", "feat/test")
	writeRepoFile(t, repo, "b.go", "package main\n\nfunc B() {}\n")
	if err := runSync(ctx, repo, false); err != nil {
		t.Fatal(err)
	}
	db, err = openDB(repo)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	featBranch, err := db.GetCurrentBranch(ctx)
	if err != nil || featBranch.Name != "feat/test" {
		t.Fatalf("feat branch: %+v err=%v", featBranch, err)
	}
	var mainFiles, featFiles int
	_ = db.SQL.QueryRow(`SELECT COUNT(*) FROM files WHERE branch_id = ?`, mainBranch.ID).Scan(&mainFiles)
	_ = db.SQL.QueryRow(`SELECT COUNT(*) FROM files WHERE branch_id = ?`, featBranch.ID).Scan(&featFiles)
	if mainFiles == 0 {
		t.Error("old branch rows were lost")
	}
	if featFiles != 4 {
		t.Errorf("feat branch files = %d, want 4", featFiles)
	}
}

func writeRepoFile(t *testing.T, repo, rel, content string) {
	t.Helper()
	p := filepath.Join(repo, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}
