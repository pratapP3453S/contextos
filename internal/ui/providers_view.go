package ui

import (
	"fmt"
	"strings"

	"github.com/pratapP3453S/contextos/internal/config"
	"github.com/pratapP3453S/contextos/internal/llm"
	"github.com/pratapP3453S/contextos/internal/orchestrator"
)

// ProviderFormState powers the inline add/edit provider form inside ShellModel
// without blocking stdin (works cleanly in real terminals and headless tests).
type ProviderFormState struct {
	EditingName string // empty when adding a new profile
	Field       int    // 0=name, 1=provider, 2=model, 3=keySource, 4=secret/envVar, 5=roles
	Name        string
	Provider    string
	Model       string
	KeySource   string // keyring | env
	Secret      string // masked when KeySource == keyring
	EnvVar      string
	Roles       map[string]bool
	ErrMsg      string
}

var providerOptions = []string{"gemini", "anthropic", "openai", "openrouter", "groq"}

func newProviderForm(edit *config.ProviderProfile) *ProviderFormState {
	f := &ProviderFormState{
		Provider:  "gemini",
		Model:     llm.DefaultModel("gemini"),
		KeySource: "keyring",
		EnvVar:    "GEMINI_API_KEY",
		Roles:     map[string]bool{"default": true},
	}
	if edit != nil {
		f.EditingName = edit.Name
		f.Name = edit.Name
		f.Provider = edit.Provider
		f.Model = edit.Model
		f.KeySource = edit.KeySource
		if f.KeySource == "" {
			f.KeySource = "keyring"
		}
		f.EnvVar = edit.EnvVar
		if f.EnvVar == "" {
			f.EnvVar = defaultEnvForProvider(edit.Provider)
		}
		f.Roles = map[string]bool{}
		for _, r := range edit.Roles {
			f.Roles[strings.ToLower(r)] = true
		}
		if len(f.Roles) == 0 {
			f.Roles["default"] = true
		}
	}
	return f
}

func defaultEnvForProvider(provider string) string {
	switch strings.ToLower(provider) {
	case "anthropic":
		return "ANTHROPIC_API_KEY"
	case "openai":
		return "OPENAI_API_KEY"
	case "openrouter":
		return "OPENROUTER_API_KEY"
	case "groq":
		return "GROQ_API_KEY"
	default:
		return "GEMINI_API_KEY"
	}
}

func (f *ProviderFormState) roleList() []string {
	var out []string
	for _, r := range orchestrator.ValidRoles {
		if f.Roles[r] {
			out = append(out, r)
		}
	}
	if len(out) == 0 {
		return []string{"default"}
	}
	return out
}

func (f *ProviderFormState) cycleProvider(delta int) {
	idx := 0
	for i, p := range providerOptions {
		if p == f.Provider {
			idx = i
			break
		}
	}
	idx = (idx + delta + len(providerOptions)) % len(providerOptions)
	prevDefault := llm.DefaultModel(f.Provider)
	prevEnv := defaultEnvForProvider(f.Provider)
	f.Provider = providerOptions[idx]
	if f.Model == "" || f.Model == prevDefault {
		f.Model = llm.DefaultModel(f.Provider)
	}
	if f.EnvVar == "" || f.EnvVar == prevEnv {
		f.EnvVar = defaultEnvForProvider(f.Provider)
	}
}

