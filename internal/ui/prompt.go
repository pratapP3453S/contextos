package ui

import (
	"bufio"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/huh/v2"
	"charm.land/lipgloss/v2"
)

// PromptOption is one choice in a reusable single- or multi-choice prompt.
type PromptOption struct {
	Label       string
	Value       string
	Description string
	Selected    bool
}

// PromptConfig configures PromptConfirm, PromptSelect, and PromptMultiSelect.
// It automatically picks a rich Charm huh/v2 prompt in real TTYs, a clean
// plain-text fallback when In is injected (tests/pipes), and safe non-blocking
// defaults when non-interactive.
type PromptConfig struct {
	Title      string
	Message    string
	YesLabel   string
	NoLabel    string
	DefaultYes bool
	AutoYes    bool
	In         io.Reader
	Out        io.Writer
}

func (c PromptConfig) out() io.Writer {
	if c.Out != nil {
		return c.Out
	}
	return os.Stdout
}

func (c PromptConfig) isRealTTY() bool {
	if c.In != nil {
		return false
	}
	fi, err := os.Stdin.Stat()
	return err == nil && fi.Mode()&os.ModeCharDevice != 0 && IsTTY()
}

// PromptConfirm asks a smart Yes/No permission question.
// Returns (allowed, prompted). Never hangs in non-TTY scripts or CI.
func PromptConfirm(cfg PromptConfig) (allowed bool, prompted bool) {
	if cfg.AutoYes {
		return true, false
	}
	yes := cfg.YesLabel
	if yes == "" {
		yes = "Yes"
	}
	no := cfg.NoLabel
	if no == "" {
		no = "No"
	}
	if cfg.isRealTTY() {
		val := cfg.DefaultYes
		form := huh.NewForm(huh.NewGroup(
			huh.NewConfirm().
				Title(cfg.Title).
				Description(cfg.Message).
				Affirmative(yes).
				Negative(no).
				Value(&val),
		)).WithOutput(cfg.out())
		if err := form.Run(); err != nil {
			return false, true
		}
		return val, true
	}
	if cfg.In == nil {
		return cfg.DefaultYes, false
	}
	hint := "[y/N]"
	if cfg.DefaultYes {
		hint = "[Y/n]"
	}
	prompt := cfg.Title
	if cfg.Message != "" {
		prompt = cfg.Title + " — " + cfg.Message
	}
	fmt.Fprintf(cfg.out(), "%s %s: ", prompt, hint)
	line, _ := bufio.NewReader(cfg.In).ReadString('\n')
	ans := strings.ToLower(strings.TrimSpace(line))
	if ans == "" {
		return cfg.DefaultYes, true
	}
	return ans == "y" || ans == "yes", true
}

// PromptSelect asks the user to pick one option from a list.
func PromptSelect(cfg PromptConfig, options []PromptOption) (string, bool) {
	if len(options) == 0 {
		return "", false
	}
	defaultVal := options[0].Value
	for _, o := range options {
		if o.Selected {
			defaultVal = o.Value
			break
		}
	}
	if cfg.isRealTTY() {
		opts := make([]huh.Option[string], 0, len(options))
		for _, o := range options {
			label := o.Label
			if o.Description != "" {
				label += " — " + o.Description
			}
			opts = append(opts, huh.NewOption(label, o.Value))
		}
		val := defaultVal
		form := huh.NewForm(huh.NewGroup(
			huh.NewSelect[string]().
				Title(cfg.Title).
				Description(cfg.Message).
				Options(opts...).
				Value(&val),
		)).WithOutput(cfg.out())
		if err := form.Run(); err != nil {
			return "", false
		}
		return val, true
	}
	if cfg.In == nil {
		return defaultVal, false
	}
	out := cfg.out()
	fmt.Fprintf(out, "%s\n", cfg.Title)
	for i, o := range options {
		desc := ""
		if o.Description != "" {
			desc = " — " + o.Description
		}
		fmt.Fprintf(out, "  %d) %s%s\n", i+1, o.Label, desc)
	}
	fmt.Fprintf(out, "Choose [1-%d]: ", len(options))
	line, _ := bufio.NewReader(cfg.In).ReadString('\n')
	ans := strings.TrimSpace(line)
	if ans == "" {
		return defaultVal, true
	}
	idx, err := strconv.Atoi(ans)
	if err != nil || idx < 1 || idx > len(options) {
		return "", false
	}
	return options[idx-1].Value, true
}

// PromptMultiSelect asks the user to pick zero or more options (checkboxes).
// In plain fallback mode, users enter numbers like "1,3", "all", "none", or Enter for defaults.
func PromptMultiSelect(cfg PromptConfig, options []PromptOption) ([]string, bool) {
	if len(options) == 0 {
		return nil, false
	}
	var defaults []string
	for _, o := range options {
		if o.Selected {
			defaults = append(defaults, o.Value)
		}
	}
	if cfg.AutoYes {
		return defaults, false
	}
	if cfg.isRealTTY() {
		opts := make([]huh.Option[string], 0, len(options))
		for _, o := range options {
			label := o.Label
			if o.Description != "" {
				label += " — " + o.Description
			}
			opts = append(opts, huh.NewOption(label, o.Value))
		}
		selected := append([]string(nil), defaults...)
		form := huh.NewForm(huh.NewGroup(
			huh.NewMultiSelect[string]().
				Title(cfg.Title).
				Description(cfg.Message).
				Options(opts...).
				Value(&selected),
		)).WithOutput(cfg.out())
		if err := form.Run(); err != nil {
			return nil, false
		}
		return selected, true
	}
	if cfg.In == nil {
		return defaults, false
	}
	out := cfg.out()
	fmt.Fprintf(out, "%s\n", cfg.Title)
	for i, o := range options {
		mark := "[ ]"
		if o.Selected {
			mark = "[x]"
		}
		desc := ""
		if o.Description != "" {
			desc = " — " + o.Description
		}
		fmt.Fprintf(out, "  %d) %s %s%s\n", i+1, mark, o.Label, desc)
	}
	fmt.Fprint(out, "Select (e.g. 1,3 / all / none / Enter for default): ")
	line, _ := bufio.NewReader(cfg.In).ReadString('\n')
	ans := strings.ToLower(strings.TrimSpace(line))
	if ans == "" {
		return defaults, true
	}
	if ans == "none" {
		return nil, true
	}
	if ans == "all" {
		all := make([]string, 0, len(options))
		for _, o := range options {
			all = append(all, o.Value)
		}
		return all, true
	}
	seen := map[int]bool{}
	var picked []string
	for _, tok := range strings.FieldsFunc(ans, func(r rune) bool { return r == ',' || r == ' ' }) {
		idx, err := strconv.Atoi(tok)
		if err != nil || idx < 1 || idx > len(options) || seen[idx] {
			continue
		}
		seen[idx] = true
		picked = append(picked, options[idx-1].Value)
	}
	return picked, true
}

