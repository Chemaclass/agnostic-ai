package cli

import (
	"context"
	"io"
	"os"

	"github.com/spf13/cobra"

	"github.com/chemaclass/agnostic-ai/internal/adapters"
	"github.com/chemaclass/agnostic-ai/internal/runout"
)

const (
	levelQuiet   = runout.LevelQuiet
	levelDefault = runout.LevelDefault
	levelVerbose = runout.LevelVerbose
)

type runOutput = runout.Output[*adapters.Notes]

var (
	verbosity               = levelDefault
	initialLogOut io.Writer = os.Stdout
	logOut                  = initialLogOut
)

func newRunOutput(cmd *cobra.Command, level int, standardOut io.Writer) runOutput {
	out, err := cmd.OutOrStdout(), cmd.ErrOrStderr()
	if out == standardOut && logOut != initialLogOut {
		out = logOut
	}
	noteWriter := err
	if level < levelDefault {
		noteWriter = io.Discard
	}
	return runOutput{Verbosity: level, Out: out, Err: err, Warn: err, Notes: adapters.NewNotes(noteWriter)}
}

func outputFor(cmd *cobra.Command) runOutput {
	return runout.For(cmd, defaultOutput)
}

func withRunOutput(ctx context.Context, out runOutput) context.Context {
	return runout.WithOutput(ctx, out)
}

func defaultOutput() runOutput {
	return runOutput{Verbosity: verbosity, Out: logOut, Err: os.Stderr, Notes: adapters.NewNotes(os.Stderr)}
}

func selectOutput(outputs []runOutput) runOutput {
	return runout.Select(outputs, defaultOutput)
}
