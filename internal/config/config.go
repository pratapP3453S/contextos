package config

import (
	"errors"
	"os"
	"path/filepath"
	"strings"

	"github.com/spf13/viper"
)

// Config holds the .cos/config.toml settings.
type Config struct {
	TokenBudget    int               `mapstructure:"token_budget"`
	Provider       string            `mapstructure:"provider"`     // gemini | anthropic | openai | openrouter | groq
	Model          string            `mapstructure:"model"`
	IgnorePaths    []string          `mapstructure:"ignore_paths"`
	TypeChecker    map[string]string `mapstructure:"type_checker"` // e.g. {"go":"go vet ./..."}
	RetentionDays  int               `mapstructure:"retention_days"`
	Theme          string            `mapstructure:"theme"`           // auto | dark | light | plain
	MaxReverify    int               `mapstructure:"max_reverify"`    // 0..5 automatic verify retries in same chat
	SendGraceMs    int               `mapstructure:"send_grace_ms"`   // pre-send hold bar in ms (0 = instant)
	PromptEnhancer     string            `mapstructure:"prompt_enhancer"`     // auto | off
	SemanticVerify     bool              `mapstructure:"semantic_verify"`     // optional review-role requirement check
	OrchestratorMode   string            `mapstructure:"orchestrator_mode"`   // auto | manual | off
	OrchestratorEffort string            `mapstructure:"orchestrator_effort"` // auto | low | medium | high
	UserName           string            `mapstructure:"user_name"`           // optional local display name
}

// Default returns the default configuration.
func Default() Config {
	return Config{
		TokenBudget:    8000,
		Provider:       "gemini",
		Model:          "gemini-2.5-flash",
		IgnorePaths:    []string{".git", ".cos", "node_modules", "dist", "build", "vendor", ".venv", "__pycache__", "target", "bin", "obj"},
		TypeChecker:    map[string]string{},
		RetentionDays:  90,
		Theme:          "auto",
		MaxReverify:    2,
		SendGraceMs:    1500,
		PromptEnhancer:     "auto",
		SemanticVerify:     false,
		OrchestratorMode:   "auto",
		OrchestratorEffort: "auto",
	}
}

const defaultTOML = `# ContextOS (.cos) configuration

# Token budget for context compilation.
token_budget = 8000

# AI provider: gemini | anthropic | openai | openrouter | groq
provider = "gemini"

# Model name for the selected provider.
model = "gemini-2.5-flash"

# Paths to skip while scanning the repository.
ignore_paths = [".git", ".cos", "node_modules", "dist", "build", "vendor", ".venv", "__pycache__", "target", "bin", "obj"]

# How many days to keep full chat history details.
retention_days = 90

# UI theme: auto | dark | light | plain
theme = "auto"

# Max automatic verify-and-retry loops inside the same turn (0..5).
max_reverify = 2

# Pre-send grace bar in milliseconds so Ctrl+E can hold before calling AI (0 = instant).
send_grace_ms = 1500

# Two-pass prompt sharpener for vague/zero-anchor queries: auto | off.
prompt_enhancer = "auto"

# Optional review-role check comparing answer against user requirements.
semantic_verify = false

# Orchestrator mode: auto | manual | off
orchestrator_mode = "auto"

# Orchestrator effort level: auto | low | medium | high
orchestrator_effort = "auto"

# Optional local display name.
user_name = ""

# Optional type checkers per language, e.g.:
# [type_checker]
# go = "go vet ./..."
[type_checker]
`

// WriteDefault writes a commented default config file at path.
// If the file already exists, it is left untouched and nil is returned.
func WriteDefault(path string) error {
	if _, err := os.Stat(path); err == nil {
		return nil
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return os.WriteFile(path, []byte(defaultTOML), 0o644)
}

// Load reads .cos/config.toml from cosDir, merging defaults and env overrides.
// A missing config file is not an error.
func Load(cosDir string) (Config, error) {
	cfg := Default()
	path := filepath.Join(cosDir, "config.toml")

	v := viper.New()
	v.SetConfigType("toml")
	v.SetConfigFile(path)

	_ = v.BindEnv("provider", "COS_PROVIDER")
	_ = v.BindEnv("model", "COS_MODEL")
	_ = v.BindEnv("token_budget", "COS_TOKEN_BUDGET")
	_ = v.BindEnv("theme", "COS_THEME")
	v.SetDefault("token_budget", cfg.TokenBudget)
	v.SetDefault("provider", cfg.Provider)
	v.SetDefault("model", cfg.Model)
	v.SetDefault("ignore_paths", cfg.IgnorePaths)
	v.SetDefault("type_checker", cfg.TypeChecker)
	v.SetDefault("retention_days", cfg.RetentionDays)
	v.SetDefault("theme", cfg.Theme)
	v.SetDefault("max_reverify", cfg.MaxReverify)
	v.SetDefault("send_grace_ms", cfg.SendGraceMs)
	v.SetDefault("prompt_enhancer", cfg.PromptEnhancer)
	v.SetDefault("semantic_verify", cfg.SemanticVerify)
	v.SetDefault("orchestrator_mode", cfg.OrchestratorMode)
	v.SetDefault("orchestrator_effort", cfg.OrchestratorEffort)
	v.SetDefault("user_name", cfg.UserName)

	if err := v.ReadInConfig(); err != nil {
		var nf *os.PathError
		if !errors.As(err, &nf) {
			// viper returns ConfigFileNotFoundError or parse errors.
			if !strings.Contains(strings.ToLower(err.Error()), "no such file") &&
				!strings.Contains(strings.ToLower(err.Error()), "cannot find") {
				return cfg, err
			}
		}
	}

	if err := v.Unmarshal(&cfg); err != nil {
		return cfg, err
	}

	if cfg.TokenBudget < 500 {
		return cfg, errors.New("invalid token_budget: must be at least 500")
	}
	if strings.TrimSpace(cfg.Provider) == "" {
		return cfg, errors.New("invalid provider: must not be empty")
	}
	if cfg.MaxReverify < 0 || cfg.MaxReverify > 5 {
		return cfg, errors.New("invalid max_reverify: must be between 0 and 5")
	}
	if cfg.SendGraceMs < 0 {
		return cfg, errors.New("invalid send_grace_ms: must be >= 0")
	}
	switch strings.ToLower(strings.TrimSpace(cfg.PromptEnhancer)) {
	case "", "auto":
		cfg.PromptEnhancer = "auto"
	case "off":
		cfg.PromptEnhancer = "off"
	default:
		return cfg, errors.New("invalid prompt_enhancer: must be auto or off")
	}
	switch strings.ToLower(strings.TrimSpace(cfg.OrchestratorMode)) {
	case "", "auto":
		cfg.OrchestratorMode = "auto"
	case "manual":
		cfg.OrchestratorMode = "manual"
	case "off":
		cfg.OrchestratorMode = "off"
	default:
		return cfg, errors.New("invalid orchestrator_mode: must be auto, manual, or off")
	}
	switch strings.ToLower(strings.TrimSpace(cfg.OrchestratorEffort)) {
	case "", "auto":
		cfg.OrchestratorEffort = "auto"
	case "low":
		cfg.OrchestratorEffort = "low"
	case "medium":
		cfg.OrchestratorEffort = "medium"
	case "high":
		cfg.OrchestratorEffort = "high"
	default:
		return cfg, errors.New("invalid orchestrator_effort: must be auto, low, medium, or high")
	}
	return cfg, nil
}
