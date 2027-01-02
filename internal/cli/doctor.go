package cli

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"

	"github.com/pratapP3453S/contextos/internal/config"
	"github.com/pratapP3453S/contextos/internal/store"
	"github.com/pratapP3453S/contextos/internal/ui"
	"github.com/spf13/cobra"
)

func newDoctorCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "doctor",
		Short: "Check the .cos environment",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			repo, err := resolveRepo()
			if err != nil {
				return err
			}
			return doctorRepo(cmd.Context(), repo, os.Stdout)
		},
	}
}

// doctorRepo runs environment checks and returns an error only on FAIL.
func doctorRepo(ctx context.Context, repo string, out io.Writer) error {
	if out == nil {
		out = os.Stdout
	}
	if ctx == nil {
		ctx = context.Background()
	}
	failed := false

	line := func(status, msg string) {
		fmt.Fprintf(out, "%-4s %s\n", ui.RenderBadge(status), msg)
	}

	// git binary
	if _, err := exec.LookPath("git"); err == nil {
		line("OK", "git found in PATH")
	} else {
		line("WARN", "git not found in PATH")
	}

	cosDir := filepath.Join(repo, ".cos")
	_ = hideCosDir(cosDir)
	cfgPath := filepath.Join(cosDir, "config.toml")
	cfg := config.Default()
	if _, err := os.Stat(cfgPath); err == nil {
		loaded, err := config.Load(cosDir)
		if err != nil {
			line("FAIL", ".cos/config.toml invalid: "+err.Error())
			failed = true
		} else {
			cfg = loaded
			line("OK", ".cos/config.toml valid")
		}
	} else {
		line("WARN", ".cos/config.toml not found (run 'cos init')")
	}

	if cfg.TokenBudget >= 500 && cfg.Provider != "" {
		// config values already validated if loaded
	}

	dbPath := filepath.Join(cosDir, "index.db")
	if _, err := os.Stat(dbPath); err == nil {
		db, err := store.Open(dbPath)
		if err != nil {
			line("FAIL", ".cos/index.db cannot open: "+err.Error())
			failed = true
		} else {
			defer db.Close()
			if _, err := db.SQL.ExecContext(ctx, `SELECT count(*) FROM symbols_fts`); err != nil {
				line("FAIL", "FTS5 not working: "+err.Error())
				failed = true
			} else {
				_ = db.Compact(ctx)
				if info, statErr := os.Stat(dbPath); statErr == nil {
					line("OK", fmt.Sprintf(".cos/index.db opens, FTS5 responds (%.1f KB)", float64(info.Size())/1024.0))
				} else {
					line("OK", ".cos/index.db opens and FTS5 responds")
				}
			}
		}
	} else {
		line("WARN", ".cos/index.db not found (run 'cos init')")
	}

	envVar := apiKeyEnvForProvider(cfg.Provider)
	hasProfileKey := false
	if ps, psErr := config.NewProviderStore(nil); psErr == nil {
		if profiles, lErr := ps.List(); lErr == nil {
			for _, p := range profiles {
				if sec, sErr := config.ResolveSecret(p, nil); sErr == nil && sec != "" {
					line("OK", fmt.Sprintf("provider profile %q (%s) key available", p.Name, p.KeySource))
					hasProfileKey = true
					break
				}
			}
		}
	}
	if !hasProfileKey {
		if envVar == "" {
			line("WARN", fmt.Sprintf("unknown provider %q", cfg.Provider))
		} else if v := os.Getenv(envVar); v != "" {
			line("OK", envVar+" is set")
		} else {
			line("WARN", fmt.Sprintf("%s is not set (needed for provider %q)", envVar, cfg.Provider))
		}
	}

	if failed {
		return fmt.Errorf("doctor found failed checks")
	}
	return nil
}

func apiKeyEnvForProvider(provider string) string {
	switch provider {
	case "gemini":
		return "GEMINI_API_KEY"
	case "anthropic":
		return "ANTHROPIC_API_KEY"
	case "openai":
		return "OPENAI_API_KEY"
	case "openrouter":
		return "OPENROUTER_API_KEY"
	case "groq":
		return "GROQ_API_KEY"
	case "mock":
		return ""
	default:
		return ""
	}
}
