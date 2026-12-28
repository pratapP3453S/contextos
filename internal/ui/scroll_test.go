package ui

import (
	"fmt"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
)

func TestFirstUserBubbleMatchesSidebarWidth(t *testing.T) {
	m := NewShellModel(ShellConfig{Theme: "dark", Budget: 8000})
	m.width = 150
	m.height = 30
	m.state = "tree_picker" // simulates switching from /history overlay

	m.appendUser("hey can you please explain me what is pi and mom in this project shortly")
	wantMax := 150 - 34 // exact chat column width with right sidebar visible
	for i, ln := range strings.Split(m.transcript[0], "\n") {
		if w := lipgloss.Width(ln); w > wantMax {
			t.Fatalf("line %d width %d exceeds chatContentWidth %d", i, w, wantMax)
		}
	}
}

func TestShellChatScrollFocusAndWheel(t *testing.T) {
	m := NewShellModel(ShellConfig{Theme: "plain", Budget: 8000})
	m.width = 100
	m.height = 20
	m.promptHistory = []string{"first prompt", "second prompt"}
	for i := 0; i < 40; i++ {
		m.transcript = append(m.transcript, fmt.Sprintf("line %02d", i))
	}
	m.refreshViewport(true)

	if !m.vp.AtBottom() {
		t.Fatalf("expected viewport at bottom initially")
	}
	bottom := m.vp.YOffset()
	if bottom <= 0 {
		t.Fatalf("expected scrollable transcript, yOffset=%d total=%d h=%d", bottom, m.vp.TotalLineCount(), m.vp.Height())
	}

	// Mouse wheel up scrolls chat instead of modifying composer input.
	m.Update(tea.MouseWheelMsg{X: 10, Y: 5, Button: tea.MouseWheelUp})
	if m.vp.YOffset() >= bottom {
		t.Fatalf("expected mouse wheel up to decrease yOffset (%d -> %d)", bottom, m.vp.YOffset())
	}
	if m.input != "" {
		t.Fatalf("expected wheel scroll not to change prompt input, got %q", m.input)
	}
	if !m.chatFocused {
		t.Fatalf("expected chatFocused=true when scrolled away from bottom")
	}

	// Up arrow while scrolled up continues scrolling chat (does not hijack to promptHistory).
	beforeArrow := m.vp.YOffset()
	m.Update(tea.KeyPressMsg{Code: tea.KeyUp})
	if m.vp.YOffset() >= beforeArrow || m.input != "" {
		t.Fatalf("expected Up arrow while scrolled up to scroll chat; y=%d->%d input=%q", beforeArrow, m.vp.YOffset(), m.input)
	}

	// Ctrl+Down scrolls back down and End jumps cleanly to bottom, restoring prompt history focus.
	m.Update(tea.KeyPressMsg{Code: tea.KeyEnd})
	if !m.vp.AtBottom() || m.chatFocused {
		t.Fatalf("expected End to reach bottom and clear chatFocused; atBottom=%v focused=%v", m.vp.AtBottom(), m.chatFocused)
	}

	// At bottom with chat unfocused, Up arrow recalls prompt history.
	m.Update(tea.KeyPressMsg{Code: tea.KeyUp})
	if m.input != "second prompt" {
		t.Fatalf("expected Up at bottom to recall last prompt, got %q", m.input)
	}

	// View enables AltScreen and MouseModeCellMotion and renders scroll status.
	v := m.View()
	if !v.AltScreen || v.MouseMode != tea.MouseModeCellMotion {
		t.Fatalf("expected AltScreen + MouseModeCellMotion, got alt=%v mouse=%v", v.AltScreen, v.MouseMode)
	}
}
