package cli

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"testing"
)

func TestPhase71InitGuard(t *testing.T) {
	ctx := context.Background()

	// Empty/random folder (only notes.pdf) refused without --force.
	random := t.TempDir()
	if err := os.WriteFile(filepath.Join(random, "notes.pdf"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := InitRepoWithOptions(ctx, random, InitOptions{}); err == nil {
		t.Fatal("expected init to refuse non-project folder")
	}
	// --force succeeds.
	if err := InitRepoWithOptions(ctx, random, InitOptions{Force: true}); err != nil {
		t.Fatalf("force init failed: %v", err)
	}

	// .go file present succeeds.
	goProj := t.TempDir()
	if err := os.WriteFile(filepath.Join(goProj, "main.go"), []byte("package main\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := InitRepoWithOptions(ctx, goProj, InitOptions{}); err != nil {
		t.Fatalf("init with .go file failed: %v", err)
	}

	// manifest present succeeds.
	manProj := t.TempDir()
	if err := os.WriteFile(filepath.Join(manProj, "go.mod"), []byte("module demo\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := InitRepoWithOptions(ctx, manProj, InitOptions{}); err != nil {
		t.Fatalf("init with manifest failed: %v", err)
	}

	// .git present succeeds.
	gitProj := t.TempDir()
	if err := os.MkdirAll(filepath.Join(gitProj, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := InitRepoWithOptions(ctx, gitProj, InitOptions{}); err != nil {
		t.Fatalf("init with .git failed: %v", err)
	}
}

func TestPhase71NoRules(t *testing.T) {
	ctx := context.Background()
	repo := t.TempDir()
	if err := os.WriteFile(filepath.Join(repo, "main.go"), []byte("package main\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := InitRepoWithOptions(ctx, repo, InitOptions{NoRules: true}); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"AGENTS.md", "CLAUDE.md"} {
		if _, err := os.Stat(filepath.Join(repo, name)); err == nil {
			t.Fatalf("%s should not be created with --no-rules", name)
		}
	}
}

func TestPhase71StatusMcpAndRules(t *testing.T) {
	ctx := context.Background()
	repo := t.TempDir()
	if err := os.WriteFile(filepath.Join(repo, "main.go"), []byte("package main\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := initRepo(ctx, repo); err != nil {
		t.Fatal(err)
	}
	// install MCP config for cursor
	if err := runMcpInstall(repo, "cursor", false, &bytes.Buffer{}); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	info, err := RunStatus(ctx, repo, true, &out)
	if err != nil {
		t.Fatal(err)
	}
	if len(info.RuleFiles) == 0 {
		t.Fatalf("expected rule files, got %v", info.RuleFiles)
	}
	foundCursor := false
	for _, c := range info.MCPConfigs {
		if c == "cursor" {
			foundCursor = true
		}
	}
	if !foundCursor {
		t.Fatalf("expected cursor in MCPConfigs, got %v", info.MCPConfigs)
	}
	raw := out.String()
	if !bytes.Contains([]byte(raw), []byte("mcp_configs")) {
		t.Fatalf("JSON missing mcp_configs: %s", raw)
	}
	if !bytes.Contains([]byte(raw), []byte("rule_files")) {
		t.Fatalf("JSON missing rule_files: %s", raw)
	}
}
