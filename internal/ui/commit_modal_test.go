package ui

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
)

func TestCommitModalCheckboxesAndConfirm(t *testing.T) {
	t.Setenv("NO_COLOR", "1")
	cm := NewCommitModal([]CommitFileItem{
		{Path: "internal/auth/jwt.go", Sensitive: false, Selected: true},
		{Path: ".env", Sensitive: true, Selected: false},
	}, "fix jwt expiry", "- Handle expired tokens cleanly")

	out := cm.Render(80, "plain")
	if !strings.Contains(out, "!secret") || !strings.Contains(out, "[x] internal/auth/jwt.go") || !strings.Contains(out, "[ ] .env") {
		t.Fatalf("unexpected commit modal render:\n%s", out)
	}
	// 'a' toggles only SAFE files — .env stays unchecked!
	cm.HandleKey(press("a"))
	if len(cm.SelectedPaths()) != 0 {
		t.Fatalf("expected all safe deselected, got %v", cm.SelectedPaths())
	}
	cm.HandleKey(press("a"))
	sel := cm.SelectedPaths()
	if len(sel) != 1 || sel[0] != "internal/auth/jwt.go" {
		t.Fatalf("expected only safe file selected, got %v", sel)
	}
	// Edit message inline.
	cm.HandleKey(press("m"))
	cm.EditBuf = "fix(auth): handle expired JWT"
	cm.HandleKey(tea.KeyPressMsg{Code: tea.KeyEnter})
	if cm.Message != "fix(auth): handle expired JWT" {
		t.Fatalf("message = %q", cm.Message)
	}
	if act := cm.HandleKey(tea.KeyPressMsg{Code: tea.KeyEnter}); act != "confirm" {
		t.Fatalf("expected confirm, got %q", act)
	}
}
