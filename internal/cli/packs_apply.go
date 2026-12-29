package cli

import (
	"os"
	"os/signal"
	"syscall"

	"github.com/spf13/cobra"

	"github.com/chemaclass/agnostic-ai/internal/adapters"
	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/errs"
)

type packApplyRequest struct {
	source                      string
	targets                     []string
	force, remove, dryRun, json bool
}

func newPacksApplyCmd() *cobra.Command {
	var request packApplyRequest
	cmd := &cobra.Command{
		Use:   "apply <source>",
		Short: "Add a pack's MCP servers and skills to local tool files.",
		Long: "Add a pack's MCP servers and skills to the project files of the selected tools. " +
			"Takes a Git repository or explicit local folder, as packs add does. " +
			"The default targets are detected from tool files in the project. " +
			"Use packs add and sync in a project that already has an agnostic-ai config. " +
			"Use --remove to remove the recorded entries that still match.",
		Example: `  agnostic-ai packs apply ./vendor/library/agents-pack --targets claude,codex,cursor
  agnostic-ai packs apply github.com/acme/lib//agents/pack@v1.2.0 --targets claude
  agnostic-ai packs apply ./vendor/library/agents-pack --dry-run
  agnostic-ai packs apply ./vendor/library/agents-pack --remove`,
		Args: cobra.ExactArgs(1),
		PreRunE: func(_ *cobra.Command, _ []string) error {
			for _, target := range request.targets {
				if _, ok := adapters.Get(target); !ok {
					if err := config.ClosedTargetError("", target, ""); err != nil {
						return err
					}
					return errs.Coded(errs.CodeFlagConflict, "unknown target %q", target)
				}
			}
			return nil
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := refuseUserSource(".", userHomeSpecsRemedy); err != nil {
				return err
			}
			ctx, stop := signal.NotifyContext(cmd.Context(), os.Interrupt, syscall.SIGTERM)
			defer stop()
			cmd.SetContext(ctx)
			request.source = args[0]
			return runPackApply(cmd, request)
		},
	}
	cmd.Flags().StringSliceVar(&request.targets, "targets", nil, "Tool names separated by commas (default: detect from project files)")
	cmd.Flags().BoolVar(&request.force, "force", false, "Replace a different server with the same name")
	cmd.Flags().BoolVar(&request.remove, "remove", false, "Remove entries still matching the record for this source")
	cmd.Flags().BoolVar(&request.dryRun, "dry-run", false, "Preview the changes without writing")
	cmd.Flags().BoolVar(&request.json, "json", false, "Print the result as JSON")
	cmd.MarkFlagsMutuallyExclusive("remove", "force")
	cmd.MarkFlagsMutuallyExclusive("remove", "targets")
	return cmd
}
