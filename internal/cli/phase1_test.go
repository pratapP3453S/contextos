package cli

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPhase1InitAndDoctor(t *testing.T) {
	repo := t.TempDir()
	writeRepoFile(t, repo, "main.go", "package main\n\nfunc main() {}\n")
	ctx := context.Background()

	if err := initRepo(ctx, repo); err != nil {
		t.Fatalf("first init: %v", err)
	}
	for _, rel := range []string{
		".cos/config.toml",
		".cos/sitemap.json",
		".cos/index.db",
		".cos/cache",
		".cos/memory/decisions",
		".cos/memory/commits",
	} {
		if _, err := os.Stat(filepath.Join(repo, rel)); err != nil {
			t.Errorf("missing %s: %v", rel, err)
		}
	}
	// sitemap content
	sm, err := os.ReadFile(filepath.Join(repo, ".cos", "sitemap.json"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(sm), `"version"`) || !strings.Contains(string(sm), `"frameworks"`) {
		t.Errorf("unexpected sitemap: %s", sm)
	}

	// Edit config then re-init: value must persist.
	cfgPath := filepath.Join(repo, ".cos", "config.toml")
	b, err := os.ReadFile(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	edited := strings.Replace(string(b), "token_budget = 8000", "token_budget = 6000", 1)
	if err := os.WriteFile(cfgPath, []byte(edited), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := initRepo(ctx, repo); err != nil {
		t.Fatalf("second init: %v", err)
	}
	b, _ = os.ReadFile(cfgPath)
	if !strings.Contains(string(b), "token_budget = 6000") {
		t.Fatal("init overwrote edited config.toml")
	}

	if err := doctorRepo(ctx, repo, nil); err != nil {
		t.Fatalf("doctor returned error: %v", err)
	}
}
