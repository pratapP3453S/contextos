package ui

import (
	"os"

	"charm.land/lipgloss/v2"
)

// Palette holds the minimal color set (emerald + charcoal dark theme matching cos-web).
type Palette struct {
	Primary   string
	Success   string
	Warning   string
	Error     string
	Muted     string
	Border    string
	Text      string
	Surface   string
	Highlight string
}

// PaletteFor returns the palette for a theme (auto/dark/light/plain).
func PaletteFor(theme string) Palette {
	switch theme {
	case "light":
		return Palette{
			Primary: "#059669", Success: "#15803d", Warning: "#b45309", Error: "#b91c1c",
			Muted: "#64748b", Border: "#cbd5e1", Text: "#0f172a", Surface: "#f1f5f9", Highlight: "#d1fae5",
		}
	case "plain":
		return Palette{}
	default: // auto / dark
		return Palette{
			Primary: "#00e57a", Success: "#34d399", Warning: "#fbbf24", Error: "#f87171",
			Muted: "#8b949e", Border: "#2d3733", Text: "#f3f5f4", Surface: "#111714", Highlight: "#142a1f",
		}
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
