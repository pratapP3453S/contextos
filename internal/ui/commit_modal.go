package ui

import (
	"fmt"
	"strings"

	tea "charm.land/bubbletea/v2"
)

// CommitFileItem represents one selectable changed file inside the /commit modal.
type CommitFileItem struct {
	Path      string
	Sensitive bool
	Selected  bool
}

// CommitModal lets the user pick exactly which files to stage, review/edit the
// commit message & auto-captured intents, and commit without extra AI calls.
type CommitModal struct {
	Files     []CommitFileItem
	Cursor    int
	Message   string
	Intent    string
	EditField string // "" | "message" | "intent"
	EditBuf   string
	ErrMsg    string
}

// NewCommitModal builds a commit staging modal with safe files pre-checked and
// sensitive files (.env, *.key, etc.) safely UNCHECKED by default.
func NewCommitModal(files []CommitFileItem, defaultMsg, defaultIntent string) *CommitModal {
	return &CommitModal{
		Files:   files,
		Message: defaultMsg,
		Intent:  defaultIntent,
	}
}

// SelectedPaths returns the checked relative file paths.
func (c *CommitModal) SelectedPaths() []string {
	var out []string
	for _, f := range c.Files {
		if f.Selected {
			out = append(out, f.Path)
		}
	}
	return out
}

// HandleKey handles navigation, checkboxes, editing, and confirm/cancel.
// Returns "", "close", or "confirm".
func (c *CommitModal) HandleKey(msg tea.KeyPressMsg) string {
	key := strings.ToLower(msg.String())
	text := msg.Key().Text
	c.ErrMsg = ""

	if c.EditField != "" {
		switch key {
		case "esc":
			c.EditField = ""
			c.EditBuf = ""
		case "backspace":
			c.EditBuf = dropLastRune(c.EditBuf)
		case "enter":
			if c.EditField == "message" {
				c.Message = strings.TrimSpace(c.EditBuf)
			} else {
				c.Intent = strings.TrimSpace(c.EditBuf)
			}
			c.EditField = ""
			c.EditBuf = ""
		default:
			if text != "" {
				c.EditBuf += text
			}
		}
		return ""
	}

	switch key {
	case "esc":
		return "close"
	case "up", "k":
		if c.Cursor > 0 {
			c.Cursor--
		}
	case "down", "j":
		if c.Cursor < len(c.Files)-1 {
			c.Cursor++
		}
	case "space", " ":
		if c.Cursor >= 0 && c.Cursor < len(c.Files) {
			c.Files[c.Cursor].Selected = !c.Files[c.Cursor].Selected
		}
	case "a":
		// Toggle all SAFE files (never force-selects sensitive files).
		allSafeOn := true
		for _, f := range c.Files {
			if !f.Sensitive && !f.Selected {
				allSafeOn = false
				break
			}
		}
		for i := range c.Files {
			if !c.Files[i].Sensitive {
				c.Files[i].Selected = !allSafeOn
			}
		}
	case "m":
		c.EditField = "message"
		c.EditBuf = c.Message
	case "i":
		c.EditField = "intent"
		c.EditBuf = c.Intent
	case "enter":
		if len(c.SelectedPaths()) == 0 {
			c.ErrMsg = "select at least one file with Space"
			return ""
		}
		if strings.TrimSpace(c.Message) == "" {
			c.ErrMsg = "commit message is required (press m to edit)"
			return ""
		}
		return "confirm"
	}
	return ""
}

// Render renders the responsive checkbox commit modal.
func (c *CommitModal) Render(width int, theme string) string {
	w := LayoutWidth(width)
	if w > 76 {
		w = 76
	}
	inner := w - 4
	if inner < 24 {
		inner = 24
	}
	pal := PaletteFor(theme)
	color := ShouldUseColor(theme)
	border := styleFor(pal.Primary, color)
	muted := styleFor(pal.Muted, color)

	title := truncate(fmt.Sprintf("Save Point / Commit (%d/%d selected)", len(c.SelectedPaths()), len(c.Files)), inner)
	var sb strings.Builder
	sb.WriteString(border.Render("╭─ "+title+" "+strings.Repeat("─", maxInt(0, w-4-lipglossWidth(title)))+"╮") + "\n")
	if len(c.Files) == 0 {
		sb.WriteString(border.Render("│ ") + padRight("No changed files.", inner) + border.Render(" │") + "\n")
	} else {
		shown := c.Files
		start := 0
		if c.Cursor >= 8 {
			start = c.Cursor - 7
		}
		end := start + 8
		if end > len(shown) {
			end = len(shown)
		}
		for i := start; i < end; i++ {
			f := shown[i]
			ptr := "  "
			if i == c.Cursor {
				ptr = "▸ "
			}
			box := "[ ]"
			if f.Selected {
				box = "[x]"
			}
			warn := ""
			if f.Sensitive {
				warn = " !secret"
			}
			line := fmt.Sprintf("%s%s %s%s", ptr, box, f.Path, warn)
			sb.WriteString(border.Render("│ ") + padRight(truncate(line, inner), inner) + border.Render(" │") + "\n")
		}
	}
	sb.WriteString(border.Render("├"+strings.Repeat("─", w-2)+"┤") + "\n")
	msgVal := c.Message
	if c.EditField == "message" {
		msgVal = c.EditBuf + "▏"
	}
	intVal := c.Intent
	if c.EditField == "intent" {
		intVal = c.EditBuf + "▏"
	}
	if intVal == "" {
		intVal = "(none — press i to add)"
	}
	sb.WriteString(border.Render("│ ") + padRight(truncate("Message [m]: "+msgVal, inner), inner) + border.Render(" │") + "\n")
	sb.WriteString(border.Render("│ ") + padRight(truncate("Intent  [i]: "+strings.ReplaceAll(intVal, "\n", " · "), inner), inner) + border.Render(" │") + "\n")
	if c.ErrMsg != "" {
		sb.WriteString(border.Render("│ ") + padRight(truncate("error: "+c.ErrMsg, inner), inner) + border.Render(" │") + "\n")
	}
	sb.WriteString(border.Render("╰"+strings.Repeat("─", w-2)+"╯") + "\n")
	sb.WriteString(muted.Render(truncate("↑/↓ move · space toggle · a all safe · m msg · i intent · enter commit · esc cancel", w)))
	return sb.String()
}
