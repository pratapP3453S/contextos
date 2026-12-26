package cli

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestPhase5CommitWhyAndCompilerADR(t *testing.T) {
	repo := t.TempDir()
	bare := t.TempDir()
	gitRun(t, bare, "init", "--bare")
	gitRun(t, repo, "init", "-b", "main")
	gitRun(t, repo, "remote", "add", "origin", bare)

	writeRepoFile(t, repo, "types/types.go", "package types\n\ntype User struct {\n\tName string\n}\n")
	writeRepoFile(t, repo, "service.go", "package main\n\nimport \"demo/types\"\n\nfunc GetUserID(u types.User) string {\n\treturn u.Name\n}\n")
	gitRun(t, repo, "add", "-A")
	gitRun(t, repo, "commit", "-m", "initial commit")

	ctx := context.Background()
	if err := initRepo(ctx, repo); err != nil {
		t.Fatal(err)
	}

	// Add an ADR and sync.
	adr := "# Use JWT tokens for auth\n\nJWT keeps the API stateless for mobile clients.\n"
	writeRepoFile(t, repo, ".cos/memory/decisions/001-auth.md", adr)
	if err := runSync(ctx, repo, false); err != nil {
		t.Fatal(err)
	}

	// Edit a source file and add a fake .env.
	writeRepoFile(t, repo, "service.go", "package main\n\nimport \"demo/types\"\n\nfunc GetUserID(u types.User) string {\n\treturn u.Name + \"!\"\n}\n")
	writeRepoFile(t, repo, ".env", "SECRET=1\n")

	var out bytes.Buffer
	sha, committed, err := RunSmartCommit(ctx, SmartCommitOptions{
		Repo:    repo,
		Message: "feat: demo",
		Intent:  "Test smart commit",
		Yes:     true,
		In:      strings.NewReader("\n"),
		Out:     &out,
	})
	if err != nil {
		t.Fatalf("commit: %v\n%s", err, out.String())
	}
	if !committed || len(sha) != 40 {
		t.Fatalf("committed=%v sha=%q out=%s", committed, sha, out.String())
	}
	if !strings.Contains(out.String(), "sensitive") {
		t.Errorf("expected sensitive warning, got: %s", out.String())
	}
	// .env must not be committed.
	statusCmd := exec.Command("git", "show", "--name-only", "--format=", sha)
	statusCmd.Dir = repo
	committedFiles, _ := statusCmd.Output()
	if strings.Contains(string(committedFiles), ".env") {
		t.Fatalf(".env was committed: %s", committedFiles)
	}
	if !strings.Contains(string(committedFiles), "service.go") {
		t.Fatalf("service.go not committed: %s", committedFiles)
	}

	// why shows the saved intent.
	out.Reset()
	if err := RunWhy(ctx, repo, "service.go", 10, false, false, &out); err != nil {
		t.Fatalf("why: %v", err)
	}
	if !strings.Contains(out.String(), "Test smart commit") {
		t.Fatalf("why output missing intent: %s", out.String())
	}
	if !strings.Contains(out.String(), "Use JWT tokens for auth") {
		t.Fatalf("why output missing ADR: %s", out.String())
	}

	// Dry-run ask includes the ADR in the prompt.
	out.Reset()
	if _, err := RunAsk(ctx, AskOptions{Repo: repo, Query: "auth decision for mobile", DryRun: true, Out: &out}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "Use JWT tokens for auth") {
		t.Fatalf("ADR not injected into prompt: %s", out.String())
	}

	// push after clean commit: no duplicate commit, pushes to bare.
	out.Reset()
	if err := RunPush(ctx, SmartCommitOptions{Repo: repo, Yes: true, NoAI: true, In: strings.NewReader(""), Out: &out}); err != nil {
		t.Fatalf("push: %v\n%s", err, out.String())
	}
	if strings.Contains(out.String(), "Committed ") {
		t.Fatalf("push created a duplicate commit: %s", out.String())
	}
	if !strings.Contains(out.String(), "Pushed branch main") {
		t.Fatalf("push output: %s", out.String())
	}
	verify := exec.Command("git", "rev-parse", "refs/heads/main")
	verify.Dir = bare
	remoteSHA, err := verify.Output()
	if err != nil {
		t.Fatal(err)
	}
	if strings.TrimSpace(string(remoteSHA)) != sha {
		t.Fatalf("remote sha = %q, want %q", strings.TrimSpace(string(remoteSHA)), sha)
	}

	// Memory markdown file exists on disk.
	if _, err := os.Stat(filepath.Join(repo, ".cos", "memory", "commits", sha+".md")); err != nil {
		t.Fatalf("intent note file missing: %v", err)
	}
}
