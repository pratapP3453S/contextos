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
			s.Notice = "Edit cancelled"
		case "backspace":
			s.EditBuf = dropLastRune(s.EditBuf)
		case "ctrl+u":
			s.EditBuf = ""
		case "enter":
			if err := s.applyEditField(); err != nil {
				s.ErrMsg = err.Error()
				return ""
			}
			s.Editing = false
			s.EditBuf = ""
			s.Dirty = false
			s.Notice = "Saved " + s.activeFieldLabel()
			return "save"
		default:
			if text != "" {
				if s.isNumericEditField() && !isDigitsOnly(text) {
					s.Notice = "Digits only (Enter save · Esc cancel)"
					return ""
				}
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
	case "Profile":
		s.FocusRight = true
		s.FieldIdx = 0
		s.Editing = true
		s.EditBuf = s.Cfg.UserName
		s.Notice = "Editing Display name — Enter save · Esc cancel"
		return ""
	case "Orchestrator":
		if !s.FocusRight {
			s.FocusRight = true
			s.Notice = "↑/↓ pick role · Enter toggle/cycle"
			return ""
		}
		if s.FieldIdx == 0 {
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
		if !s.FocusRight {
			s.FocusRight = true
			s.Notice = "↑/↓ pick theme · Enter apply & save"
			return ""
		}
		themes := []string{"auto", "dark", "light", "plain"}
		if s.FieldIdx >= 0 && s.FieldIdx < len(themes) {
			s.Cfg.Theme = themes[s.FieldIdx]
			s.Dirty = false
			s.Notice = "Saved theme: " + s.Cfg.Theme
			return "save"
		}
		return ""
	case "Verify & Limits":
		if !s.FocusRight {
			s.FocusRight = true
			s.Notice = "↑/↓ pick field · Enter edit/toggle"
			return ""
		}
		switch s.FieldIdx {
		case 0:
			s.Editing = true
			s.EditBuf = strconv.Itoa(s.Cfg.TokenBudget)
			s.Notice = "Editing Token budget — digits only · ctrl+u clear · Enter save"
		case 1:
			s.Editing = true
			s.EditBuf = strconv.Itoa(s.Cfg.MaxReverify)
			s.Notice = "Editing Max reverify (0..5) — ctrl+u clear · Enter save"
		case 2:
			s.Editing = true
			s.EditBuf = strconv.Itoa(s.Cfg.SendGraceMs)
			s.Notice = "Editing Send grace bar (ms) — ctrl+u clear · Enter save"
		case 3:
			if s.Cfg.PromptEnhancer == "off" {
				s.Cfg.PromptEnhancer = "auto"
			} else {
				s.Cfg.PromptEnhancer = "off"
			}
			s.Dirty = false
			s.Notice = "Saved Prompt enhancer: " + s.Cfg.PromptEnhancer
			return "save"
		case 4:
			s.Cfg.SemanticVerify = !s.Cfg.SemanticVerify
			s.Dirty = false
			s.Notice = fmt.Sprintf("Saved Semantic verify: %t", s.Cfg.SemanticVerify)
			return "save"
		}
		return ""
	case "Chat History":
		if !s.FocusRight {
			s.FocusRight = true
			s.Notice = "↑/↓ select · Enter jump · x delete"
			return ""
		}
		if s.HistIdx >= 0 && s.HistIdx < len(s.History) {
			return "jump_chat:" + s.History[s.HistIdx].ID
		}
	}
	return ""
}

func (s *SettingsModal) isNumericEditField() bool {
	return SettingsSections[s.Section] == "Verify & Limits" && s.FieldIdx >= 0 && s.FieldIdx <= 2
}

func (s *SettingsModal) activeFieldLabel() string {
	if SettingsSections[s.Section] == "Profile" {
		return "Display name"
	}
	if SettingsSections[s.Section] == "Verify & Limits" {
		switch s.FieldIdx {
		case 0:
			return "Token budget"
		case 1:
			return "Max reverify"
		case 2:
			return "Send grace bar"
		}
	}
	return "setting"
}

