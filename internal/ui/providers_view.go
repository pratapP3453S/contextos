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

// RenderProvidersView renders the saved AI provider profiles (framed by RenderModalOverlay).
func RenderProvidersView(profiles []config.ProviderProfile, selected int, width int, theme string) string {
	w := LayoutWidth(width)
	if w < 44 {
		w = 44
	}
	pal := PaletteFor(theme)
	color := ShouldUseColor(theme)
	rule := styleFor(pal.Border, color)
	muted := styleFor(pal.Muted, color)
	active := styleFor(pal.Primary, color).Bold(true)

	var sb strings.Builder
	sb.WriteString(active.Render("AI Providers & Keys") + "\n")
	sb.WriteString(rule.Render(strings.Repeat("─", minInt(w, 60))) + "\n")
	if len(profiles) == 0 {
		sb.WriteString(muted.Render("  (no providers saved — press [a] to add)") + "\n")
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
			line1 := truncate(fmt.Sprintf("%s%s%s  %s / %s  %s", mark, p.Name, def, p.Provider, p.Model, hint), w)
			if i == selected {
				line1 = active.Render(line1)
			}
			sb.WriteString(line1 + "\n")

			roles := strings.Join(p.Roles, ", ")
			if roles == "" {
				roles = "default"
			}
			line2 := truncate(fmt.Sprintf("    [%s]  %s", roles, p.KeySource), w)
			sb.WriteString(muted.Render(line2) + "\n")
		}
	}
	footer := "[a] add · [e] edit · [d] default · [r] roles · [t] test · [x] delete · [esc] back"
	sb.WriteString("\n" + muted.Render(truncate(footer, w)))
	return sb.String()
}

// RenderProviderForm renders the inline add/edit provider dialog (framed by RenderModalOverlay).
func RenderProviderForm(f *ProviderFormState, width int, theme string) string {
	w := LayoutWidth(width)
	if w < 44 {
		w = 44
	}
	pal := PaletteFor(theme)
	color := ShouldUseColor(theme)
	rule := styleFor(pal.Border, color)
	muted := styleFor(pal.Muted, color)
	active := styleFor(pal.Primary, color).Bold(true)

	title := "Add AI Provider"
	if f.EditingName != "" {
		title = "Edit AI Provider: " + f.EditingName
	}

	cursor := func(field int, val string) string {
		if f.Field == field {
			return val + "▏"
		}
		return val
	}
	secretDisplay := strings.Repeat("•", len([]rune(f.Secret)))
	if secretDisplay == "" && f.EditingName != "" {
		secretDisplay = "(leave blank to keep existing)"
	}
	keyLabel := "API key:    " + cursor(4, secretDisplay)
	if f.KeySource == "env" {
		keyLabel = "Env var:    " + cursor(4, f.EnvVar)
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
		"Name:       " + cursor(0, f.Name),
		"Provider:   < " + provLabel + " >",
		"Model:      " + cursor(2, f.Model),
		"Key source: < " + f.KeySource + " >",
		keyLabel,
		"Roles:      " + strings.Join(roleParts, " "),
	}

	var sb strings.Builder
	sb.WriteString(active.Render(truncate(title, w)) + "\n")
	sb.WriteString(rule.Render(strings.Repeat("─", minInt(w, 60))) + "\n")
	for i, r := range rows {
		mark := "  "
		if i == f.Field {
			mark = "▸ "
		}
		line := truncate(mark+r, w)
		if i == f.Field {
			line = active.Render(line)
		}
		sb.WriteString(line + "\n")
	}
	if f.ErrMsg != "" {
		sb.WriteString("\n" + styleFor(pal.Error, color).Render(truncate("! "+f.ErrMsg, w)) + "\n")
	}
	footer := "[↑/↓/tab] field · [←/→] switch · [ctrl+v] paste · [1-5] role · [enter] save · [esc] cancel"
	sb.WriteString("\n" + muted.Render(truncate(footer, w)))
	return sb.String()
}
