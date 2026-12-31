package cli

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/spf13/cobra"
)

const (
	cosHookStart = "# >>> contextos-hook"
	cosHookEnd   = "# <<< contextos-hook"
)

var managedGitHooks = []string{"post-merge", "post-checkout", "post-commit"}

func newHooksCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "hooks [install|status|remove]",
		Short: "Manage git hooks to auto-sync .cos, wiki and NOW.md after merge/checkout/commit",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			repo, err := resolveRepo()
			if err != nil {
				return err
			}
			action := "status"
			if len(args) > 0 {
				action = strings.ToLower(args[0])
			}
			switch action {
			case "install":
				msg, err := InstallGitHooks(repo)
				if err != nil {
					return err
				}
				fmt.Fprintln(cmd.OutOrStdout(), msg)
			case "remove", "uninstall":
				msg, err := RemoveGitHooks(repo)
				if err != nil {
					return err
				}
				fmt.Fprintln(cmd.OutOrStdout(), msg)
			case "status":
				fmt.Fprintln(cmd.OutOrStdout(), GitHooksStatus(repo))
			default:
				return fmt.Errorf("unknown hooks action %q (use install, status, or remove)", action)
			}
			return nil
		},
	}
}

func resolveGitHooksDir(repo string) (string, error) {
	gitDir := filepath.Join(repo, ".git")
	info, err := os.Stat(gitDir)
	if err != nil {
		return "", fmt.Errorf("no .git directory found in %s", repo)
	}
	if !info.IsDir() {
		return "", fmt.Errorf(".git is a file (worktree/submodule); install hooks in the main git dir")
	}
	hooksDir := filepath.Join(gitDir, "hooks")
	if err := os.MkdirAll(hooksDir, 0o755); err != nil {
		return "", err
	}
	return hooksDir, nil
}

func cosHookSnippet(hookName string) string {
	guard := ""
	if hookName == "post-checkout" {
		// Only re-sync on branch switches ($3 == 1), not single-file checkouts.
		guard = "if [ \"${3:-1}\" != \"1\" ]; then exit 0; fi\n"
	}
	// Run non-blocking in the background so git checkout/merge/commit return immediately.
	// SQLite WAL + .cos/cache/sync.lock keep concurrent reads/writes consistent and crash-safe.
	return fmt.Sprintf("%s\n%sif command -v cos >/dev/null 2>&1; then\n  (cos sync >/dev/null 2>&1 || true) &\nfi\n%s\n", cosHookStart, guard, cosHookEnd)
}

// InstallGitHooks idempotently adds a non-destructive ContextOS sync block to
// post-merge and post-checkout hooks without overwriting existing hook logic.
func InstallGitHooks(repo string) (string, error) {
	hooksDir, err := resolveGitHooksDir(repo)
	if err != nil {
		return "", err
	}
	var updated []string
	for _, name := range managedGitHooks {
		p := filepath.Join(hooksDir, name)
		raw, _ := os.ReadFile(p)
		existing := string(raw)
		if strings.Contains(existing, cosHookStart) {
			continue
		}
		var sb strings.Builder
		if strings.TrimSpace(existing) == "" {
			sb.WriteString("#!/bin/sh\n")
		} else {
			sb.WriteString(existing)
			if !strings.HasSuffix(existing, "\n") {
				sb.WriteByte('\n')
			}
			sb.WriteByte('\n')
		}
		sb.WriteString(cosHookSnippet(name))
		if err := os.WriteFile(p, []byte(sb.String()), 0o755); err != nil {
			return "", err
		}
		updated = append(updated, name)
	}
	if len(updated) == 0 {
		return "ContextOS git hooks already installed (post-merge, post-checkout, post-commit).", nil
	}
	return "Installed ContextOS auto-sync hooks: " + strings.Join(updated, ", "), nil
}

// RemoveGitHooks removes only the marker-wrapped ContextOS block from managed hooks.
func RemoveGitHooks(repo string) (string, error) {
	hooksDir, err := resolveGitHooksDir(repo)
	if err != nil {
		return "", err
	}
	var removed []string
	for _, name := range managedGitHooks {
		p := filepath.Join(hooksDir, name)
		raw, err := os.ReadFile(p)
		if err != nil {
			continue
		}
		content := string(raw)
		start := strings.Index(content, cosHookStart)
		end := strings.Index(content, cosHookEnd)
		if start < 0 || end < start {
			continue
		}
		after := end + len(cosHookEnd)
		if after < len(content) && content[after] == '\n' {
			after++
		}
		cleaned := strings.TrimSpace(content[:start]+content[after:]) + "\n"
		if cleaned == "#!/bin/sh\n" || strings.TrimSpace(cleaned) == "" {
			_ = os.Remove(p)
		} else {
			if err := os.WriteFile(p, []byte(cleaned), 0o755); err != nil {
				return "", err
			}
		}
		removed = append(removed, name)
	}
	if len(removed) == 0 {
		return "No ContextOS git hooks found to remove.", nil
	}
	return "Removed ContextOS hooks: " + strings.Join(removed, ", "), nil
}

// GitHooksStatus reports whether ContextOS auto-sync hooks are installed.
func GitHooksStatus(repo string) string {
	hooksDir := filepath.Join(repo, ".git", "hooks")
	var installed []string
	for _, name := range managedGitHooks {
		raw, err := os.ReadFile(filepath.Join(hooksDir, name))
		if err == nil && strings.Contains(string(raw), cosHookStart) {
			installed = append(installed, name)
		}
	}
	if len(installed) == 0 {
		return "ContextOS git hooks: not installed (run 'cos hooks install' to auto-sync on git pull/checkout/commit)"
	}
	return "ContextOS git hooks installed: " + strings.Join(installed, ", ")
}
