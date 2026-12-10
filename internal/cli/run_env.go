package cli

import (
	"context"
	"os"

	"github.com/spf13/cobra"
)

// runEnv is what one command run reads from the process: the working
// directory, the environment, and the command's output streams.
type runEnv struct {
	runOutput
	dir    string
	dirErr error
	getenv func(string) string
}

// runPlace stands in for the process's working directory and
// environment, so a test runs a command without changing either.
type runPlace struct {
	dir    string
	getenv func(string) string
}

type runPlaceKey struct{}

func newRunEnv(cmd *cobra.Command) runEnv {
	env := runEnv{runOutput: outputFor(cmd)}
	if place, ok := contextValue[runPlace](cmd.Context(), runPlaceKey{}); ok {
		env.dir, env.getenv = place.dir, place.getenv
		return env
	}
	env.dir, env.dirErr = os.Getwd()
	env.getenv = os.Getenv
	return env
}

// workDir is the working directory, or why it could not be read.
func (e runEnv) workDir() (string, error) {
	return e.dir, e.dirErr
}

func contextValue[T any](ctx context.Context, key any) (T, bool) {
	if ctx == nil {
		var zero T
		return zero, false
	}
	value, ok := ctx.Value(key).(T)
	return value, ok
}
