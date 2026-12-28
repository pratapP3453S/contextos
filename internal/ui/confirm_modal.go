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

// Render renders the confirmation dialog content (framed by RenderModalOverlay).
func (c ConfirmModal) Render(width int, theme string) string {
	w := LayoutWidth(width)
	if w > 64 {
		w = 64
	}
	pal := PaletteFor(theme)
	color := ShouldUseColor(theme)

	headStyle := styleFor(pal.Primary, color).Bold(true)
	prefix := ""
	if c.Danger {
		headStyle = styleFor(pal.Error, color).Bold(true)
		prefix = "⚠ "
	}

	var sb strings.Builder
	sb.WriteString(headStyle.Render(truncate(prefix+c.Title, w)) + "\n\n")
	for _, line := range wrapText(c.Message, w) {
		sb.WriteString(truncate(line, w) + "\n")
	}
	sb.WriteString("\n")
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
	sb.WriteString(cancelLabel + "   " + confirmLabel)
	return sb.String()
}