// ChoiceModal is the reusable rounded TUI dialog for single- and multi-choice
// permission prompts inside ShellModel (matches ConfirmModal & macOS theme).
type ChoiceModal struct {
	Title   string
	Message string
	Options []PromptOption
	Multi   bool
	Cursor  int
}

// NewChoiceModal creates a reusable single- or multi-choice modal.
func NewChoiceModal(title, message string, options []PromptOption, multi bool) ChoiceModal {
	copied := make([]PromptOption, len(options))
	copy(copied, options)
	return ChoiceModal{Title: title, Message: message, Options: copied, Multi: multi}
}

// HandleKey navigates, toggles checkboxes (multi mode), quick-picks 1..9, and
// returns (selectedValues, done, cancelled).
func (m *ChoiceModal) HandleKey(msg tea.KeyPressMsg) (selected []string, done bool, cancelled bool) {
	if len(m.Options) == 0 {
		return nil, true, true
	}
	key := strings.ToLower(msg.String())
	switch key {
	case "esc":
		return nil, true, true
	case "up", "k":
		if m.Cursor > 0 {
			m.Cursor--
		}
		return nil, false, false
	case "down", "j":
		if m.Cursor < len(m.Options)-1 {
			m.Cursor++
		}
		return nil, false, false
	case " ", "space":
		if m.Multi {
			m.Options[m.Cursor].Selected = !m.Options[m.Cursor].Selected
		}
		return nil, false, false
	case "enter":
		if !m.Multi {
			return []string{m.Options[m.Cursor].Value}, true, false
		}
		return m.SelectedValues(), true, false
	default:
		if len(key) == 1 && key[0] >= '1' && key[0] <= '9' {
			idx := int(key[0] - '1')
			if idx < len(m.Options) {
				m.Cursor = idx
				if m.Multi {
					m.Options[idx].Selected = !m.Options[idx].Selected
				} else {
					return []string{m.Options[idx].Value}, true, false
				}
			}
		}
	}
	return nil, false, false
}

// SelectedValues returns all currently checked option values.
func (m ChoiceModal) SelectedValues() []string {
	var out []string
	for _, o := range m.Options {
		if o.Selected {
			out = append(out, o.Value)
		}
	}
	return out
}

// Render renders ChoiceModal cleanly inside a rounded emerald card.
func (m ChoiceModal) Render(width int, theme string) string {
	w := LayoutWidth(width)
	if w > 68 {
		w = 68
	}
	inner := w - 4
	if inner < 20 {
		inner = 20
	}
	pal := PaletteFor(theme)
	useColor := ShouldUseColor(theme)

	var lines []string
	lines = append(lines, styleFor(pal.Primary, useColor).Bold(true).Render(truncate(m.Title, inner)))
	if m.Message != "" {
		for _, ln := range wrapText(m.Message, inner) {
			lines = append(lines, styleFor(pal.Muted, useColor).Render(ln))
		}
	}
	lines = append(lines, "")
	for i, o := range m.Options {
		ptr := "  "
		if i == m.Cursor {
			ptr = "▸ "
		}
		prefix := ptr
		if m.Multi {
			box := "[ ]"
			if o.Selected {
				box = "[x]"
			}
			prefix = ptr + box + " "
		}
		text := prefix + o.Label
		if o.Description != "" {
			text += " — " + o.Description
		}
		text = truncate(text, inner)
		if i == m.Cursor && useColor {
			lines = append(lines, lipgloss.NewStyle().
				Width(inner).
				Background(lipgloss.Color(pal.Highlight)).
				Foreground(lipgloss.Color(pal.Primary)).
				Bold(true).
				Render(text))
		} else {
			lines = append(lines, text)
		}
	}
	hint := "↑/↓ move · enter select · esc cancel"
	if m.Multi {
		hint = "↑/↓ move · space toggle · enter confirm · esc cancel"
	}
	lines = append(lines, "", styleFor(pal.Muted, useColor).Render(truncate(hint, inner)))

	body := strings.Join(lines, "\n")
	if !useColor {
		return "╭─ " + truncate(m.Title, inner) + " ─╮\n" + body + "\n╰" + strings.Repeat("─", maxInt(w-2, 4)) + "╯"
	}
	return lipgloss.NewStyle().
		Width(w-2).
		Padding(0, 1).
		Border(lipgloss.RoundedBorder()).
		BorderForeground(lipgloss.Color(pal.Primary)).
		Background(lipgloss.Color(pal.Surface)).
		Render(body)
}
