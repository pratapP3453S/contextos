package cli

import (
	"bufio"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/pratapP3453S/contextos/internal/mcpserver"
	"github.com/spf13/cobra"
)

func newUninstallCmd() *cobra.Command {
	var yes, global, keepMcp bool
	cmd := &cobra.Command{
		Use:   "uninstall",
		Short: "Cleanly remove ContextOS from this repository (unhooks git, deletes .cos/, removes MCP entry)",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			repo, err := resolveRepo()
			if err != nil {
				return err
			}
			return RunUninstall(repo, yes, global, keepMcp, os.Stdin, os.Stdout)
		},
	}
	cmd.Flags().BoolVarP(&yes, "yes", "y", false, "skip confirmation prompt")
	cmd.Flags().BoolVar(&global, "global", false, "also remove cos from user-level global MCP configs")
	cmd.Flags().BoolVar(&keepMcp, "keep-mcp", false, "leave MCP config entries intact")
	return cmd
}

func newResetCmd() *cobra.Command {
	var yes bool
	cmd := &cobra.Command{
		Use:   "reset",
		Short: "Delete local .cos/ cache and index so you can re-run cos init fresh",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			repo, err := resolveRepo()
			if err != nil {
				return err
			}
			return RunReset(repo, yes, os.Stdin, os.Stdout)
		},
	}
	cmd.Flags().BoolVarP(&yes, "yes", "y", false, "skip confirmation prompt")
	return cmd
}

func confirmYes(prompt string, in io.Reader, out io.Writer) bool {
	fmt.Fprint(out, prompt)
	r := bufio.NewReader(in)
	line, _ := r.ReadString('\n')
	ans := strings.ToLower(strings.TrimSpace(line))
	return ans == "y" || ans == "yes"
}

// RunUninstall removes git hooks, MCP config entries (unless keepMcp), and .cos/.
func RunUninstall(repo string, yes, global, keepMcp bool, in io.Reader, out io.Writer) error {
	if out == nil {
		out = os.Stdout
	}
	if in == nil {
		in = os.Stdin
	}
	if !yes && !confirmYes(fmt.Sprintf("Remove ContextOS (.cos/, hooks, MCP entries) from %s? [y/N]: ", repo), in, out) {
		fmt.Fprintln(out, "Cancelled.")
		return nil
	}

	if msg, err := RemoveGitHooks(repo); err == nil && strings.TrimSpace(msg) != "" {
		fmt.Fprintf(out, "Hooks: %s\n", strings.TrimSpace(msg))
	}

	if !keepMcp {
		for _, name := range mcpserver.TargetNames() {
			if p, changed, err := mcpserver.RemoveConfig(name, repo, false); err != nil {
				fmt.Fprintf(out, "WARN: %v\n", err)
			} else if changed {
				fmt.Fprintf(out, "Removed cos MCP entry from %s\n", p)
			}
			if global {
				if p, changed, err := mcpserver.RemoveConfig(name, repo, true); err != nil {
					fmt.Fprintf(out, "WARN: %v\n", err)
				} else if changed {
					fmt.Fprintf(out, "Removed cos global MCP entry from %s\n", p)
				}
			}
		}
	}

	cosDir := filepath.Join(repo, ".cos")
	if _, err := os.Stat(cosDir); err == nil {
		if err := os.RemoveAll(cosDir); err != nil {
			return fmt.Errorf("remove %s: %w", cosDir, err)
		}
		fmt.Fprintf(out, "Deleted %s\n", cosDir)
	} else {
		fmt.Fprintln(out, "No .cos/ directory found.")
	}
	fmt.Fprintln(out, "ContextOS uninstalled cleanly.")
	return nil
}

// RunReset deletes .cos/ so the next cos init starts from a clean slate.
func RunReset(repo string, yes bool, in io.Reader, out io.Writer) error {
	if out == nil {
		out = os.Stdout
	}
	if in == nil {
		in = os.Stdin
	}
	if !yes && !confirmYes(fmt.Sprintf("Reset ContextOS index (.cos/) in %s? [y/N]: ", repo), in, out) {
		fmt.Fprintln(out, "Cancelled.")
		return nil
	}
	cosDir := filepath.Join(repo, ".cos")
	if _, err := os.Stat(cosDir); err == nil {
		if err := os.RemoveAll(cosDir); err != nil {
			return fmt.Errorf("remove %s: %w", cosDir, err)
		}
		fmt.Fprintf(out, "Reset complete: deleted %s\n", cosDir)
	} else {
		fmt.Fprintln(out, "No .cos/ directory found.")
	}
	fmt.Fprintln(out, "Run 'cos init' when you want to rebuild from scratch.")
	return nil
}
