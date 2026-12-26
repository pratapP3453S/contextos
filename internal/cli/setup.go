package cli

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/pratapP3453S/contextos/internal/config"
	"charm.land/huh/v2"
	"github.com/spf13/cobra"
)

func newSetupCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "setup",
		Short: "Configure provider, model, token budget and theme",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			repo, err := resolveRepo()
			if err != nil {
				return err
			}
			return RunSetup(repo, os.Stdin, os.Stdout)
		},
	}
}

// RunSetup runs the interactive form and saves .cos/config.toml.
// It never writes API keys to disk.
func RunSetup(repo string, in io.Reader, out io.Writer) error {
	if out == nil {
		out = os.Stdout
	}
	cosDir := filepath.Join(repo, ".cos")
	cfg, err := config.Load(cosDir)
	if err != nil {
		cfg = config.Default()
	}
	provider := cfg.Provider
	model := cfg.Model
	budgetStr := strconv.Itoa(cfg.TokenBudget)
	theme := cfg.Theme

	form := huh.NewForm(huh.NewGroup(
		huh.NewSelect[string]().
			Title("AI provider").
			Options(
				huh.NewOption("Gemini (free tier · no card)", "gemini"),
				huh.NewOption("OpenRouter (free tier · no card)", "openrouter"),
				huh.NewOption("Groq (free tier · no card)", "groq"),
				huh.NewOption("Anthropic", "anthropic"),
				huh.NewOption("OpenAI", "openai"),
			).
			Value(&provider),
		huh.NewInput().Title("Model").Value(&model),
		huh.NewInput().Title("Token budget (>= 500)").Value(&budgetStr),
		huh.NewSelect[string]().
			Title("Theme").
			Options(
				huh.NewOption("Auto", "auto"),
				huh.NewOption("Dark", "dark"),
				huh.NewOption("Light", "light"),
				huh.NewOption("Plain", "plain"),
			).
			Value(&theme),
	)).WithInput(in).WithOutput(out)

	if err := form.Run(); err != nil {
		return err
	}
	budget, err := strconv.Atoi(strings.TrimSpace(budgetStr))
	if err != nil || budget < 500 {
		return fmt.Errorf("invalid token budget %q: must be a number >= 500", budgetStr)
	}
	if strings.TrimSpace(model) == "" {
		return fmt.Errorf("model must not be empty")
	}
	cfg.Provider = provider
	cfg.Model = strings.TrimSpace(model)
	cfg.TokenBudget = budget
	cfg.Theme = theme
	if err := SaveSetupConfig(filepath.Join(cosDir, "config.toml"), cfg); err != nil {
		return err
	}
	PrintKeyInstructions(out, cfg.Provider)
	return nil
}

// SaveSetupConfig writes config.toml (no API keys).
func SaveSetupConfig(path string, cfg config.Config) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	theme := cfg.Theme
	if theme == "" {
		theme = "auto"
	}
	var sb strings.Builder
	fmt.Fprintf(&sb, "# ContextOS (.cos) configuration\n\n")
	fmt.Fprintf(&sb, "token_budget = %d\n", cfg.TokenBudget)
	fmt.Fprintf(&sb, "provider = %q\n", cfg.Provider)
	fmt.Fprintf(&sb, "model = %q\n", cfg.Model)
	quoted := make([]string, 0, len(cfg.IgnorePaths))
	for _, p := range cfg.IgnorePaths {
		quoted = append(quoted, strconv.Quote(p))
	}
	fmt.Fprintf(&sb, "ignore_paths = [%s]\n", strings.Join(quoted, ", "))
	fmt.Fprintf(&sb, "retention_days = %d\n", cfg.RetentionDays)
	fmt.Fprintf(&sb, "theme = %q\n", theme)
	enhancer := cfg.PromptEnhancer
	if enhancer == "" {
		enhancer = "auto"
	}
	fmt.Fprintf(&sb, "max_reverify = %d\n", cfg.MaxReverify)
	fmt.Fprintf(&sb, "send_grace_ms = %d\n", cfg.SendGraceMs)
	fmt.Fprintf(&sb, "prompt_enhancer = %q\n", enhancer)
	fmt.Fprintf(&sb, "semantic_verify = %t\n", cfg.SemanticVerify)
	fmt.Fprintf(&sb, "user_name = %q\n", cfg.UserName)
	fmt.Fprintf(&sb, "\n[type_checker]\n")
	for k, v := range cfg.TypeChecker {
		fmt.Fprintf(&sb, "%s = %q\n", k, v)
	}
	return os.WriteFile(path, []byte(sb.String()), 0o644)
}

// PrintKeyInstructions prints how to export the API key env var for the provider.
func PrintKeyInstructions(out io.Writer, provider string) {
	envVar := apiKeyEnvForProvider(provider)
	if envVar == "" {
		fmt.Fprintln(out, "The selected provider needs no API key.")
		return
	}
	fmt.Fprintln(out, "\nAPI keys are never stored on disk. Export it in your shell:")
	fmt.Fprintf(out, "  PowerShell:  $env:%s=\"...\"\n", envVar)
	fmt.Fprintf(out, "  bash/zsh:    export %s=\"...\"\n", envVar)
}
