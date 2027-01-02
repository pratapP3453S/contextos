package cli

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/pratapP3453S/contextos/internal/mcpserver"
)

func TestRunSkillInstallDetectsExistingToolsOnly(t *testing.T) {
	home := t.TempDir()
	if err := os.MkdirAll(filepath.Join(home, ".claude"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(home, ".gemini", "antigravity-cli"), 0o755); err != nil {
		t.Fatal(err)
	}

	var buf bytes.Buffer
	if err := runSkillInstall(home, "", &buf); err != nil {
		t.Fatal(err)
	}

	for _, rel := range []string{
		filepath.Join(".claude", "skills", "cos", "SKILL.md"),
		filepath.Join(".claude", "skills", "cos-web", "SKILL.md"),
		filepath.Join(".gemini", "antigravity-cli", "skills", "cos", "SKILL.md"),
		filepath.Join(".gemini", "antigravity-cli", "skills", "cos-web", "SKILL.md"),
	} {
		data, err := os.ReadFile(filepath.Join(home, rel))
		if err != nil || len(data) == 0 {
			t.Fatalf("expected non-empty %s (err=%v)", rel, err)
		}
	}
	if _, err := os.Stat(filepath.Join(home, ".codex")); !os.IsNotExist(err) {
		t.Fatalf("did not expect .codex folder to be created")
	}
	if !strings.Contains(buf.String(), "Claude Code") || !strings.Contains(buf.String(), "Antigravity CLI (agy)") {
		t.Fatalf("unexpected output:\n%s", buf.String())
	}
}

func TestRunSkillInstallCustomDirAndEmptyHome(t *testing.T) {
	emptyHome := t.TempDir()
	var buf bytes.Buffer
	if err := runSkillInstall(emptyHome, "", &buf); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(buf.String(), "--dir") {
		t.Fatalf("expected --dir guidance, got:\n%s", buf.String())
	}

	custom := filepath.Join(t.TempDir(), "my-skills")
	buf.Reset()
	if err := runSkillInstall(emptyHome, custom, &buf); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(custom, "cos-web", "SKILL.md")); err != nil {
		t.Fatalf("expected custom cos-web/SKILL.md: %v", err)
	}
}

func TestAgyTargetPath(t *testing.T) {
	p, err := mcpserver.ResolveTargetPath("agy", t.TempDir(), true)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasSuffix(filepath.ToSlash(p), "/.gemini/antigravity-cli/mcp_config.json") {
		t.Fatalf("unexpected agy global path: %s", p)
	}
}
