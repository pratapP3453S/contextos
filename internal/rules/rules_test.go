package rules

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestEnsureRuleFilesFreshRepo(t *testing.T) {
	dir := t.TempDir()
	changed, err := EnsureRuleFiles(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(changed) != 2 {
		t.Fatalf("changed = %v, want both rule files", changed)
	}
	for _, name := range RuleFiles {
		b, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			t.Fatalf("%s not created: %v", name, err)
		}
		if strings.Count(string(b), MarkerStart) != 1 || strings.Count(string(b), MarkerEnd) != 1 {
			t.Fatalf("%s markers wrong:\n%s", name, b)
		}
		if !strings.Contains(string(b), "cos_context") {
			t.Fatalf("%s missing block content", name)
		}
	}
}

func TestEnsureRuleFilesPreservesUserContent(t *testing.T) {
	dir := t.TempDir()
	custom := "# My rules\n\n- Keep functions small.\n- Use tabs.\n"
	if err := os.WriteFile(filepath.Join(dir, "CLAUDE.md"), []byte(custom), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := EnsureRuleFiles(dir); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(filepath.Join(dir, "CLAUDE.md"))
	if err != nil {
		t.Fatal(err)
	}
	got := string(b)
	for _, line := range []string{"# My rules", "- Keep functions small.", "- Use tabs."} {
		if !strings.Contains(got, line) {
			t.Fatalf("custom line %q lost:\n%s", line, got)
		}
	}
	if !strings.Contains(got, MarkerStart) || !strings.Contains(got, MarkerEnd) {
		t.Fatalf("block not appended:\n%s", got)
	}
}

func TestEnsureRuleFilesIdempotent(t *testing.T) {
	dir := t.TempDir()
	if _, err := EnsureRuleFiles(dir); err != nil {
		t.Fatal(err)
	}
	first, _ := os.ReadFile(filepath.Join(dir, "AGENTS.md"))
	changed, err := EnsureRuleFiles(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(changed) != 0 {
		t.Fatalf("second run changed files: %v", changed)
	}
	second, _ := os.ReadFile(filepath.Join(dir, "AGENTS.md"))
	if string(first) != string(second) {
		t.Fatalf("second run changed content")
	}
	if strings.Count(string(second), MarkerStart) != 1 || strings.Count(string(second), MarkerEnd) != 1 {
		t.Fatalf("duplicate blocks after second run:\n%s", second)
	}
}

func TestEnsureRuleFilesUpdatesOldBlock(t *testing.T) {
	dir := t.TempDir()
	old := "# Header\n\n<!-- cos:start -->\nOLD STALE CONTENT\n<!-- cos:end -->\n\nFooter line.\n"
	if err := os.WriteFile(filepath.Join(dir, "AGENTS.md"), []byte(old), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := EnsureRuleFiles(dir); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(filepath.Join(dir, "AGENTS.md"))
	got := string(b)
	if strings.Contains(got, "OLD STALE CONTENT") {
		t.Fatalf("old block not replaced:\n%s", got)
	}
	if !strings.HasPrefix(got, "# Header\n\n") || !strings.Contains(got, "Footer line.") {
		t.Fatalf("content outside markers not preserved:\n%s", got)
	}
	if strings.Count(got, MarkerStart) != 1 || strings.Count(got, MarkerEnd) != 1 {
		t.Fatalf("marker count wrong:\n%s", got)
	}
	if !strings.Contains(got, "cos_verify_patch") {
		t.Fatalf("new block missing:\n%s", got)
	}
}

func TestDetectRuleFiles(t *testing.T) {
	dir := t.TempDir()
	if got := DetectRuleFiles(dir); len(got) != 0 {
		t.Fatalf("fresh dir detected: %v", got)
	}
	if _, err := EnsureRuleFiles(dir); err != nil {
		t.Fatal(err)
	}
	got := DetectRuleFiles(dir)
	if len(got) != 2 {
		t.Fatalf("DetectRuleFiles = %v, want 2", got)
	}
}
