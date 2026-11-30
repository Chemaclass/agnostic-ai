package cli

import (
	"io"

	"github.com/spf13/cobra"

	"github.com/chemaclass/agnostic-ai/internal/adapters"
)

// swapWarner sends capability warnings to w until the returned function
// puts back the writer that was there before. Restoring the earlier
// writer, not os.Stderr, keeps --quiet in force once a helper that
// silenced warnings for its own render returns.
func swapWarner(w io.Writer) (restore func()) {
	prev := adapters.Warner()
	adapters.SetWarner(w)
	return func() { adapters.SetWarner(prev) }
}

// runRestore puts back the verbosity and warning writer the running
// command set from -q and -v, then the state of any run around it. It is
// nil when no command is running.
var runRestore func()

// The root command's pre-run sets verbosity and, under --quiet, silences
// warnings. Both last until the command ends, on success or error, so a
// command run later in the same process, as serve and the tests run
// them, starts from the state before. Cobra runs finalizers after every
// command that reached its pre-run.
func init() { cobra.OnFinalize(endRun) }

// beginRun applies -q and -v for one command.
func beginRun(quiet bool, verbose int) {
	outer, prevVerbosity := runRestore, verbosity
	restoreWarner := func() {}
	if quiet {
		verbosity = levelQuiet
		restoreWarner = swapWarner(io.Discard)
	} else {
		verbosity = verbose
	}
	runRestore = func() {
		restoreWarner()
		verbosity = prevVerbosity
		runRestore = outer
	}
}

// endRun puts back what beginRun changed for the command that ended.
func endRun() {
	if runRestore != nil {
		runRestore()
	}
}
