package cli

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"runtime"
	"syscall"
	"time"

	"github.com/spf13/cobra"
)

func newViewCmd() *cobra.Command {
	var port int
	var noOpen bool
	var exportPath string
	cmd := &cobra.Command{
		Use:     "view",
		Aliases: []string{"visual-overview"},
		Short:   "Open an interactive visual project overview (Diagram + Ingest) on localhost:7771",
		Args:    cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			repo, err := resolveRepo()
			if err != nil {
				return err
			}
			if exportPath != "" {
				snap, err := BuildViewSnapshot(cmd.Context(), repo)
				if err != nil {
					return err
				}
				if err := writeExportHTML(exportPath, snap); err != nil {
					return err
				}
				fmt.Printf("Exported visual overview to %s (%d modules, %d edges)\n", exportPath, len(snap.Modules), len(snap.Edges))
				return nil
			}
			return runViewServer(cmd.Context(), repo, port, noOpen)
		},
	}
	cmd.Flags().IntVar(&port, "port", 7771, "localhost port for the visual overview server")
	cmd.Flags().BoolVar(&noOpen, "no-open", false, "do not auto-open the browser")
	cmd.Flags().StringVar(&exportPath, "export", "", "export a standalone self-contained HTML snapshot instead of starting a server")
	return cmd
}

func runViewServer(ctx context.Context, repo string, port int, noOpen bool) error {
	if ctx == nil {
		ctx = context.Background()
	}
	ctx, stop := signal.NotifyContext(ctx, os.Interrupt, syscall.SIGTERM)
	defer stop()

	// Verify .cos/ is readable before starting the server.
	initial, err := BuildViewSnapshot(ctx, repo)
	if err != nil {
		return err
	}

	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		snap, err := BuildViewSnapshot(r.Context(), repo)
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write([]byte(renderViewHTML(snap)))
	})
	mux.HandleFunc("/api/data", func(w http.ResponseWriter, r *http.Request) {
		snap, err := BuildViewSnapshot(r.Context(), repo)
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		_ = json.NewEncoder(w).Encode(snap)
	})

	addr := fmt.Sprintf("127.0.0.1:%d", port)
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return fmt.Errorf("listen %s: %w", addr, err)
	}
	url := fmt.Sprintf("http://%s", addr)
	fmt.Printf("ContextOS Visual Overview (%s · %d modules · %d edges)\n", initial.Repo, len(initial.Modules), len(initial.Edges))
	fmt.Printf("Open: %s  (press Ctrl+C to stop)\n", url)
	if !noOpen {
		openBrowser(url)
	}

	srv := &http.Server{Handler: mux, ReadHeaderTimeout: 5 * time.Second}
	go func() {
		<-ctx.Done()
		shutCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_ = srv.Shutdown(shutCtx)
	}()
	if err := srv.Serve(ln); err != nil && err != http.ErrServerClosed {
		return err
	}
	return nil
}

func openBrowser(url string) {
	switch runtime.GOOS {
	case "windows":
		_ = exec.Command("rundll32", "url.dll,FileProtocolHandler", url).Start()
	case "darwin":
		_ = exec.Command("open", url).Start()
	default:
		_ = exec.Command("xdg-open", url).Start()
	}
}
