package ui

import (
	"strings"

	tea "charm.land/bubbletea/v2"
)

// ConfirmModal is the shared confirmation dialog used across all TUI views.
// Default focus is always Cancel so accidental Enter never confirms a destructive action.
type ConfirmModal struct {
	Title       string
	Message     string
	ConfirmText string
	Danger      bool
	FocusCancel bool
}

// NewConfirmModal creates a confirm modal with Cancel focused by default.
func NewConfirmModal(title, message string, danger bool) ConfirmModal {
	label := "Confirm"
	if danger {
		label = "Delete"
	}
	return ConfirmModal{
		Title:       title,
		Message:     message,
		ConfirmText: label,
		Danger:      danger,
		FocusCancel: true,
	}
}

// HandleKey updates focus and returns (confirmed, closed).
func (c *ConfirmModal) HandleKey(msg tea.KeyPressMsg) (confirmed bool, closed bool) {
	key := strings.ToLower(msg.String())
	switch key {
	case "left", "right", "tab", "h", "l":
		c.FocusCancel = !c.FocusCancel
		return false, false
	case "esc", "n":
		return false, true
	case "y":
		return true, true
	case "enter":
		if c.FocusCancel {
			return false, true
		}
		return true, true
	}
	return false, false
}

// Render renders the modal cleanly at any terminal width.
func (c ConfirmModal) Render(width int, theme string) string {
	w := LayoutWidth(width)
	if w > 64 {
		w = 64
	}
	inner := w - 4
	if inner < 16 {
		inner = 16
	}
	pal := PaletteFor(theme)
	color := ShouldUseColor(theme)

	title := truncate(c.Title, inner)
	topFill := w - 4 - lipglossWidth(title)
	if topFill < 0 {
		topFill = 0
	}
	borderColor := pal.Primary
	if c.Danger {
		borderColor = pal.Error
	}
	border := styleFor(borderColor, color)

	var sb strings.Builder
	sb.WriteString(border.Render("╭─ "+title+" "+strings.Repeat("─", topFill)+"╮") + "\n")
	for _, line := range wrapText(c.Message, inner) {
		sb.WriteString(border.Render("│ ") + padRight(truncate(line, inner), inner) + border.Render(" │") + "\n")
	}
	cancelLabel := "[ Cancel ]"
	confirmLabel := "[ " + c.ConfirmText + " ]"
	if c.FocusCancel {
		cancelLabel = styleFor(pal.Primary, color).Bold(true).Render("▸ " + cancelLabel)
		confirmLabel = "  " + confirmLabel
	} else {
		cancelLabel = "  " + cancelLabel
		hl := pal.Primary
		if c.Danger {
			hl = pal.Error
		}
		confirmLabel = styleFor(hl, color).Bold(true).Render("▸ " + confirmLabel)
	}
	btnLine := cancelLabel + "   " + confirmLabel
	visLen := lipglossWidth("  [ Cancel ]     [ " + c.ConfirmText + " ]")
	pad := inner - visLen
	if pad < 0 {
		pad = 0
	}
	sb.WriteString(border.Render("│ ") + btnLine + strings.Repeat(" ", pad) + border.Render(" │") + "\n")
	sb.WriteString(border.Render("╰" + strings.Repeat("─", w-2) + "╯"))
	return sb.String()
}
