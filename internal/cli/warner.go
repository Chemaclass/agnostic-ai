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

// runFrames holds one entry per cobra command execution in progress,
// innermost last: the function that puts back what beginRun changed for
// it, or nil when that execution did not run the root's pre-run, such as
// serve run on its own by view.
var runFrames []func()

// The root command's pre-run sets verbosity and, under --quiet, silences
// warnings. Both last until that command ends, on success or error, so a
// command run later in the same process, as serve and the tests run
// them, starts from the state before. Cobra runs initializers and
// finalizers in pairs around every command execution, so each execution
// gets a frame and ends only its own.
func init() {
	cobra.OnInitialize(func() { runFrames = append(runFrames, nil) })
	cobra.OnFinalize(endRun)
}

// beginRun applies -q and -v for the command being executed.
func beginRun(quiet bool, verbose int) {
	prevVerbosity := verbosity
	restoreWarner := func() {}
	if quiet {
		verbosity = levelQuiet
		restoreWarner = swapWarner(io.Discard)
	} else {
		verbosity = verbose
	}
	restore := func() {
		restoreWarner()
		verbosity = prevVerbosity
	}
	if len(runFrames) == 0 {
		runFrames = append(runFrames, nil)
	}
	runFrames[len(runFrames)-1] = restore
}

// endRun closes the frame of the command execution that ended and puts
// back what beginRun changed for it.
func endRun() {
	n := len(runFrames)
	if n == 0 {
		return
	}
	restore := runFrames[n-1]
	runFrames = runFrames[:n-1]
	if restore != nil {
		restore()
	}
}
