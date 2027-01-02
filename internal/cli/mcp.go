package cli

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/pratapP3453S/contextos/internal/mcpserver"
	"github.com/pratapP3453S/contextos/internal/wiki"
	"github.com/spf13/cobra"
)

func newMcpCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "mcp",
		Short: "Run the ContextOS MCP server over stdio",
		Long: `Run the ContextOS Model Context Protocol server over stdio. Stdout carries JSON-RPC only; logs go to stderr.

MCP Slash Prompts (exposed as / commands in supporting hosts):
  /cos              Smart check (status, bootstrap, stale wiki, updates) + task guide
  /cos-web          List and resume a saved browser-extension web AI chat
  /cos-orchestrator Opt-in effort/role routing guide (auto|low|medium|high)
  /cos_bootstrap    One-time paced LLM Wiki bootstrap
  /cos_sync_wiki    Refresh only stale/changed module summaries
  /cos_handoff      Save focus, next steps, blockers & key files to NOW.md
  /cos_resume_web   Alias of /cos-web

MCP Tools (called automatically by the host AI):
  cos_context, cos_blast_radius, cos_why, cos_search, cos_status,
  cos_wiki, cos_save_wiki_summary, cos_save_wiki_page,
  cos_save_decision, cos_verify_patch, cos_handoff, cos_web_chats`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			// Omit --repo when unset so global MCP configs auto-detect .cos/ per workspace.
			repo := ""
			if cmd.Flags().Changed("repo") {
				var err error
				repo, err = resolveRepo()
				if err != nil {
					return err
				}
			}
			return mcpserver.RunStdio(cmd.Context(), repo)
		},
	}
	cmd.AddCommand(newMcpConfigCmd(), newMcpInstallCmd())
	return cmd
}

func newMcpConfigCmd() *cobra.Command {
	var target string
	cmd := &cobra.Command{
		Use:   "config",
		Short: "Show the MCP client setup for Antigravity, Claude Code and Cursor",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			repo, err := resolveRepo()
			if err != nil {
				return err
			}
			names, err := mcpserver.TargetQuery(target)
			if err != nil {
				return err
			}
			snippet, err := mcpserver.ConfigSnippet(repo)
			if err != nil {
				return err
			}
			fmt.Println("ContextOS MCP server (local stdio, no API key needed)")
			fmt.Println()
			for _, name := range names {
				projectPath, err := mcpserver.ResolveTargetPath(name, repo, false)
				if err != nil {
					return err
				}
				globalPath, err := mcpserver.ResolveTargetPath(name, repo, true)
				if err != nil {
					globalPath = "(unknown)"
				}
				display := name
				for _, t := range mcpserver.Targets {
					if t.Name == name {
						display = t.DisplayName
					}
				}
				fmt.Printf("%s:\n  project: %s\n  global:  %s\n", display, projectPath, globalPath)
			}
			fmt.Println()
			fmt.Println("Add this block to your IDE / CLI's MCP config file (or run 'cos mcp install --target all'):")
			fmt.Print(snippet)
			fmt.Println()
			fmt.Println("Verify after setup:")
			fmt.Println("  1. Restart / reload your IDE or CLI (MCP loads only at session start).")
			fmt.Println("  2. Open a folder containing .cos/ (global MCP stays passive outside .cos/ repos).")
			fmt.Println("  3. Ask your AI: \"run cos_status\" — if it responds with branch & file counts, MCP is active.")
			fmt.Println("  4. Using another CLI (e.g. agy CLI)? Paste the JSON above into that CLI's own MCP config file.")
			return nil
		},
	}
	cmd.Flags().StringVar(&target, "target", "all", "target host: all|antigravity|agy|claude|cursor")
	return cmd
}

func newMcpInstallCmd() *cobra.Command {
	var target string
	var global bool
	cmd := &cobra.Command{
		Use:   "install",
		Short: "Safely merge the cos MCP server into IDE config files",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			repo, err := resolveRepo()
			if err != nil {
				return err
			}
			return runMcpInstall(repo, target, global, os.Stdout)
		},
	}
	cmd.Flags().StringVar(&target, "target", "all", "target host: antigravity|agy|claude|cursor|all")
	cmd.Flags().BoolVar(&global, "global", false, "write the user-level config instead of the project config")
	return cmd
}

// RunMcpInstall is the exported wrapper for tests.
func RunMcpInstall(ctx context.Context, repo, target string, global bool, out interface{ Write([]byte) (int, error) }) error {
	return runMcpInstall(repo, target, global, out)
}

func runMcpInstall(repo, target string, global bool, out interface{ Write([]byte) (int, error) }) error {
	names, err := mcpserver.TargetQuery(target)
	if err != nil {
		return err
	}
	for _, name := range names {
		path, err := mcpserver.InstallConfig(name, repo, global)
		if err != nil {
			return err
		}
		rel := path
		if r, rerr := filepath.Rel(repo, path); rerr == nil && !strings.HasPrefix(r, "..") {
			rel = filepath.ToSlash(r)
		}
		fmt.Fprintf(out, "Updated %s (%s)\n", rel, name)
	}
	fmt.Fprintln(out)
	fmt.Fprintln(out, "Next steps (important):")
	fmt.Fprintln(out, "  1. Restart / reload your IDE or CLI so it connects to the ContextOS MCP server.")
	fmt.Fprintln(out, "  2. Open a project folder that contains .cos/ (run 'cos init' if needed — global MCP stays passive elsewhere).")
	fmt.Fprintln(out, "  3. Confirm it is active by asking your AI: \"run cos_status\".")
	fmt.Fprintln(out, "  4. Want /cos and /cos-web slash commands everywhere? Run 'cos skill install --global'.")
	if wiki.NeedsBootstrap(repo) {
		fmt.Fprintln(out, "Tip: on first MCP connect, your editor AI can bootstrap .cos/wiki/ (architecture.md, conventions.md & core summaries) via cos_save_wiki_page.")
	}
	return nil
}
