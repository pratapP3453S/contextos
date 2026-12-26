package ui

import (
	"fmt"
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/pratapP3453S/contextos/internal/config"
	"github.com/pratapP3453S/contextos/internal/orchestrator"
)

// SettingsSections lists the sidebar categories inside `/setting`.
var SettingsSections = []string{
	"General",
	"Profile",
	"AI & API Keys",
	"Orchestrator",
	"Verify & Limits",
	"Theme",
	"Chat History",
}

// HistorySummary is one row displayed inside Settings -> Chat History.
type HistorySummary struct {
	ID       string
	Title    string
	Branch   string
	Model    string
	Tokens   int64
	Messages int
}

// SettingsModal renders the split left-sidebar / right-detail settings modal.
type SettingsModal struct {
	Section    int // index into SettingsSections
	FieldIdx   int // focused field within active section
	Editing    bool
	EditBuf    string
	Cfg        config.Config
	RepoInfo   StatusBarInfo
	MCPHosts   []string
	RuleFiles  []string
	Profiles   []config.ProviderProfile
	History    []HistorySummary
	HistIdx    int
	OrchMode   string
	Notice     string
	ErrMsg     string
	Dirty      bool
	FocusRight bool
}

// NewSettingsModal initializes the settings modal from live shell state.
func NewSettingsModal(cfg config.Config, info StatusBarInfo, profiles []config.ProviderProfile, orchMode string) *SettingsModal {
	return &SettingsModal{
		Cfg:      cfg,
		RepoInfo: info,
		Profiles: profiles,
		OrchMode: orchMode,
	}
}

// HandleKey processes navigation and editing inside SettingsModal.
// Returns action strings for the shell: "", "close", "save", "open_providers",
// "jump_chat:<id>", "delete_chat:<id>", "orch_toggle".
func (s *SettingsModal) HandleKey(msg tea.KeyPressMsg) string {
	key := strings.ToLower(msg.String())
	text := msg.Key().Text
	s.ErrMsg = ""

	if s.Editing {
		switch key {
		case "esc":
			s.Editing = false
			s.EditBuf = ""
		case "backspace":
			s.EditBuf = dropLastRune(s.EditBuf)
		case "enter":
			if err := s.applyEditField(); err != nil {
				s.ErrMsg = err.Error()
				return ""
			}
			s.Editing = false
			s.EditBuf = ""
			s.Dirty = true
			s.Notice = "Updated (press s to save)"
		default:
			if text != "" {
				s.EditBuf += text
			}
		}
		return ""
	}

	switch key {
	case "esc":
		return "close"
	case "tab":
		s.FocusRight = !s.FocusRight
		return ""
	case "left":
		s.FocusRight = false
		return ""
	case "right":
		s.FocusRight = true
		return ""
	case "s":
		s.Dirty = false
		s.Notice = "Saved settings"
		return "save"
	case "up", "k":
		if !s.FocusRight {
			if s.Section > 0 {
				s.Section--
				s.FieldIdx = 0
			}
		} else {
			s.moveRight(-1)
		}
		return ""
	case "down", "j":
		if !s.FocusRight {
			if s.Section < len(SettingsSections)-1 {
				s.Section++
				s.FieldIdx = 0
			}
		} else {
			s.moveRight(1)
		}
		return ""
	case "x":
		if SettingsSections[s.Section] == "Chat History" && s.HistIdx >= 0 && s.HistIdx < len(s.History) {
			return "delete_chat:" + s.History[s.HistIdx].ID
		}
	case "enter":
		return s.activateSection()
	}
	return ""
}

func (s *SettingsModal) moveRight(delta int) {
	switch SettingsSections[s.Section] {
	case "Chat History":
		if len(s.History) == 0 {
			return
		}
		next := s.HistIdx + delta
		if next >= 0 && next < len(s.History) {
			s.HistIdx = next
		}
	case "Verify & Limits":
		next := s.FieldIdx + delta
		if next >= 0 && next <= 4 {
			s.FieldIdx = next
		}
	case "Profile":
		s.FieldIdx = 0
	case "Theme":
		next := s.FieldIdx + delta
		if next >= 0 && next <= 3 {
			s.FieldIdx = next
		}
	case "Orchestrator":
		maxIdx := len(orchestrator.ValidRoles)
		next := s.FieldIdx + delta
		if next >= 0 && next <= maxIdx {
			s.FieldIdx = next
		}
	}
}

