package cli

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"

	"github.com/pratapP3453S/contextos/internal/config"
	"github.com/pratapP3453S/contextos/internal/ui"
	"github.com/spf13/cobra"
)

func newProvidersCmd() *cobra.Command {
	var jsonOut bool
	cmd := &cobra.Command{
		Use:   "providers",
		Short: "List or manage saved AI provider profiles",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			return RunProviders(cmd.Context(), jsonOut, os.Stdout)
		},
	}
	cmd.Flags().BoolVar(&jsonOut, "json", false, "print provider metadata as JSON (no keys)")
	return cmd
}

// RunProviders lists provider metadata (never plaintext keys).
func RunProviders(ctx context.Context, jsonOut bool, out io.Writer) error {
	_ = ctx
	if out == nil {
		out = os.Stdout
	}
	s, err := config.NewProviderStore(nil)
	if err != nil {
		return err
	}
	profiles, err := s.List()
	if err != nil {
		return err
	}
	if jsonOut {
		if profiles == nil {
			profiles = []config.ProviderProfile{}
		}
		b, err := json.MarshalIndent(profiles, "", "  ")
		if err != nil {
			return err
		}
		fmt.Fprintln(out, string(b))
		return nil
	}
	fmt.Fprintln(out, ui.RenderProvidersView(profiles, 0, 80, "auto"))
	return nil
}
