package ui

import (
	"os"

	"charm.land/lipgloss/v2"
)

// Palette holds the minimal color set.
type Palette struct {
	Primary string
	Success string
	Warning string
	Error   string
	Muted   string
	Border  string
}

// PaletteFor returns the palette for a theme (auto/dark/light/plain).
func PaletteFor(theme string) Palette {
	switch theme {
	case "light":
		return Palette{Primary: "#4f46e5", Success: "#15803d", Warning: "#b45309", Error: "#b91c1c", Muted: "#6b7280", Border: "#9ca3af"}
	case "plain":
		return Palette{Primary: "", Success: "", Warning: "", Error: "", Muted: "", Border: ""}
	default: // auto / dark
		return Palette{Primary: "#818cf8", Success: "#4ade80", Warning: "#fbbf24", Error: "#f87171", Muted: "#9ca3af", Border: "#4b5563"}
	}
}

// IsTTY reports whether stdout is a character device (terminal).
func IsTTY() bool {
	fi, err := os.Stdout.Stat()
	if err != nil {
		return false
	}
	return fi.Mode()&os.ModeCharDevice != 0
}

// ShouldUseColor reports whether ANSI color should be used.
func ShouldUseColor(theme string) bool {
	if theme == "plain" || os.Getenv("NO_COLOR") != "" || !IsTTY() {
		return false
	}
	return true
}

// LayoutWidth clamps a terminal width to a readable range.
func LayoutWidth(termWidth int) int {
	if termWidth <= 0 {
		return 80
	}
	if termWidth < 40 {
		return 40
	}
	if termWidth > 120 {
		return 120
	}
	return termWidth
}

// Breakpoint returns "compact", "normal" or "wide".
func Breakpoint(w int) string {
	if w < 72 {
		return "compact"
	}
	if w <= 110 {
		return "normal"
	}
	return "wide"
}

func styleFor(colorHex string, color bool) lipgloss.Style {
	s := lipgloss.NewStyle()
	if color && colorHex != "" {
		s = s.Foreground(lipgloss.Color(colorHex))
	}
	return s
}
