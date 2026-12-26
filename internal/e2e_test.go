package e2e

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/pratapP3453S/contextos/internal/cli"
	"github.com/pratapP3453S/contextos/internal/compiler"
	"github.com/pratapP3453S/contextos/internal/config"
	"github.com/pratapP3453S/contextos/internal/llm"
	"github.com/pratapP3453S/contextos/internal/parser"
	"github.com/pratapP3453S/contextos/internal/store"
	"github.com/pratapP3453S/contextos/internal/verify"
)

func writeFile(t *testing.T, repo, rel, content string) {
	t.Helper()
	p := filepath.Join(repo, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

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

func TestE2E(t *testing.T) {
	repo := t.TempDir()
	ctx := context.Background()
	gitRun(t, repo, "init", "-b", "main")

	writeFile(t, repo, "types/types.go", "package types\n\ntype User struct {\n\tName string\n}\n")
	writeFile(t, repo, "service.go", "package main\n\nimport \"demo/types\"\n\n// GetUserID returns the user id.\nfunc GetUserID(u types.User) string {\n\treturn u.Name\n}\n")
	writeFile(t, repo, "service_test.go", "package main\n\nimport \"testing\"\n\nfunc TestGetUserID(t *testing.T) {\n\t_ = GetUserID(types.User{Name: \"a\"})\n}\n")
	gitRun(t, repo, "add", "-A")
	gitRun(t, repo, "commit", "-m", "initial commit")

	// 1. init + sync
	if err := cli.InitRepo(ctx, repo); err != nil {
		t.Fatalf("init: %v", err)
	}
	if err := cli.SyncRepo(ctx, repo, false); err != nil {
		t.Fatalf("sync: %v", err)
	}
	// Second sync skips 100%.
	db, err := store.Open(filepath.Join(repo, ".cos", "index.db"))
	if err != nil {
		t.Fatal(err)
	}
	branch, err := db.GetCurrentBranch(ctx)
	if err != nil {
		t.Fatal(err)
	}
	stats, err := parser.SyncRepo(ctx, db, repo, branch.ID, config.Default())
	if err != nil {
		t.Fatal(err)
	}
	if stats.Parsed != 0 || stats.Skipped != stats.Scanned {
		t.Fatalf("second sync did not skip all: %+v", stats)
	}

	// 2. blast radius finds service.go and service_test.go
	impact, err := cli.RunBlastRadius(ctx, repo, "types/types.go", 3, true)
	if err != nil {
		t.Fatalf("blast-radius: %v", err)
	}
	foundService, foundTest := false, false
	for _, n := range impact {
		if n.Path == "service.go" {
			foundService = true
		}
		if n.Path == "service_test.go" {
			foundTest = true
		}
	}
	if !foundService || !foundTest {
		t.Fatalf("blast radius = %+v", impact)
	}

	// 3. compiler + mock provider returns a valid patch diff
	compiled, err := compiler.BuildContext(ctx, db, repo, branch.ID, "update GetUserID to add a helper", 8000)
	if err != nil {
		t.Fatal(err)
	}
	validPatch := `diff --git a/service.go b/service.go
--- a/service.go
+++ b/service.go
@@ -5,4 +5,8 @@ import "demo/types"
 // GetUserID returns the user id.
 func GetUserID(u types.User) string {
+	return formatID(u.Name)
+}
+
+func formatID(name string) string {
 	return u.Name
 }
`
	mock := llm.NewMockProvider()
	mock.ResponseText = "Here is the patch:\n```diff\n" + validPatch + "```\n"
	resp, err := mock.Generate(ctx, llm.Request{
		System:   "You are ContextOS.",
		Messages: []llm.ChatMessage{{Role: "user", Content: compiled.Prompt}},
	})
	if err != nil {
		t.Fatal(err)
	}
	diffText := verify.ExtractDiffFromResponse(resp.Content)
	if diffText == "" {
		t.Fatalf("no diff extracted from mock response: %s", resp.Content)
	}

	// 4. verify passes, apply patch, save patch row
	patches, err := verify.ParseUnifiedDiff(diffText)
	if err != nil {
		t.Fatal(err)
	}
	files, err := verify.BuildPatchedFiles(repo, patches)
	if err != nil {
		t.Fatal(err)
	}
	report := verify.CheckPatch(ctx, repo, patches, files, verify.CheckOptions{})
	if !report.Passed {
		t.Fatalf("patch failed verification: %+v", report.Issues)
	}

	convID, err := db.CreateConversation(ctx, store.Conversation{Title: "e2e", BranchID: branch.ID, Model: "mock", Provider: "mock"})
	if err != nil {
		t.Fatal(err)
	}
	turn, err := db.SaveTurnWithIDs(ctx, store.SaveTurnInput{
		ConversationID: convID, UserContent: "update GetUserID",
		AssistantContent: resp.Content, AssistantModel: "mock",
	})
	if err != nil {
		t.Fatal(err)
	}
	patchID, err := db.SavePatch(ctx, store.PatchRecord{
		MessageID:       turn.AssistantMessageID,
		UnifiedDiff:     diffText,
		TargetFilesJSON: `["service.go"]`,
		VerifyStatus:    "passed",
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := verify.ApplyToDisk(repo, files); err != nil {
		t.Fatal(err)
	}
	if err := db.UpdatePatchDecision(ctx, patchID, "applied"); err != nil {
		t.Fatal(err)
	}
	applied, err := os.ReadFile(filepath.Join(repo, "service.go"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(applied), "formatID") {
		t.Fatalf("patch not applied on disk: %s", applied)
	}
	db.Close()

	// 5. smart commit with explicit message + intent (0 AI calls), links patch
	var out bytes.Buffer
	sha, committed, err := cli.RunSmartCommit(ctx, cli.SmartCommitOptions{
		Repo: repo, Message: "feat: update service", Intent: "Add helper", Yes: true,
		In: strings.NewReader(""), Out: &out,
	})
	if err != nil || !committed {
		t.Fatalf("commit: committed=%v err=%v out=%s", committed, err, out.String())
	}

	db, err = store.Open(filepath.Join(repo, ".cos", "index.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var linkedSHA string
	if err := db.SQL.QueryRow(`SELECT committed_sha FROM patches WHERE id = ?`, patchID).Scan(&linkedSHA); err != nil {
		t.Fatal(err)
	}
	if linkedSHA != sha {
		t.Fatalf("patch committed_sha = %q, want %q", linkedSHA, sha)
	}

	// 6. why shows the saved intent
	out.Reset()
	if err := cli.RunWhy(ctx, repo, "service.go", 10, false, false, &out); err != nil {
		t.Fatalf("why: %v", err)
	}
	if !strings.Contains(out.String(), "Add helper") {
		t.Fatalf("why output missing intent: %s", out.String())
	}
}