func (s *SettingsModal) activateSection() string {
	switch SettingsSections[s.Section] {
	case "AI & API Keys":
		return "open_providers"
	case "Orchestrator":
		if !s.FocusRight || s.FieldIdx == 0 {
			if s.OrchMode == "auto" {
				s.OrchMode = "off"
			} else {
				s.OrchMode = "auto"
			}
			s.Notice = "Orchestrator: " + s.OrchMode
			return "orch_toggle"
		}
		roleIdx := s.FieldIdx - 1
		if roleIdx < 0 || roleIdx >= len(orchestrator.ValidRoles) {
			return ""
		}
		if len(s.Profiles) == 0 {
			s.Notice = "No saved profiles yet — add one in AI & API Keys"
			return ""
		}
		role := orchestrator.ValidRoles[roleIdx]
		s.cycleProfileForRole(role)
		return "orch_role_save"
	case "Theme":
		themes := []string{"auto", "dark", "light", "plain"}
		if s.FieldIdx >= 0 && s.FieldIdx < len(themes) {
			s.Cfg.Theme = themes[s.FieldIdx]
			s.Dirty = true
			s.Notice = "Theme: " + s.Cfg.Theme + " (press s to save)"
		}
		return ""
	case "Profile":
		s.Editing = true
		s.EditBuf = s.Cfg.UserName
		return ""
	case "Verify & Limits":
		switch s.FieldIdx {
		case 0:
			s.Editing = true
			s.EditBuf = strconv.Itoa(s.Cfg.TokenBudget)
		case 1:
			s.Editing = true
			s.EditBuf = strconv.Itoa(s.Cfg.MaxReverify)
		case 2:
			s.Editing = true
			s.EditBuf = strconv.Itoa(s.Cfg.SendGraceMs)
		case 3:
			if s.Cfg.PromptEnhancer == "auto" {
				s.Cfg.PromptEnhancer = "off"
			} else {
				s.Cfg.PromptEnhancer = "auto"
			}
			s.Dirty = true
			s.Notice = "Prompt enhancer: " + s.Cfg.PromptEnhancer
		case 4:
			s.Cfg.SemanticVerify = !s.Cfg.SemanticVerify
			s.Dirty = true
			s.Notice = fmt.Sprintf("Semantic verify: %v", s.Cfg.SemanticVerify)
		}
		return ""
	case "Chat History":
		if s.HistIdx >= 0 && s.HistIdx < len(s.History) {
			return "jump_chat:" + s.History[s.HistIdx].ID
		}
	}
	return ""
}

func (s *SettingsModal) applyEditField() error {
	val := strings.TrimSpace(s.EditBuf)
	switch SettingsSections[s.Section] {
	case "Profile":
		s.Cfg.UserName = val
		return nil
	case "Verify & Limits":
		switch s.FieldIdx {
		case 0:
			n, err := strconv.Atoi(val)
			if err != nil || n < 500 {
				return fmt.Errorf("token_budget must be >= 500")
			}
			s.Cfg.TokenBudget = n
		case 1:
			n, err := strconv.Atoi(val)
			if err != nil || n < 0 || n > 5 {
				return fmt.Errorf("max_reverify must be 0..5")
			}
			s.Cfg.MaxReverify = n
		case 2:
			n, err := strconv.Atoi(val)
			if err != nil || n < 0 || n > 10000 {
				return fmt.Errorf("send_grace_ms must be 0..10000")
			}
			s.Cfg.SendGraceMs = n
		}
	}
	return nil
}