func isDigitsOnly(s string) bool {
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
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

// Render draws the responsive split Settings content (framed by RenderModalOverlay).
func (s *SettingsModal) Render(width int, theme string) string {
	w := LayoutWidth(width)
	if w < 44 {
		w = 44
	}
	if s.HistIdx >= len(s.History) {
		s.HistIdx = maxInt(len(s.History)-1, 0)
	}
	pal := PaletteFor(theme)
	color := ShouldUseColor(theme)
	rule := styleFor(pal.Border, color)
	muted := styleFor(pal.Muted, color)
	active := styleFor(pal.Primary, color).Bold(true)
	softActive := styleFor(pal.Primary, color)

	if w < 80 {
		detailLines := s.renderDetail(w, pal, color)
		var sb strings.Builder
		cur := SettingsSections[s.Section]
		nav := fmt.Sprintf("Settings · [%d/%d] %s  (↑/↓ section · tab panel)", s.Section+1, len(SettingsSections), cur)
		sb.WriteString(active.Render(truncate(nav, w)) + "\n")
		sb.WriteString(rule.Render(strings.Repeat("─", w)) + "\n")
		for _, dl := range detailLines {
			sb.WriteString(dl + "\n")
		}
		sb.WriteString(s.renderFooterLine(w, rule, muted, pal, color))
		return sb.String()
	}

	// Wide split layout: borderless left sidebar + subtle vertical divider + right detail panel.
	leftW := 20
	rightW := maxInt(w-leftW-3, 28)
	leftLines := make([]string, 0, len(SettingsSections)+2)
	leftLines = append(leftLines,
		muted.Render(padRight("Settings", leftW)),
		rule.Render(strings.Repeat("─", leftW)),
	)
	for i, name := range SettingsSections {
		if i == s.Section {
			if s.FocusRight {
				leftLines = append(leftLines, softActive.Render(padRight(truncate("· "+name, leftW), leftW)))
			} else {
				leftLines = append(leftLines, active.Render(padRight(truncate("▸ "+name, leftW), leftW)))
			}
		} else {
			leftLines = append(leftLines, muted.Render(padRight(truncate("  "+name, leftW), leftW)))
		}
	}

	detailLines := s.renderDetail(rightW, pal, color)
	rows := maxInt(len(leftLines), len(detailLines))
	if rows < 10 {
		rows = 10
	}

	var sb strings.Builder
	for i := 0; i < rows; i++ {
		left := strings.Repeat(" ", leftW)
		if i < len(leftLines) {
			left = leftLines[i]
		}
		right := ""
		if i < len(detailLines) {
			right = detailLines[i]
		}
		sb.WriteString(left + rule.Render(" │ ") + right + "\n")
	}
	sb.WriteString(s.renderFooterLine(w, rule, muted, pal, color))
	return sb.String()
}

func (s *SettingsModal) renderFooterLine(w int, rule, muted interface{ Render(...string) string }, pal Palette, color bool) string {
	var sb strings.Builder
	sb.WriteString(rule.Render(strings.Repeat("─", w)) + "\n")
	if s.ErrMsg != "" {
		sb.WriteString(styleFor(pal.Error, color).Render(truncate("! "+s.ErrMsg, w)) + "\n")
	} else if s.Notice != "" {
		sb.WriteString(muted.Render(truncate(s.Notice, w)) + "\n")
	} else if s.Editing {
		sb.WriteString(muted.Render(truncate("Editing · ctrl+u clear · enter save · esc cancel", w)) + "\n")
	}
	foot := "↑/↓ move · tab/→ panel · enter edit & save · ctrl+u clear · s save · x delete"
	sb.WriteString(muted.Render(truncate(foot, w)))
	return sb.String()
}

func (s *SettingsModal) renderDetail(maxW int, pal Palette, color bool) []string {
	cur := SettingsSections[s.Section]
	rule := styleFor(pal.Border, color)
	muted := styleFor(pal.Muted, color)
	active := styleFor(pal.Primary, color).Bold(true)
	title := active.Render(cur)
	if !s.FocusRight && cur != "General" && cur != "AI & API Keys" {
		hint := "  (→ or Enter to edit)"
		if lipglossWidth(cur)+lipglossWidth(hint) <= maxW {
			title += muted.Render(hint)
		}
	}
	lines := []string{title, rule.Render(strings.Repeat("─", maxW))}

	mark := func(i int) string {
		if s.FocusRight && s.FieldIdx == i {
			return "▸ "
		}
		return "  "
	}
	editVal := func(i int, v string) string {
		if s.Editing && s.FieldIdx == i {
			return active.Render("[" + s.EditBuf + "▏]")
		}
		return v
	}
	rowStyle := func(i int, text string) string {
		if s.FocusRight && s.FieldIdx == i && !s.Editing {
			return active.Render(text)
		}
		return text
	}

	switch cur {
	case "General":
		lines = append(lines,
			truncate(fmt.Sprintf("Repo:       %s (%s)", s.RepoInfo.Repo, s.RepoInfo.Branch), maxW),
			truncate(fmt.Sprintf("Indexed:    %d files · %s", s.RepoInfo.Files, s.RepoInfo.Languages), maxW),
			truncate(fmt.Sprintf("Retention:  %d days", s.Cfg.RetentionDays), maxW),
			truncate(fmt.Sprintf("MCP hosts:  %s", joinOrNone(s.MCPHosts)), maxW),
			truncate(fmt.Sprintf("Rule files: %s", joinOrNone(s.RuleFiles)), maxW),
		)
	case "Profile":
		name := s.Cfg.UserName
		if name == "" {
			name = "(not set)"
		}
		ptr := "  "
		if s.FocusRight || s.Editing {
			ptr = "▸ "
		}
		lines = append(lines,
			rowStyle(0, ptr+"Display name: "+editVal(0, truncate(name, maxInt(maxW-16, 8)))),
			truncate("  Local mode:   no cloud account required", maxW),
			truncate("  Keys stored:  OS keyring / env var only", maxW),
		)
	case "AI & API Keys":
		lines = append(lines, truncate(fmt.Sprintf("Saved profiles: %d", len(s.Profiles)), maxW))
		for _, p := range s.Profiles {
			lines = append(lines, truncate(fmt.Sprintf("  • %s (%s / %s) %s", p.Name, p.Provider, p.Model, p.MaskedHint), maxW))
		}
		lines = append(lines, "", muted.Render(truncate("Press Enter to open full key manager.", maxW)))
	case "Orchestrator":
		lines = append(lines, rowStyle(0, truncate(fmt.Sprintf("%sMode: %s  (Enter toggle)", mark(0), s.OrchMode), maxW)), "")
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
			lines = append(lines, rowStyle(i+1, truncate(fmt.Sprintf("%s%-10s → %s", mark(i+1), r, assigned), maxW)))
		}
		if len(s.Profiles) > 0 {
			lines = append(lines, "", muted.Render(truncate("Tab/→ to focus roles · Enter cycles assigned profile", maxW)))
		} else {
			lines = append(lines, "", muted.Render(truncate("Add keys under AI & API Keys to assign roles.", maxW)))
		}
	case "Verify & Limits":
		enh := s.Cfg.PromptEnhancer
		if enh == "" {
			enh = "auto"
		}
		lines = append(lines,
			rowStyle(0, fmt.Sprintf("%sToken budget:    %s", mark(0), editVal(0, strconv.Itoa(s.Cfg.TokenBudget)))),
			rowStyle(1, fmt.Sprintf("%sMax reverify:    %s  (0..5)", mark(1), editVal(1, strconv.Itoa(s.Cfg.MaxReverify)))),
			rowStyle(2, fmt.Sprintf("%sSend grace bar:  %s ms  (0=off)", mark(2), editVal(2, strconv.Itoa(s.Cfg.SendGraceMs)))),
			rowStyle(3, truncate(fmt.Sprintf("%sPrompt enhancer: %s  (auto|off)", mark(3), enh), maxW)),
			rowStyle(4, truncate(fmt.Sprintf("%sSemantic verify: %t", mark(4), s.Cfg.SemanticVerify), maxW)),
		)
		if s.FocusRight && !s.Editing {
			lines = append(lines, "", muted.Render(truncate("Enter edits/toggles and saves immediately.", maxW)))
		}
	case "Theme":
		for i, th := range []string{"auto", "dark", "light", "plain"} {
			sel := ""
			if s.Cfg.Theme == th {
				sel = " (active)"
			}
			lines = append(lines, rowStyle(i, truncate(mark(i)+th+sel, maxW)))
		}
	case "Chat History":
		if len(s.History) == 0 {
			lines = append(lines, muted.Render("(no saved conversations yet)"))
		} else {
			for i, h := range s.History {
				if i >= 12 {
					lines = append(lines, muted.Render(fmt.Sprintf("  ... +%d more", len(s.History)-12)))
					break
				}
				ptr := "  "
				if s.FocusRight && i == s.HistIdx {
					ptr = "▸ "
				}
				line := truncate(fmt.Sprintf("%s%s · %d msgs · %d tok", ptr, h.Title, h.Messages, h.Tokens), maxW)
				if s.FocusRight && i == s.HistIdx {
					line = active.Render(line)
				}
				lines = append(lines, line)
			}
			lines = append(lines, "", muted.Render("Enter jump · x delete"))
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
