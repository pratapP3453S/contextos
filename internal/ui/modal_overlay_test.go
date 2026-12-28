package ui

import (
	"strings"
	"testing"

	"charm.land/lipgloss/v2"
)

func TestRenderModalOverlayBoundsAndStripANSI(t *testing.T) {
	base := strings.Join([]string{
		"header line with \x1b[32mgreen\x1b[0m text",
		"chat line one",
		"chat line two",
		"composer line",
	}, "\n")
	if got := stripANSI("a\x1b[31mb\x1b[0mc"); got != "abc" {
		t.Fatalf("stripANSI = %q, want abc", got)
	}
	screen, b := RenderModalOverlay(base, "Confirm Action", "Stage 2 files?", 80, 20, "plain")
	if !b.active {
		t.Fatal("expected active modal bounds")
	}
	rows := strings.Split(screen, "\n")
	if len(rows) != 20 {
		t.Fatalf("got %d rows, want 20", len(rows))
	}
	for i, r := range rows {
		if w := lipgloss.Width(r); w != 80 {
			t.Fatalf("row %d width = %d, want 80", i, w)
		}
	}
	if !b.hitCloseOrCancel(b.closeX1, b.closeY) {
		t.Fatal("expected close button hit")
	}
	if !b.hitCloseOrCancel(b.cancelX1, b.cancelY) {
		t.Fatal("expected cancel button hit")
	}
	if !b.hitOutside(0, 0) {
		t.Fatal("expected top-left backdrop hitOutside=true")
	}
	if b.hitOutside(b.x+2, b.y+2) {
		t.Fatal("expected interior click hitOutside=false")
	}
}
