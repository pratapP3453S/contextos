package ui

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
)

const sampleMultiFileDiff = `diff --git a/internal/auth/jwt.go b/internal/auth/jwt.go
--- a/internal/auth/jwt.go
+++ b/internal/auth/jwt.go
@@ -1,4 +1,5 @@
 package auth
 func Verify(tok string) bool {
-	return tok != ""
+	return len(tok) > 10 && strings.Contains(tok, ".")
 }
diff --git a/internal/api/handler.go b/internal/api/handler.go
--- a/internal/api/handler.go
+++ b/internal/api/handler.go
@@ -1,3 +1,3 @@
 package api
-func OK() string { return "ok" }
+func OK() string { return "verified" }
`

func TestCodeEditorModalDiffSplitFilesAndE2E(t *testing.T) {
	t.Setenv("NO_COLOR", "1")
	m := NewShellModel(ShellConfig{
		Banner: BannerInfo{Repo: "demo", Branch: "main", Languages: "go", Files: 2},
		Theme:  "plain",
	})
	m.width = 120
	m.height = 36

	// 1. Live streaming diff -> open editor live -> chunk arrives -> done keeps modal open with HasPatch.
	var model tea.Model = m
	model, _ = model.Update(shellChunkMsg("```diff\n" + sampleMultiFileDiff[:120]))
	if m.state != "streaming" {
		t.Fatalf("expected streaming state, got %q", m.state)
	}
	act := m.liveActivityLines(100)
	if len(act) != 2 || !strings.Contains(act[0], "open editor") {
		t.Fatalf("expected inline open editor chip while streaming diff, got %v", act)
	}
	m.openCodeEditor()
	if m.state != "code_editor" || m.codeEditor == nil || !m.codeEditor.Live {
		t.Fatalf("expected live code_editor state, got state=%q editor=%+v", m.state, m.codeEditor)
	}
	model, _ = model.Update(shellChunkMsg(sampleMultiFileDiff[120:] + "```"))
	if m.state != "code_editor" || len(m.codeEditor.Files) != 2 {
		t.Fatalf("expected live update with 2 files inside code_editor, got state=%q files=%d", m.state, len(m.codeEditor.Files))
	}
	if m.codeEditor.Files[0].Added != 1 || m.codeEditor.Files[0].Removed != 1 {
		t.Fatalf("unexpected diff stats on file 0: %+v", m.codeEditor.Files[0])
	}

	// 2. Render XL (~80% screen) and verify exact dimensions + view mode cycle.
	view := m.View().Content
	rows := strings.Split(view, "\n")
	if len(rows) != 36 {
		t.Fatalf("expected 36 screen rows, got %d", len(rows))
	}
	if m.modalRect.w < 90 || m.modalRect.h < 22 {
		t.Fatalf("expected ~80%% modal bounds on 120x36, got w=%d h=%d", m.modalRect.w, m.modalRect.h)
	}
	for i, r := range rows {
		if w := lipgloss.Width(r); w != 120 {
			t.Fatalf("row %d width = %d, want 120", i, w)
		}
	}

	// Cycle unified -> split -> code via 'v'.
	m.codeEditor.HandleKey(press("v"))
	if m.codeEditor.ViewMode != "split" {
		t.Fatalf("expected split view, got %q", m.codeEditor.ViewMode)
	}
	splitOut, _ := m.codeEditor.Render(92, 22, "plain")
	if !strings.Contains(splitOut, "│") || !strings.Contains(splitOut, "handler.go") || !strings.Contains(splitOut, "jwt.go") {
		t.Fatalf("split render missing columns/files:\n%s", splitOut)
	}
	m.codeEditor.HandleKey(press("v"))
	if m.codeEditor.ViewMode != "code" {
		t.Fatalf("expected code view, got %q", m.codeEditor.ViewMode)
	}
	m.codeEditor.HandleKey(press("]"))
	if m.codeEditor.Selected != 1 || !strings.Contains(m.codeEditor.ActiveFile().Name, "handler.go") {
		t.Fatalf("expected selected file handler.go, got idx=%d name=%q", m.codeEditor.Selected, m.codeEditor.ActiveFile().Name)
	}

	// Finalize turn -> stays in code_editor with HasPatch=true.
	model, _ = model.Update(shellDoneMsg{answer: "Updated auth and handler.\n```diff\n" + sampleMultiFileDiff + "```"})
	if m.state != "code_editor" || !m.codeEditor.HasPatch || m.codeEditor.ReturnTo != "reviewing_patch" {
		t.Fatalf("expected finalized patch inside code_editor, got state=%q hasPatch=%v returnTo=%q",
			m.state, m.codeEditor.HasPatch, m.codeEditor.ReturnTo)
	}

	// Esc returns to reviewing_patch without losing pendingPatch.
	model, _ = model.Update(tea.KeyPressMsg{Code: tea.KeyEsc})
	if m.state != "reviewing_patch" || m.pendingPatch == "" {
		t.Fatalf("expected return to reviewing_patch, got state=%q patch=%q", m.state, m.pendingPatch)
	}

	// 'e' re-opens editor cleanly.
	model, _ = model.Update(press("e"))
	if m.state != "code_editor" || m.codeEditor == nil {
		t.Fatalf("expected 'e' to reopen code_editor, got state=%q", m.state)
	}
}
