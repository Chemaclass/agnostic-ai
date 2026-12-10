package cli

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/spf13/cobra"

	"github.com/chemaclass/agnostic-ai/internal/adapters/codex"
)

// runEnv is what one command run reads from the process: the working
// directory, the environment, and the command's output streams.
type runEnv struct {
	runOutput
	dir                  string
	dirErr               error
	getenv               func(string) string
	otherDrivePath       func(string) (string, error)
	nativeCodexHooksPath func(string, string) (string, error)
}

func newRunEnv(cmd *cobra.Command) runEnv {
	env := processRunEnv()
	env.runOutput = outputFor(cmd)
	return env
}

func processRunEnv() runEnv {
	dir, err := os.Getwd()
	return runEnv{
		dir: dir, dirErr: err, getenv: os.Getenv,
		otherDrivePath: filepath.Abs, nativeCodexHooksPath: codex.UserHooksPathIn,
	}
}

// workDir is the working directory, or why it could not be read.
func (e runEnv) workDir() (string, error) {
	return e.dir, e.dirErr
}

// resolvePath anchors relative paths to the run. Windows keeps a separate
// working directory for another drive, supplied by otherDrivePath.
func (e runEnv) resolvePath(path string) (string, error) {
	if filepath.IsAbs(path) {
		return path, nil
	}
	cwd, err := e.workDir()
	if err != nil {
		return "", fmt.Errorf("resolve %s: %w", path, err)
	}
	if !filepath.IsAbs(cwd) {
		return "", fmt.Errorf("resolve %s: working directory %q is not absolute", path, cwd)
	}
	drive := filepath.VolumeName(cwd)
	if volume := filepath.VolumeName(path); volume != "" {
		if !strings.EqualFold(volume, drive) {
			if e.otherDrivePath == nil {
				return "", fmt.Errorf("resolve %s: working directory for drive %s is unavailable", path, volume)
			}
			return e.otherDrivePath(path)
		}
		path = path[len(volume):]
	} else if path != "" && os.IsPathSeparator(path[0]) {
		return drive + path, nil
	}
	if physical, err := filepath.EvalSymlinks(cwd); err == nil {
		cwd = physical
	}
	if path == "" || os.IsPathSeparator(cwd[len(cwd)-1]) {
		return cwd + path, nil
	}
	// Keep path components until the filesystem resolves symlinks.
	return cwd + string(filepath.Separator) + path, nil
}

func pathFromRunDir(cwd, path string) string {
	if cwd == "" || path == "" || filepath.VolumeName(path) != "" || os.IsPathSeparator(path[0]) {
		return path
	}
	return filepath.Join(cwd, path)
}
