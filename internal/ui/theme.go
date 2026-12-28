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
			Primary: "#23e08a", Success: "#3ee59c", Warning: "#f6c453", Error: "#ff6b6b",
			Muted: "#7d9188", Border: "#1f332b", Text: "#e9f2ec", Surface: "#0e1a15", Highlight: "#123326",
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
	if theme == "plain" || os.Getenv("NO_COLOR") != "" {
		return false
	}
	if os.Getenv("CLICOLOR_FORCE") == "1" || os.Getenv("COS_FORCE_COLOR") == "1" {
		return true
	}
	return IsTTY()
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