// Render draws the responsive split Settings modal (left sidebar + right detail panel).
func (s *SettingsModal) Render(width int, theme string) string {
	w := LayoutWidth(width)
	if w < 44 {
		w = 44
	}
	pal := PaletteFor(theme)
	color := ShouldUseColor(theme)
	border := styleFor(pal.Primary, color)
	muted := styleFor(pal.Muted, color)
	active := styleFor(pal.Primary, color).Bold(true)

	title := "Settings"
	inner := w - 4
	if inner < 24 {
		inner = 24
	}
	detailLines := s.renderDetail(inner)

	if w < 80 {
		// Stacked narrow layout: compact category bar above detail panel.
		var sb strings.Builder
			sb.WriteString(border.Render("╭─ "+truncate(title, inner)+" "+strings.Repeat("─", maxInt(0, w-4-lipglossWidth(truncate(title, inner))))+"╮") + "\n")
		cur := SettingsSections[s.Section]
		nav := fmt.Sprintf("[%d/%d] %s  (↑/↓ section · tab panel)", s.Section+1, len(SettingsSections), cur)
		sb.WriteString(border.Render("│ ") + active.Render(padRight(truncate(nav, inner), inner)) + border.Render(" │") + "\n")
		sb.WriteString(border.Render("├" + strings.Repeat("─", w-2) + "┤\n"))
		for _, dl := range detailLines {
			sb.WriteString(border.Render("│ ") + padRight(truncate(dl, inner), inner) + border.Render(" │") + "\n")
		}
		sb.WriteString(s.renderFooterLine(w, inner, border, muted))
		return sb.String()
	}

	// Wide split layout: left sidebar (20 cols) + right detail panel.
	leftW := 20
	rightW := w - leftW - 5 // borders + divider
	if rightW < 30 {
		rightW = 30
	}
	detailLines = s.renderDetail(rightW)
	rows := len(SettingsSections)
	if len(detailLines) > rows {
		rows = len(detailLines)
	}
	if rows < 8 {
		rows = 8
	}

	topFill := maxInt(0, w-len(title)-17)
	var sb strings.Builder
	sb.WriteString(border.Render("╭─ "+title+" "+strings.Repeat("─", topFill)+" [esc] close ─╮") + "\n")
	for i := 0; i < rows; i++ {
		var left string
		if i < len(SettingsSections) {
			name := SettingsSections[i]
			if i == s.Section {
				left = active.Render(padRight(truncate("▸ "+name, leftW), leftW))
			} else {
				left = muted.Render(padRight(truncate("  "+name, leftW), leftW))
			}
		} else {
			left = strings.Repeat(" ", leftW)
		}
		var right string
		if i < len(detailLines) {
			right = padRight(truncate(detailLines[i], rightW), rightW)
		} else {
			right = strings.Repeat(" ", rightW)
		}
		sb.WriteString(border.Render("│ ") + left + border.Render(" │ ") + right + border.Render(" │") + "\n")
	}
	sb.WriteString(s.renderFooterLine(w, inner, border, muted))
	return sb.String()
}

func (s *SettingsModal) renderFooterLine(w, inner int, border, muted interface{ Render(...string) string }) string {
	var sb strings.Builder
	if s.ErrMsg != "" {
		sb.WriteString(border.Render("│ ") + padRight(truncate("error: "+s.ErrMsg, inner), inner) + border.Render(" │") + "\n")
	} else if s.Notice != "" {
		sb.WriteString(border.Render("│ ") + muted.Render(padRight(truncate(s.Notice, inner), inner)) + border.Render(" │") + "\n")
	}
	foot := "↑/↓ move · tab panel · enter edit · s save · x delete · esc close"
	sb.WriteString(border.Render("╰" + strings.Repeat("─", w-2) + "╯\n"))
	sb.WriteString(muted.Render(truncate(foot, w)))
	return sb.String()
}

