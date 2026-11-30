package cli

import (
	"io"
	"slices"
	"sync"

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

// runState is what -q and -v set for one command execution.
type runState struct {
	verbosity int
	warner    io.Writer
}

var (
	runMu sync.Mutex
	// runFrames holds the executions that ran the root's pre-run and have
	// not ended, oldest first. Each is a token that only its own end
	// removes, so executions that end out of order, such as serve
	// stopping while a sync it started in process still runs, leave the
	// others alone.
	runFrames []*runState
	// runBase is the state before the oldest execution began.
	runBase runState
)

// beginRun applies -q and -v for the command being executed and returns
// the token that endRun takes when that execution ends.
func beginRun(quiet bool, verbose int) *runState {
	runMu.Lock()
	defer runMu.Unlock()
	if len(runFrames) == 0 {
		runBase = runState{verbosity: verbosity, warner: adapters.Warner()}
	}
	frame := &runState{verbosity: verbose, warner: adapters.Warner()}
	if quiet {
		frame.verbosity, frame.warner = levelQuiet, io.Discard
	}
	runFrames = append(runFrames, frame)
	frame.apply()
	return frame
}

// endRun removes frame and puts back the state of the newest execution
// still running, or the state before any began. Ending a frame twice, or
// one that never began, changes nothing.
func endRun(frame *runState) {
	runMu.Lock()
	defer runMu.Unlock()
	i := slices.Index(runFrames, frame)
	if frame == nil || i < 0 {
		return
	}
	runFrames = slices.Delete(runFrames, i, i+1)
	if n := len(runFrames); n > 0 {
		runFrames[n-1].apply()
		return
	}
	runBase.apply()
}

func (s *runState) apply() {
	verbosity = s.verbosity
	adapters.SetWarner(s.warner)
}

// endRunWithCommand makes cmd call end once its execution stops after the
// root's pre-run: when PreRunE or a flag check fails, or when RunE
// returns. Cobra runs its own finalizers for every execution in the
// process, so they cannot tell which one ended.
func endRunWithCommand(cmd *cobra.Command, end func()) {
	pre, preRun := cmd.PreRunE, cmd.PreRun
	cmd.PreRunE = func(c *cobra.Command, args []string) error {
		var err error
		switch {
		case pre != nil:
			err = pre(c, args)
		case preRun != nil:
			preRun(c, args)
		}
		// Cobra checks these after PreRunE and before RunE. Checking them
		// here as well lets a failure end the run; cobra's own check then
		// passes.
		if err == nil {
			err = c.ValidateRequiredFlags()
		}
		if err == nil {
			err = c.ValidateFlagGroups()
		}
		if err != nil {
			end()
		}
		return err
	}
	if run := cmd.RunE; run != nil {
		cmd.RunE = func(c *cobra.Command, args []string) error {
			defer end()
			return run(c, args)
		}
	} else if run := cmd.Run; run != nil {
		cmd.Run = func(c *cobra.Command, args []string) {
			defer end()
			run(c, args)
		}
	}
}
