package conversations

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strings"
)

var errToolNotStarted = errors.New("the tool did not start")

// toolRunnable refuses a tool that cannot get a brief as one argument
// on goos. Windows runs a .cmd or .bat file, such as an npm shim,
// through cmd.exe, which would cut or run parts of the brief.
func toolRunnable(goos, path string) error {
	switch goos {
	case "darwin", "linux":
		return nil
	case "windows":
		if ext := filepath.Ext(path); strings.EqualFold(ext, ".exe") || strings.EqualFold(ext, ".com") {
			return nil
		}
		return fmt.Errorf("%s is not a .exe, and Windows cannot pass the brief safely to a script such as a .cmd shim; put a native .exe of the tool first on PATH, then run this line again", path)
	default:
		return errors.New("this system cannot run a brief")
	}
}

// runChild runs path as a child on this process's terminal and returns
// its *exec.ExitError. Ctrl+C reaches both, so this process catches it
// and waits for the child to decide.
func runChild(path string, argv, env []string) error {
	child := &exec.Cmd{Path: path, Args: argv, Env: env, Stdin: os.Stdin, Stdout: os.Stdout, Stderr: os.Stderr}
	// signal.Ignore does not catch Ctrl+C on Windows; Notify does.
	interrupts := make(chan os.Signal, 1)
	signal.Notify(interrupts, os.Interrupt)
	defer signal.Stop(interrupts)
	if err := child.Start(); err != nil {
		return fmt.Errorf("%w: %w", errToolNotStarted, err)
	}
	return child.Wait()
}
