package cli

import (
	"strconv"

	"github.com/spf13/cobra"

	"github.com/chemaclass/agnostic-ai/internal/errs"
)

type t3Script struct {
	Name                string `json:"name"`
	Icon                string `json:"icon"`
	Command             string `json:"command"`
	PreviewURL          string `json:"previewUrl,omitempty"`
	AutoOpenPreview     *bool  `json:"autoOpenPreview,omitempty"`
	RunOnWorktreeCreate bool   `json:"runOnWorktreeCreate,omitempty"`
	Async               *bool  `json:"async,omitempty"`
}

type t3Project struct {
	Schema  string     `json:"$schema"`
	Scripts []t3Script `json:"scripts"`
}

func newT3Cmd() *cobra.Command {
	var port string
	var worktreeSetup bool
	cmd := &cobra.Command{
		Use:   "t3",
		Short: "Print T3 Code project actions for the dashboard, validation and drift checks.",
		Long: "Print a t3.json template without changing files or starting a server. " +
			"Copy the actions you need into your project's scripts array and import them in T3 Code. " +
			"The dashboard expects a project at the checkout root. For a desktop preview, open the URL manually only after the server starts. " +
			"With --worktree-setup, one more action syncs generated files each time T3 Code creates a worktree, before the agent starts.",
		Example: `  agnostic-ai t3
  agnostic-ai t3 --preview-port 14326
  agnostic-ai t3 --worktree-setup`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			dashboard := t3Script{Name: "Open dashboard", Icon: "configure", Command: "agnostic-ai view --dir ."}
			if cmd.Flags().Changed("preview-port") {
				n, err := strconv.ParseUint(port, 10, 16)
				if err != nil || n == 0 {
					return errs.Coded(errs.CodeFlagConflict, "--preview-port needs a decimal port from 1 through 65535")
				}
				addr := "127.0.0.1:" + strconv.FormatUint(n, 10)
				dashboard = t3Script{
					Name: "Setup health", Icon: "configure",
					Command:         "agnostic-ai serve --addr " + addr,
					PreviewURL:      "http://" + addr + "/?view=health",
					AutoOpenPreview: new(bool),
				}
			}
			scripts := []t3Script{
				dashboard,
				{Name: "Validate configuration", Icon: "test", Command: "agnostic-ai validate"},
				{Name: "Check generated files", Icon: "lint", Command: "agnostic-ai sync --check"},
			}
			if worktreeSetup {
				// With async false, T3 starts the agent only after this sync exits 0.
				scripts = append(scripts, t3Script{
					Name: "Sync generated files", Icon: "configure", Command: "agnostic-ai sync --keep-edits --quiet",
					RunOnWorktreeCreate: true, Async: new(bool),
				})
			}
			return writeIndentedJSON(cmd, t3Project{Schema: "https://t3.codes/schema/t3.json", Scripts: scripts})
		},
	}
	cmd.Flags().StringVar(&port, "preview-port", "", "Serve Setup health on this loopback port for manual desktop preview.")
	cmd.Flags().BoolVar(&worktreeSetup, "worktree-setup", false, "Add an action that syncs generated files when T3 Code creates a worktree.")
	return cmd
}
