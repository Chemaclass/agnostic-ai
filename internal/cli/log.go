package cli

import (
	"context"
	"fmt"
	"io"
	"os"
	"sync"

	"github.com/spf13/cobra"

	"github.com/chemaclass/agnostic-ai/internal/adapters"
	"github.com/chemaclass/agnostic-ai/internal/term"
)

const (
	levelQuiet   = -1
	levelDefault = 0
	levelVerbose = 1
)

type runOutput struct {
	verbosity                                   int
	out, err, warn                              io.Writer
	notes                                       *adapters.Notes
	requiresWarned                              *sync.Map
	skipRequires, driftQuiet, hideRepeatedDrops bool
}

type runOutputKey struct{}

type runOutputContext struct {
	context.Context
	output runOutput
}

func (ctx runOutputContext) Value(key any) any {
	if _, ok := key.(runOutputKey); ok {
		return ctx.output
	}
	return ctx.Context.Value(key)
}

func newRunOutput(cmd *cobra.Command, level int, standardOut, standardErr io.Writer) runOutput {
	out, err := cmd.OutOrStdout(), cmd.ErrOrStderr()
	if out == standardOut && logOut != initialLogOut {
		out = logOut
	}
	warn := err
	if configured := adapters.Warner(); err == standardErr && configured != initialWarner {
		warn = adapters.SharedWarner(configured)
	}
	noteWriter := warn
	if level < levelDefault {
		noteWriter = io.Discard
	}
	return runOutput{verbosity: level, out: out, err: err, warn: warn, notes: adapters.NewNotes(noteWriter), requiresWarned: &sync.Map{}}
}

func outputFor(cmd *cobra.Command) runOutput {
	if ctx := cmd.Context(); ctx != nil {
		if out, ok := ctx.Value(runOutputKey{}).(runOutput); ok {
			return out
		}
	}
	return defaultOutput()
}

func withRunOutput(ctx context.Context, out runOutput) context.Context {
	if ctx == nil {
		ctx = context.Background()
	}
	if prev, ok := ctx.(runOutputContext); ok {
		ctx = prev.Context
	}
	return runOutputContext{Context: ctx, output: out}
}

// Defaults for helpers called outside a command. Tests may inject their own writer and level.
var (
	verbosity                        = levelDefault
	initialLogOut          io.Writer = os.Stdout
	initialWarner                    = adapters.Warner()
	logOut                           = initialLogOut
	directRequiresWarnings sync.Map
)

func defaultOutput() runOutput {
	return runOutput{verbosity: verbosity, out: logOut, err: os.Stderr, notes: adapters.DefaultNotes(), requiresWarned: &directRequiresWarnings}
}

func (out runOutput) orDefault() runOutput {
	if out.out != nil {
		return out
	}
	return defaultOutput()
}

func selectOutput(outputs []runOutput) runOutput {
	if len(outputs) > 0 {
		return outputs[0]
	}
	return defaultOutput()
}

func (out runOutput) statusWriter() io.Writer {
	if out.verbosity < levelDefault {
		return io.Discard
	}
	return out.out
}

func (out runOutput) summaryf(format string, a ...any) {
	if out.verbosity >= levelDefault {
		_, _ = fmt.Fprintf(out.out, format, a...)
	}
}

func (out runOutput) verbosef(format string, a ...any) {
	if out.verbosity >= levelVerbose {
		_, _ = fmt.Fprintf(out.out, format, a...)
	}
}

func (out runOutput) keptf(format string, a ...any) {
	if out.verbosity < levelDefault {
		_, _ = fmt.Fprintf(out.err, format, a...)
		return
	}
	_, _ = fmt.Fprintf(out.out, format, a...)
}

func (out runOutput) tick() string  { return term.Tick(out.out) }
func (out runOutput) cross() string { return term.Cross(out.out) }
func (out runOutput) bang() string  { return term.Bang(out.out) }
