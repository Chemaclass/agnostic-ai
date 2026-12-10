package cli

import (
	"os"
	"path/filepath"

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

func newRunEnv(cmd *cobra.Command) runEnv {
	dir, err := os.Getwd()
	return runEnv{runOutput: outputFor(cmd), dir: dir, dirErr: err, getenv: os.Getenv}
}

// workDir is the working directory, or why it could not be read.
func (e runEnv) workDir() (string, error) {
	return e.dir, e.dirErr
}

func pathFromRunDir(cwd, path string) string {
	if cwd == "" || path == "" || filepath.VolumeName(path) != "" || os.IsPathSeparator(path[0]) {
		return path
	}
	return filepath.Join(cwd, path)
}
