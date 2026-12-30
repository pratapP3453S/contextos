package cli

import (
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"

	"github.com/pratapP3453S/contextos/internal/bridge"
	"github.com/spf13/cobra"
)

func newBridgeCmd() *cobra.Command {
	var host string
	var port int
	var token string
	var rotate bool
	cmd := &cobra.Command{
		Use:   "bridge",
		Short: "Run the local Universal AI Context Bridge HTTP gateway",
		Long:  "Starts a loopback-only, bearer-authenticated, read-only HTTP API over .cos for browser extensions (ChatGPT, Gemini, Claude Web) and custom AI clients.",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			repo, err := resolveRepo()
			if err != nil {
				return err
			}
			cosDir := filepath.Join(repo, ".cos")
			tokenPath := ""
			if token == "" {
				token, tokenPath, err = bridge.LoadOrCreateToken(cosDir, rotate)
				if err != nil {
					return err
				}
			}
			srv, err := bridge.NewServer(bridge.Config{
				RepoRoot: repo,
				Host:     host,
				Port:     port,
				Token:    token,
				Version:  Version,
			})
			if err != nil {
				return err
			}
			ctx, stop := signal.NotifyContext(cmd.Context(), os.Interrupt, syscall.SIGTERM)
			defer stop()

			fmt.Fprintf(os.Stdout, "ContextOS Bridge listening on http://%s:%d\n", host, port)
			fmt.Fprintf(os.Stdout, "Repository: %s\n", repo)
			fmt.Fprintf(os.Stdout, "Bearer token: %s\n", token)
			if tokenPath != "" {
				fmt.Fprintf(os.Stdout, "Token file: %s (keep private; add .cos/bridge.token to .gitignore)\n", tokenPath)
			}
			fmt.Fprintln(os.Stdout, "Allowed AI sites: ChatGPT, Gemini, Claude Web + browser extensions")
			fmt.Fprintln(os.Stdout, "Press Ctrl+C to stop.")
			_, err = srv.ListenAndServe(ctx)
			return err
		},
	}
	cmd.Flags().StringVar(&host, "host", bridge.DefaultHost, "loopback bind address (127.0.0.1, ::1, or localhost)")
	cmd.Flags().IntVar(&port, "port", bridge.DefaultPort, "local port to listen on")
	cmd.Flags().StringVar(&token, "token", "", "override bearer token (default: read/create .cos/bridge.token)")
	cmd.Flags().BoolVar(&rotate, "rotate-token", false, "regenerate .cos/bridge.token before starting")
	cmd.AddCommand(newBridgeInstallNativeCmd())
	return cmd
}

func newBridgeInstallNativeCmd() *cobra.Command {
	var extID string
	cmd := &cobra.Command{
		Use:   "install-native",
		Short: "Register the ContextOS Native Messaging host for Chrome and Edge",
		Long:  "Registers com.contextos.bridge so the browser extension can talk directly to cos over stdin/stdout with no HTTP server or Bearer token.",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			exePath, err := os.Executable()
			if err != nil {
				return err
			}
			written, err := bridge.InstallNativeHost(exePath, extID)
			if err != nil {
				return err
			}
			fmt.Fprintln(os.Stdout, "Registered ContextOS Native Messaging host:")
			for _, p := range written {
				fmt.Fprintln(os.Stdout, "  -", p)
			}
			return nil
		},
	}
	cmd.Flags().StringVar(&extID, "ext-id", bridge.DefaultExtensionID, "Chrome/Edge extension ID")
	return cmd
}

func newNativeHostCmd() *cobra.Command {
	return &cobra.Command{
		Use:    "native-host",
		Short:  "Run the Chrome/Edge Native Messaging host over stdio",
		Hidden: true,
		Args:   cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			return bridge.RunNativeHost(cmd.Context(), os.Stdin, os.Stdout, Version)
		},
	}
}
