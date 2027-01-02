package cli

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/pratapP3453S/contextos/internal/ui"
	"github.com/spf13/cobra"
)

// Version is the CLI version (overridden via -ldflags on release builds).
var Version = "0.1.7-dev"

var repoFlag string

func resolveRepo() (string, error) {
	return filepath.Abs(repoFlag)
}

// NewRootCmd builds the root `cos` command.
func NewRootCmd() *cobra.Command {
	root := &cobra.Command{
		Use:   "cos",
		Short: "ContextOS — local memory and context tool for AI coding",
		Long: `ContextOS — local memory and context tool for AI coding.

MCP Slash Prompts (in connected AI hosts like Claude Code, Cursor, Antigravity):
  /cos              Smart check (status, bootstrap, stale wiki, updates) + task guide
  /cos-web          List and resume a saved browser-extension web AI chat
  (Also available: /cos_bootstrap, /cos_sync_wiki, /cos_handoff, /cos_resume_web)`,
		Version:       Version,
		SilenceUsage:  true,
		SilenceErrors: true,
		RunE: func(cmd *cobra.Command, args []string) error {
			if len(args) == 0 {
				repo, _ := resolveRepo()
				start := repo
				if start == "" {
					start = "."
				}
				root, ok := ui.FindCosRoot(start)
				if !ok {
					fmt.Println("No ContextOS (.cos) project found here. Run 'cos init' inside a code project first.")
					os.Exit(1)
					return nil
				}
				if ui.IsTTY() {
					return runShell(root)
				}
				return cmd.Help()
			}
			return cmd.Help()
		},
	}
	root.PersistentFlags().StringVar(&repoFlag, "repo", ".", "path to the repository")
	root.AddCommand(newInitCmd())
	root.AddCommand(newDoctorCmd())
	root.AddCommand(newSyncCmd())
	root.AddCommand(newBlastCmd())
	root.AddCommand(newDebugCmd())
	root.AddCommand(newReviewCmd())
	root.AddCommand(newPrSummaryCmd())
	root.AddCommand(newAskCmd())
	root.AddCommand(newHistoryCmd())
	root.AddCommand(newWebChatsCmd())
	root.AddCommand(newCommitCmd())
	root.AddCommand(newPushCmd())
	root.AddCommand(newWhyCmd())
	root.AddCommand(newVerifyCmd())
	root.AddCommand(newStatusCmd())
	root.AddCommand(newSetupCmd())
	root.AddCommand(newMcpCmd())
	root.AddCommand(newSkillCmd())
	root.AddCommand(newBridgeCmd())
	root.AddCommand(newNativeHostCmd())
	root.AddCommand(newProvidersCmd())
	root.AddCommand(newGraphCmd())
	root.AddCommand(newViewCmd())
	root.AddCommand(newOrchestrateCmd())
	root.AddCommand(newWikiCmd())
	root.AddCommand(newHooksCmd())
	root.AddCommand(newUpdateCmd())
	root.AddCommand(newUninstallCmd())
	root.AddCommand(newResetCmd())
	return root
}

// Execute runs the CLI.
func Execute() error {
	return NewRootCmd().Execute()
}