func (s *SettingsModal) renderDetail(maxW int) []string {
	cur := SettingsSections[s.Section]
	lines := []string{cur, strings.Repeat("─", minInt(len(cur)+12, maxW))}
	switch cur {
	case "General":
		lines = append(lines,
			fmt.Sprintf("Repo:       %s (%s)", s.RepoInfo.Repo, s.RepoInfo.Branch),
			fmt.Sprintf("Indexed:    %d files · %s", s.RepoInfo.Files, s.RepoInfo.Languages),
			fmt.Sprintf("Retention:  %d days", s.Cfg.RetentionDays),
			fmt.Sprintf("MCP hosts:  %s", joinOrNone(s.MCPHosts)),
			fmt.Sprintf("Rule files: %s", joinOrNone(s.RuleFiles)),
		)
	case "Profile":
		name := s.Cfg.UserName
		if name == "" {
			name = "(not set)"
		}
		if s.Editing {
			name = s.EditBuf + "▏"
		}
		lines = append(lines,
			"▸ Display name: "+name,
			"  Local mode:   no cloud account required",
			"  Keys stored:  OS keyring / env var only",
		)
	case "AI & API Keys":
		lines = append(lines, fmt.Sprintf("Saved profiles: %d", len(s.Profiles)))
		for _, p := range s.Profiles {
			lines = append(lines, fmt.Sprintf("  • %s (%s / %s) %s", p.Name, p.Provider, p.Model, p.MaskedHint))
		}
		lines = append(lines, "", "Press Enter to open full key manager.")
	case "Orchestrator":
		ptr := func(i int) string {
			if s.FocusRight && s.FieldIdx == i {
				return "▸ "
			}
			return "  "
		}
		lines = append(lines, fmt.Sprintf("%sMode: %s  (Enter toggle)", ptr(0), s.OrchMode), "")
		for i, r := range orchestrator.ValidRoles {
			assigned := "(default / local)"
			for _, p := range s.Profiles {
				for _, pr := range p.Roles {
					if strings.EqualFold(pr, r) {
						assigned = fmt.Sprintf("%s (%s)", p.Name, p.Model)
						break
					}
				}
			}
			lines = append(lines, fmt.Sprintf("%s%-10s → %s", ptr(i+1), r, assigned))
		}
		if len(s.Profiles) > 0 {
			lines = append(lines, "", "Tab/→ to focus roles · Enter cycles assigned profile")
		} else {
			lines = append(lines, "", "Add keys under AI & API Keys to assign roles.")
		}
	case "Verify & Limits":
		mark := func(i int) string {
			if s.FocusRight && s.FieldIdx == i {
				return "▸ "
			}
			return "  "
		}
		editOr := func(i int, v string) string {
			if s.Editing && s.FieldIdx == i {
				return s.EditBuf + "▏"
			}
			return v
		}
		lines = append(lines,
			fmt.Sprintf("%sToken budget:    %s", mark(0), editOr(0, strconv.Itoa(s.Cfg.TokenBudget))),
			fmt.Sprintf("%sMax reverify:    %s  (0..5)", mark(1), editOr(1, strconv.Itoa(s.Cfg.MaxReverify))),
			fmt.Sprintf("%sSend grace bar:  %s ms  (0=off)", mark(2), editOr(2, strconv.Itoa(s.Cfg.SendGraceMs))),
			fmt.Sprintf("%sPrompt enhancer: %s  (auto|off)", mark(3), s.Cfg.PromptEnhancer),
			fmt.Sprintf("%sSemantic verify: %t", mark(4), s.Cfg.SemanticVerify),
		)
	case "Theme":
		for i, th := range []string{"auto", "dark", "light", "plain"} {
			ptr := "  "
			if s.FocusRight && s.FieldIdx == i {
				ptr = "▸ "
			}
			sel := ""
			if s.Cfg.Theme == th {
				sel = " (active)"
			}
			lines = append(lines, ptr+th+sel)
		}
	case "Chat History":
		if len(s.History) == 0 {
			lines = append(lines, "(no saved conversations yet)")
		} else {
			for i, h := range s.History {
				if i >= 12 {
					lines = append(lines, fmt.Sprintf("  ... +%d more", len(s.History)-12))
					break
				}
				ptr := "  "
				if s.FocusRight && i == s.HistIdx {
					ptr = "▸ "
				}
				lines = append(lines, truncate(fmt.Sprintf("%s%s · %d msgs · %d tok", ptr, h.Title, h.Messages, h.Tokens), maxW))
			}
			lines = append(lines, "", "Enter jump · x delete")
		}
	}
	return lines
}

func joinOrNone(items []string) string {
	if len(items) == 0 {
		return "none"
	}
	return strings.Join(items, ", ")
}

// cycleProfileForRole rotates which saved profile explicitly owns role:
// (unassigned) -> profile[0] -> profile[1] -> ... -> (unassigned).
func (s *SettingsModal) cycleProfileForRole(role string) {
	cur := -1
	for i, p := range s.Profiles {
		for _, r := range p.Roles {
			if strings.EqualFold(r, role) {
				cur = i
				break
			}
		}
		if cur >= 0 {
			break
		}
	}
	// Remove role from all profiles first.
	for i := range s.Profiles {
		var kept []string
		for _, r := range s.Profiles[i].Roles {
			if !strings.EqualFold(r, role) {
				kept = append(kept, r)
			}
		}
		s.Profiles[i].Roles = kept
	}
	next := cur + 1
	if next < len(s.Profiles) {
		s.Profiles[next].Roles = append(s.Profiles[next].Roles, role)
		s.Notice = fmt.Sprintf("%s → %s", role, s.Profiles[next].Name)
	} else {
		s.Notice = fmt.Sprintf("%s → (default / local)", role)
	}
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}
