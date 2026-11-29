package cli

import (
	"fmt"
	"strings"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
)

// groupOnlyAnnotation marks a command that only groups subcommands.
const groupOnlyAnnotation = "agnostic-ai/group-only"

// rejectUnknownSubcommands makes a command that only groups subcommands
// fail on a word that names none of them. Cobra alone prints the help and
// exits 0 there, so a typo in a script or a hook command passes. With no
// argument the group still prints its help.
func rejectUnknownSubcommands(cmd *cobra.Command) *cobra.Command {
	if cmd.Annotations == nil {
		cmd.Annotations = map[string]string{}
	}
	cmd.Annotations[groupOnlyAnnotation] = "true"
	cmd.Args = func(cmd *cobra.Command, args []string) error {
		if len(args) == 0 {
			// Cobra prints the help for this error and returns nil, before
			// any hook or wrapper of a running command starts.
			return pflag.ErrHelp
		}
		return unknownSubcommand(cmd, args)
	}
	// Cobra checks arguments only for a command that can run. Args always
	// returns an error, so this never runs, and a Run is not wrapped as a
	// RunE is by profileEachRun and guidedUpgradeEachRun.
	cmd.Run = func(*cobra.Command, []string) {}
	return cmd
}

// unknownSubcommand is the cobra.NoArgs error plus the suggestion cobra
// adds only for the root command. It returns nil for no argument.
func unknownSubcommand(cmd *cobra.Command, args []string) error {
	if len(args) == 0 {
		return nil
	}
	var hint strings.Builder
	if !cmd.DisableSuggestions {
		if cmd.SuggestionsMinimumDistance <= 0 {
			cmd.SuggestionsMinimumDistance = 2
		}
		if suggestions := cmd.SuggestionsFor(args[0]); len(suggestions) > 0 {
			hint.WriteString("\n\nDid you mean this?\n")
			for _, s := range suggestions {
				fmt.Fprintf(&hint, "\t%v\n", s)
			}
		}
	}
	return fmt.Errorf("unknown command %q for %q%s", args[0], cmd.CommandPath(), hint.String())
}
