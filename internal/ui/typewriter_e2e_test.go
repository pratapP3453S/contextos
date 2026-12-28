package ui

import (
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
)

func TestTypewriterAndHumanE2EFlow(t *testing.T) {
	t.Setenv("NO_COLOR", "1")
	m := NewShellModel(ShellConfig{
		Banner:           BannerInfo{Version: "0.1.7-dev", Repo: "demo", Branch: "main", Languages: "go", Files: 12},
		Theme:            "plain",
		EnableTypewriter: true,
		Budget:           8000,
	})
	m.width = 120
	m.height = 36

	var model tea.Model = m
	m.startTime = time.Now()
	m.state = "thinking"

	// 1. Engine emits search + pack events; verify expanded ctrl+o trace shows action verbs.
	model, _ = model.Update(shellEventMsg{Stage: "search", Status: "done", Label: "Code graph", Detail: "internal/auth", ElapsedMs: 85})
	model, _ = model.Update(shellEventMsg{Stage: "pack", Status: "done", Label: "Context", Detail: "420 vs 1800 core (77% smaller)", Tokens: 420, ElapsedMs: 120})
	m.drawer.Toggle()
	exp := m.drawer.Render(90, "plain")
	if !strings.Contains(exp, "Explored") || !strings.Contains(exp, "Packed") || !strings.Contains(exp, "ctrl+o to collapse") {
		t.Fatalf("unexpected expanded trace:\n%s", exp)
	}
	m.drawer.Toggle()

	// 2. Reply arrives via fast chunk -> typewriter reveals gradually (not sudden dump!).
	reply := "Auth middleware validates JWT tokens cleanly before forwarding requests to handlers."
	model, _ = model.Update(shellChunkMsg(reply))
	if m.state != "streaming" || m.typeTarget != reply || m.typeShown != 0 {
		t.Fatalf("expected buffered typewriter start, state=%q targetLen=%d shown=%d", m.state, len(m.typeTarget), m.typeShown)
	}
	model, _ = model.Update(typewriterTickMsg{})
	if m.typeShown <= 0 || m.typeShown >= len([]rune(reply)) {
		t.Fatalf("expected partial human typing reveal after 1 tick, got shown=%d/%d", m.typeShown, len([]rune(reply)))
	}
	act := m.liveActivityLines(90)
	if len(act) != 2 || !strings.Contains(act[0], "Writing reply") {
		t.Fatalf("expected fixed 2-line Writing reply bar, got %v", act)
	}
	if !strings.Contains(m.vp.GetContent(), "▌") {
		t.Fatalf("expected blinking typing cursor inside streaming bubble:\n%s", m.vp.GetContent())
	}

	// 3. Backend finishes while still typing -> holds pendingDone until typing ends (or Esc skips!).
	model, _ = model.Update(shellDoneMsg{answer: reply, footer: "context: 2 items · 420 vs 1.8k core (1 file · 77% smaller)"})
	if m.pendingDone == nil || m.state != "streaming" {
		t.Fatalf("expected pendingDone waiting for typewriter completion, state=%q pending=%v", m.state, m.pendingDone != nil)
	}
	model, _ = model.Update(tea.KeyPressMsg{Code: tea.KeyEsc})
	if m.state != "idle" || m.pendingDone != nil || !strings.Contains(m.lastAssistantRaw, "validates JWT") {
		t.Fatalf("expected Esc to finish typing immediately, state=%q raw=%q", m.state, m.lastAssistantRaw)
	}

	// 4. Right sidebar shows version + Knowledge cleanly without idle filler noise.
	view := m.View().Content
	if !strings.Contains(view, "v0.1.7-dev") || strings.Contains(view, "Ready — idle") || strings.Contains(view, "Ask to inspect") {
		t.Fatalf("sidebar still has stale version or idle filler:\n%s", view)
	}

	// 5. Shift+G jumps to bottom in CodeEditorModal (regression test for lowercased 'g' bug).
	ce := NewCodeEditorFromDiff(sampleMultiFileDiff, false, true, true, "ok", "reviewing_patch")
	ce.HandleKey(tea.KeyPressMsg{Code: 'G', Text: "G"})
	if ce.Scroll < 1000 {
		t.Fatalf("expected Shift+G to jump to bottom, got Scroll=%d", ce.Scroll)
	}
}
