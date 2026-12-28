package ui

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/pratapP3453S/contextos/internal/config"
)

func TestSettingsModalSectionsValidationAndResize(t *testing.T) {
	t.Setenv("NO_COLOR", "1")
	cfg := config.Default()
	sm := NewSettingsModal(cfg, StatusBarInfo{Repo: "demo", Branch: "main", Languages: "go", Files: 5}, nil, "auto")
	sm.History = []HistorySummary{{ID: "c1", Title: "Add rate limit", Messages: 4, Tokens: 1200}}

	// Render cleanly across compact, normal, and wide widths without nested outer borders.
	for _, w := range []int{60, 90, 130} {
		out := sm.Render(w, "plain")
		if !strings.Contains(out, "Settings") || !strings.Contains(out, "General") {
			t.Fatalf("missing content at width %d:\n%s", w, out)
		}
		if strings.Contains(out, "╭") {
			t.Fatalf("unexpected nested border at width %d:\n%s", w, out)
		}
	}

	// Pressing Enter on left sidebar moves focus right instead of silently editing.
	sm.Section = 4
	sm.FocusRight = false
	sm.HandleKey(tea.KeyPressMsg{Code: tea.KeyEnter})
	if !sm.FocusRight || sm.Editing {
		t.Fatalf("expected focus right without editing, got focusRight=%v editing=%v", sm.FocusRight, sm.Editing)
	}

	// Move to Verify & Limits (index 4), edit max_reverify with invalid 9 -> rejected, then valid 3 -> auto-saves.
	sm.FieldIdx = 1
	sm.HandleKey(tea.KeyPressMsg{Code: tea.KeyEnter})
	if !sm.Editing {
		t.Fatal("expected editing mode")
	}
	sm.EditBuf = "9"
	sm.HandleKey(tea.KeyPressMsg{Code: tea.KeyEnter})
	if sm.ErrMsg == "" || !sm.Editing {
		t.Fatalf("expected validation error for max_reverify=9, got err=%q editing=%v", sm.ErrMsg, sm.Editing)
	}
	sm.EditBuf = "3"
	if act := sm.HandleKey(tea.KeyPressMsg{Code: tea.KeyEnter}); act != "save" {
		t.Fatalf("expected immediate save action, got %q", act)
	}
	if sm.Editing || sm.Cfg.MaxReverify != 3 {
		t.Fatalf("expected max_reverify=3, got %d err=%q", sm.Cfg.MaxReverify, sm.ErrMsg)
	}

	// Theme switch updates cfg.Theme.
	sm.Section = 5
	sm.FieldIdx = 3 // plain
	sm.HandleKey(tea.KeyPressMsg{Code: tea.KeyEnter})
	if sm.Cfg.Theme != "plain" {
		t.Fatalf("expected plain theme, got %q", sm.Cfg.Theme)
	}

	// Chat History delete emits action for ConfirmModal.
	sm.Section = 6
	sm.HistIdx = 0
	act := sm.HandleKey(press("x"))
	if act != "delete_chat:c1" {
		t.Fatalf("expected delete_chat:c1, got %q", act)
	}

	// Orchestrator inline role cycling (index 3).
	sm.Profiles = []config.ProviderProfile{
		{Name: "p1", Provider: "openrouter", Model: "openrouter/free"},
		{Name: "p2", Provider: "groq", Model: "llama-3.3-70b-versatile"},
	}
	sm.Section = 3
	sm.FocusRight = true
	sm.FieldIdx = 2 // "plan" (0=mode, 1=default, 2=plan)
	if a := sm.HandleKey(tea.KeyPressMsg{Code: tea.KeyEnter}); a != "orch_role_save" {
		t.Fatalf("expected orch_role_save, got %q", a)
	}
	if len(sm.Profiles[0].Roles) != 1 || sm.Profiles[0].Roles[0] != "plan" {
		t.Fatalf("expected p1 to own plan, got %+v", sm.Profiles[0].Roles)
	}
	sm.HandleKey(tea.KeyPressMsg{Code: tea.KeyEnter})
	if len(sm.Profiles[0].Roles) != 0 || len(sm.Profiles[1].Roles) != 1 || sm.Profiles[1].Roles[0] != "plan" {
		t.Fatalf("expected plan rotated to p2, got p1=%v p2=%v", sm.Profiles[0].Roles, sm.Profiles[1].Roles)
	}
}

func TestGraceBarCtrlEAndCancel(t *testing.T) {
	t.Setenv("NO_COLOR", "1")
	m := NewShellModel(ShellConfig{
		Banner:      BannerInfo{Repo: "demo", Branch: "main", Languages: "go", Files: 1},
		Theme:       "plain",
		SendGraceMs: 1500,
	})
	m.askAI("fix auth bug")
	if m.state != "send_grace" {
		t.Fatalf("expected send_grace state, got %q", m.state)
	}
	if !strings.Contains(m.View().Content, "Holding before send") {
		t.Fatalf("missing grace bar in view:\n%s", m.View().Content)
	}
	// Ctrl+E holds before AI call and restores prompt into composer.
	var model tea.Model = m
	model, _ = model.Update(tea.KeyPressMsg{Code: 'e', Mod: tea.ModCtrl})
	if m.state != "idle" || m.input != "fix auth bug" {
		t.Fatalf("expected idle + restored prompt, got state=%q input=%q", m.state, m.input)
	}
	// Esc cancels before sending.
	m.askAI("another prompt")
	model, _ = model.Update(tea.KeyPressMsg{Code: tea.KeyEsc})
	if m.state != "idle" {
		t.Fatalf("expected idle after esc during grace, got %q", m.state)
	}
}
