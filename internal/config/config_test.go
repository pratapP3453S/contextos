package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestWriteDefaultAndIdempotent(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.toml")
	if err := WriteDefault(path); err != nil {
		t.Fatalf("WriteDefault: %v", err)
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("config file not created: %v", err)
	}
	edited := strings.Replace(mustRead(t, path), "token_budget = 8000", "token_budget = 1234", 1)
	if err := os.WriteFile(path, []byte(edited), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := WriteDefault(path); err != nil {
		t.Fatalf("second WriteDefault: %v", err)
	}
	if !strings.Contains(mustRead(t, path), "token_budget = 1234") {
		t.Fatal("WriteDefault overwrote edited config")
	}
}

func TestLoadEditedValues(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.toml")
	if err := WriteDefault(path); err != nil {
		t.Fatal(err)
	}
	content := strings.Replace(mustRead(t, path), "token_budget = 8000", "token_budget = 6000", 1)
	content = strings.Replace(content, `provider = "gemini"`, `provider = "openai"`, 1)
	content = strings.Replace(content, `theme = "auto"`, `theme = "dark"`, 1)
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg, err := Load(dir)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.TokenBudget != 6000 || cfg.Provider != "openai" || cfg.Theme != "dark" {
		t.Fatalf("unexpected config: %+v", cfg)
	}
}

func TestLoadEnvOverride(t *testing.T) {
	dir := t.TempDir()
	if err := WriteDefault(filepath.Join(dir, "config.toml")); err != nil {
		t.Fatal(err)
	}
	t.Setenv("COS_TOKEN_BUDGET", "4000")
	cfg, err := Load(dir)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.TokenBudget != 4000 {
		t.Fatalf("env override failed, got %d", cfg.TokenBudget)
	}
}

func TestLoadInvalidBudget(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.toml")
	if err := os.WriteFile(path, []byte("token_budget = 10\nprovider = \"gemini\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(dir); err == nil {
		t.Fatal("expected error for token_budget = 10")
	}
}

func TestLoadMissingFileReturnsDefaults(t *testing.T) {
	cfg, err := Load(t.TempDir())
	if err != nil {
		t.Fatalf("Load missing file: %v", err)
	}
	if cfg.TokenBudget != 8000 || cfg.Provider != "gemini" || cfg.MaxReverify != 2 || cfg.SendGraceMs != 1500 || cfg.PromptEnhancer != "auto" {
		t.Fatalf("unexpected defaults: %+v", cfg)
	}
}

func TestLoadValidationBounds(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.toml")
	if err := os.WriteFile(path, []byte("token_budget = 8000\nprovider = \"gemini\"\nmax_reverify = 9\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(dir); err == nil {
		t.Fatal("expected error for max_reverify = 9")
	}
	if err := os.WriteFile(path, []byte("token_budget = 8000\nprovider = \"gemini\"\nprompt_enhancer = \"bogus\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(dir); err == nil {
		t.Fatal("expected error for invalid prompt_enhancer")
	}
}

func mustRead(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}
