package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/pratapP3453S/contextos/internal/config"
)

func TestPhase7StatusJSONAndText(t *testing.T) {
	t.Setenv("NO_COLOR", "1")
	repo := t.TempDir()
	writeRepoFile(t, repo, "service.go", "package main\n\nfunc Run() {}\n")
	ctx := context.Background()
	if err := initRepo(ctx, repo); err != nil {
		t.Fatal(err)
	}
	if err := runSync(ctx, repo, false); err != nil {
		t.Fatal(err)
	}
	writeRepoFile(t, repo, ".cos/memory/decisions/001.md", "# Decision\n\nUse JWT.\n")
	if err := runSync(ctx, repo, false); err != nil {
		t.Fatal(err)
	}

	var out bytes.Buffer
	info, err := RunStatus(ctx, repo, true, &out)
	if err != nil {
		t.Fatal(err)
	}
	if info.Files != 3 || info.ADRs != 1 {
		t.Fatalf("status info = %+v", info)
	}
	raw := out.String()
	if strings.Contains(raw, "\x1b") {
		t.Fatalf("JSON output contains ANSI: %q", raw)
	}
	var parsed map[string]any
	if err := json.Unmarshal([]byte(raw), &parsed); err != nil {
		t.Fatalf("status --json is not valid JSON: %v\n%s", err, raw)
	}

	out.Reset()
	if _, err := RunStatus(ctx, repo, false, &out); err != nil {
		t.Fatal(err)
	}
	text := out.String()
	if strings.Contains(text, "\x1b") {
		t.Fatalf("plain status contains ANSI: %q", text)
	}
	for _, want := range []string{"cos " + Version, "Indexed", "Token budget"} {
		if !strings.Contains(text, want) {
			t.Errorf("status text missing %q:\n%s", want, text)
		}
	}
}

func TestPhase7SaveSetupConfig(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, ".cos", "config.toml")
	cfg := config.Default()
	cfg.Provider = "anthropic"
	cfg.Model = "claude-sonnet"
	cfg.TokenBudget = 4000
	cfg.Theme = "dark"
	if err := SaveSetupConfig(path, cfg); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	content := string(b)
	for _, want := range []string{`provider = "anthropic"`, `model = "claude-sonnet"`, "token_budget = 4000", `theme = "dark"`} {
		if !strings.Contains(content, want) {
			t.Errorf("config missing %q:\n%s", want, content)
		}
	}
	if strings.Contains(strings.ToUpper(content), "API_KEY") {
		t.Fatalf("config must never contain API keys:\n%s", content)
	}
	loaded, err := config.Load(filepath.Join(dir, ".cos"))
	if err != nil {
		t.Fatal(err)
	}
	if loaded.Provider != "anthropic" || loaded.Model != "claude-sonnet" || loaded.TokenBudget != 4000 || loaded.Theme != "dark" {
		t.Fatalf("reloaded config = %+v", loaded)
	}

	var tips bytes.Buffer
	PrintKeyInstructions(&tips, "gemini")
	if !strings.Contains(tips.String(), "$env:GEMINI_API_KEY") || !strings.Contains(tips.String(), "export GEMINI_API_KEY") {
		t.Fatalf("key instructions = %q", tips.String())
	}
}