// RenderProvidersView renders the saved AI provider profiles in a clean
// bordered list that reflows cleanly at 50/80/120 cols.
func RenderProvidersView(profiles []config.ProviderProfile, selected int, width int, theme string) string {
	w := LayoutWidth(width)
	if w < 44 {
		w = 44
	}
	inner := w - 4
	pal := PaletteFor(theme)
	color := ShouldUseColor(theme)
	border := styleFor(pal.Border, color)
	muted := styleFor(pal.Muted, color)

	title := "AI Providers & Keys"
	topFill := w - 4 - lipglossWidth(title)
	if topFill < 0 {
		topFill = 0
	}

	var sb strings.Builder
	sb.WriteString(border.Render("╭─ "+title+" "+strings.Repeat("─", topFill)+"╮") + "\n")
	if len(profiles) == 0 {
		empty := padRight(truncate("  (no providers saved — press [a] to add)", inner), inner)
		sb.WriteString(border.Render("│ ") + muted.Render(empty) + border.Render(" │") + "\n")
	} else {
		for i, p := range profiles {
			mark := "  "
			if i == selected {
				mark = "▸ "
			}
			def := ""
			if p.IsDefault {
				def = " ★"
			}
			hint := p.MaskedHint
			if p.KeySource == "env" && p.EnvVar != "" {
				hint = "$" + p.EnvVar
			}
			line1 := fmt.Sprintf("%s%s%s  %s / %s  %s", mark, p.Name, def, p.Provider, p.Model, hint)
			line1 = padRight(truncate(line1, inner), inner)
			if i == selected {
				line1 = styleFor(pal.Primary, color).Bold(true).Render(line1)
			}
			sb.WriteString(border.Render("│ ") + line1 + border.Render(" │") + "\n")

			roles := strings.Join(p.Roles, ", ")
			if roles == "" {
				roles = "default"
			}
			line2 := fmt.Sprintf("    [%s]  %s", roles, p.KeySource)
			line2 = padRight(truncate(line2, inner), inner)
			sb.WriteString(border.Render("│ ") + muted.Render(line2) + border.Render(" │") + "\n")
		}
	}
	sb.WriteString(border.Render("╰"+strings.Repeat("─", w-2)+"╯") + "\n")
	footer := "[a] add · [e] edit · [d] default · [r] roles · [t] test · [x] delete · [esc] back"
	sb.WriteString(muted.Render(truncate(footer, w)))
	return sb.String()
}

// RenderProviderForm renders the inline add/edit provider dialog.
func RenderProviderForm(f *ProviderFormState, width int, theme string) string {
	w := LayoutWidth(width)
	if w < 44 {
		w = 44
	}
	inner := w - 4
	pal := PaletteFor(theme)
	color := ShouldUseColor(theme)
	border := styleFor(pal.Border, color)
	muted := styleFor(pal.Muted, color)

	title := "Add AI Provider"
	if f.EditingName != "" {
		title = "Edit AI Provider: " + f.EditingName
	}
	title = truncate(title, inner)
	topFill := w - 4 - lipglossWidth(title)
	if topFill < 0 {
		topFill = 0
	}

	secretDisplay := strings.Repeat("•", len([]rune(f.Secret)))
	if secretDisplay == "" && f.EditingName != "" {
		secretDisplay = "(leave blank to keep existing)"
	}
	keyLabel := "API key:    " + secretDisplay
	if f.KeySource == "env" {
		keyLabel = "Env var:    " + f.EnvVar
	}

	var roleParts []string
	for i, r := range orchestrator.ValidRoles {
		box := "[ ]"
		if f.Roles[r] {
			box = "[x]"
		}
		roleParts = append(roleParts, fmt.Sprintf("%d:%s%s", i+1, box, r))
	}

	provLabel := f.Provider
	switch strings.ToLower(f.Provider) {
	case "gemini", "openrouter", "groq":
		provLabel += " (free tier available)"
	}
	rows := []string{
		"Name:       " + f.Name,
		"Provider:   < " + provLabel + " >",
		"Model:      " + f.Model,
		"Key source: < " + f.KeySource + " >",
		keyLabel,
		"Roles:      " + strings.Join(roleParts, " "),
	}

	var sb strings.Builder
	sb.WriteString(border.Render("╭─ "+title+" "+strings.Repeat("─", topFill)+"╮") + "\n")
	for i, r := range rows {
		mark := "  "
		if i == f.Field {
			mark = "▸ "
		}
		line := padRight(truncate(mark+r, inner), inner)
		if i == f.Field {
			line = styleFor(pal.Primary, color).Bold(true).Render(line)
		}
		sb.WriteString(border.Render("│ ") + line + border.Render(" │") + "\n")
	}
	if f.ErrMsg != "" {
		errLine := padRight(truncate("! "+f.ErrMsg, inner), inner)
		sb.WriteString(border.Render("│ ") + styleFor(pal.Error, color).Render(errLine) + border.Render(" │") + "\n")
	}
	sb.WriteString(border.Render("╰"+strings.Repeat("─", w-2)+"╯") + "\n")
	footer := "[↑/↓/tab] field · [←/→] switch · [ctrl+v] paste · [1-5] role · [enter] save · [esc] cancel"
	sb.WriteString(muted.Render(truncate(footer, w)))
	return sb.String()
}
