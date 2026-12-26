package ui

import (
	"bytes"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
)

func TestPromptHelpersFallback(t *testing.T) {
	var out bytes.Buffer
	ok, prompted := PromptConfirm(PromptConfig{
		Title: "Update .gitignore?",
		In:    strings.NewReader("y\n"),
		Out:   &out,
	})
	if !ok || !prompted {
		t.Fatalf("expected (true, true), got (%v, %v)", ok, prompted)
	}

	// Non-interactive (In == nil in headless tests) returns safe default immediately.
	ok2, prompted2 := PromptConfirm(PromptConfig{Title: "Silent?", DefaultYes: false, Out: &out})
	if ok2 || prompted2 {
		t.Fatalf("expected (false, false), got (%v, %v)", ok2, prompted2)
	}

	opts := []PromptOption{
		{Label: "Gemini", Value: "gemini", Selected: true},
		{Label: "OpenRouter", Value: "openrouter"},
		{Label: "Groq", Value: "groq"},
	}
	val, selOK := PromptSelect(PromptConfig{Title: "Pick provider", In: strings.NewReader("2\n"), Out: &out}, opts)
	if !selOK || val != "openrouter" {
		t.Fatalf("expected openrouter, got %q (%v)", val, selOK)
	}

	vals, multiOK := PromptMultiSelect(PromptConfig{Title: "Pick roles", In: strings.NewReader("1,3\n"), Out: &out}, opts)
	if !multiOK || len(vals) != 2 || vals[0] != "gemini" || vals[1] != "groq" {
		t.Fatalf("expected [gemini groq], got %v (%v)", vals, multiOK)
	}
}

func TestChoiceModalSingleAndMulti(t *testing.T) {
	t.Setenv("NO_COLOR", "1")
	opts := []PromptOption{
		{Label: "Ignore index.db", Value: "db", Selected: true},
		{Label: "Ignore cache/", Value: "cache"},
	}
	cm := NewChoiceModal("Gitignore entries", "Choose what to ignore:", opts, true)
	cm.HandleKey(tea.KeyPressMsg{Code: tea.KeyDown})
	cm.HandleKey(press(" "))
	sel, done, cancelled := cm.HandleKey(tea.KeyPressMsg{Code: tea.KeyEnter})
	if !done || cancelled || len(sel) != 2 {
		t.Fatalf("expected 2 selected values, got sel=%v done=%v cancelled=%v", sel, done, cancelled)
	}
	if !strings.Contains(cm.Render(80, "plain"), "Ignore index.db") {
		t.Fatal("render missing option label")
	}

	sm := NewChoiceModal("Choose mode", "", opts, false)
	sel2, done2, _ := sm.HandleKey(press("2"))
	if !done2 || len(sel2) != 1 || sel2[0] != "cache" {
		t.Fatalf("expected quick-pick cache, got %v done=%v", sel2, done2)
	}
}
