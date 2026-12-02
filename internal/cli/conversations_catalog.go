package cli

import (
	"encoding/json"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	"github.com/spf13/cobra"

	"github.com/chemaclass/agnostic-ai/internal/conversations"
)

func newConversationCatalogCmd() *cobra.Command {
	var opencode bool
	cmd := &cobra.Command{
		Use: "catalog", Short: "List saved session metadata from an explicitly selected source.",
		Long:    "Read saved session metadata for this directory. The OpenCode prototype starts an installed OpenCode ACP agent, requests its list, and writes JSON. It never opens a chat.",
		Example: "  agnostic-ai conversations catalog --opencode",
		Args:    cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if !opencode {
				return cmd.Help()
			}
			cwd, err := os.Getwd()
			if err != nil {
				return fmt.Errorf("read current directory: %w", err)
			}
			ctx, stop := signal.NotifyContext(cmd.Context(), os.Interrupt, syscall.SIGTERM)
			defer stop()
			sessions, err := conversations.OpenCodeCatalog(ctx, cwd)
			if err != nil {
				return err
			}
			if err := json.NewEncoder(cmd.OutOrStdout()).Encode(sessions); err != nil {
				return fmt.Errorf("write OpenCode catalog: %w", err)
			}
			return nil
		},
	}
	cmd.Flags().BoolVar(&opencode, "opencode", false, "Read OpenCode session metadata through the installed opencode executable")
	return cmd
}
