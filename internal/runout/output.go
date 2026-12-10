package runout

import (
	"context"
	"fmt"
	"io"

	"github.com/spf13/cobra"

	"github.com/chemaclass/agnostic-ai/internal/term"
)

const (
	LevelQuiet   = -1
	LevelDefault = 0
	LevelVerbose = 1
)

type Output[N any] struct {
	Verbosity      int
	Out, Err, Warn io.Writer
	Notes          N
}

type outputKey struct{}

type outputContext[N any] struct {
	context.Context
	output Output[N]
}

func (ctx outputContext[N]) Value(key any) any {
	if _, ok := key.(outputKey); ok {
		return ctx.output
	}
	return ctx.Context.Value(key)
}

func For[N any](cmd *cobra.Command, fallback func() Output[N]) Output[N] {
	if ctx := cmd.Context(); ctx != nil {
		if out, ok := ctx.Value(outputKey{}).(Output[N]); ok {
			return out
		}
	}
	return fallback()
}

func WithOutput[N any](ctx context.Context, out Output[N]) context.Context {
	if ctx == nil {
		ctx = context.Background()
	}
	if prev, ok := ctx.(outputContext[N]); ok {
		ctx = prev.Context
	}
	return outputContext[N]{Context: ctx, output: out}
}

func (out Output[N]) OrDefault(fallback func() Output[N]) Output[N] {
	if out.Out != nil {
		return out
	}
	return fallback()
}

func Select[N any](outputs []Output[N], fallback func() Output[N]) Output[N] {
	if len(outputs) > 0 {
		return outputs[0]
	}
	return fallback()
}

func (out Output[N]) StatusWriter() io.Writer {
	if out.Verbosity < LevelDefault {
		return io.Discard
	}
	return out.Out
}

func (out Output[N]) Summaryf(format string, args ...any) {
	if out.Verbosity >= LevelDefault {
		_, _ = fmt.Fprintf(out.Out, format, args...)
	}
}

func (out Output[N]) Verbosef(format string, args ...any) {
	if out.Verbosity >= LevelVerbose {
		_, _ = fmt.Fprintf(out.Out, format, args...)
	}
}

func (out Output[N]) Keptf(format string, args ...any) {
	if out.Verbosity < LevelDefault {
		_, _ = fmt.Fprintf(out.Err, format, args...)
		return
	}
	_, _ = fmt.Fprintf(out.Out, format, args...)
}

func (out Output[N]) Tick() string  { return term.Tick(out.Out) }
func (out Output[N]) Cross() string { return term.Cross(out.Out) }
func (out Output[N]) Bang() string  { return term.Bang(out.Out) }
