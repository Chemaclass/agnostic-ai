package cli

import (
	"os"
	"strings"
	"testing"

	"github.com/spf13/cobra"
)

func TestAutomaticUpgradeAllowed_OnlyInteractiveStableCommands(t *testing.T) {
	for _, name := range []string{envNoUpdateCheck, envUpgradeInProgress, "CI", "AGNOSTIC_AI_TARGET"} {
		t.Setenv(name, "")
	}
	for _, tc := range []struct {
		name, version, command, flag, env string
		interactive, want                 bool
	}{
		{name: "terminal release", version: "v0.81.0", command: "status", interactive: true, want: true},
		{name: "redirected", version: "0.81.0", command: "status"},
		{name: "development", version: "(devel)", command: "status", interactive: true},
		{name: "pseudo version", version: "v0.81.1-0.20261009123456-abcdef123456", command: "status", interactive: true},
		{name: "quiet", version: "0.81.0", command: "status", flag: "quiet", interactive: true},
		{name: "json", version: "0.81.0", command: "status", flag: "json", interactive: true},
		{name: "hook", version: "0.81.0", command: "hook", interactive: true},
		{name: "T3 template", version: "0.81.0", command: "t3", interactive: true},
		{name: "service", version: "0.81.0", command: "lsp", interactive: true},
		{name: "disabled", version: "0.81.0", command: "status", env: envNoUpdateCheck, interactive: true},
		{name: "recursive", version: "0.81.0", command: "status", env: envUpgradeInProgress, interactive: true},
		{name: "ci", version: "0.81.0", command: "status", env: "CI", interactive: true},
		{name: "global", version: "0.81.0", command: "sync", flag: "global", interactive: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cmd := &cobra.Command{Use: tc.command}
			if tc.flag != "" {
				cmd.Flags().Bool(tc.flag, true, "")
			}
			if tc.env != "" {
				t.Setenv(tc.env, "1")
			}
			if got := automaticUpgradeAllowed(cmd, tc.version, tc.interactive); got != tc.want {
				t.Errorf("allowed %v, want %v", got, tc.want)
			}
		})
	}
	cmd := &cobra.Command{Use: "status"}
	cmd.SetIn(strings.NewReader("\n"))
	cmd.SetOut(os.Stdout)
	if automaticUpgradeEligible(cmd, "0.81.0") {
		t.Error("redirected input accepted")
	}
}
