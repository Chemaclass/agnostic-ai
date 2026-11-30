//go:build !windows

package cli

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

// A named pipe in a tool folder, inside Claude Code's runtime tree or
// beside an input, is no input: reading it would block the import.
func TestImport_NamedPipeInAToolFolderDoesNotStallImport(t *testing.T) {
	nativeImportProject(t, "claude, cursor")
	for _, pipe := range []string{".claude/worktrees/w/pipe", ".claude/pipe"} {
		if err := os.MkdirAll(filepath.Dir(pipe), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := syscall.Mkfifo(pipe, 0o644); err != nil {
			t.Skipf("mkfifo: %v", err)
		}
		// A reader blocked on the pipe is released when the test ends.
		t.Cleanup(func() {
			if f, err := os.OpenFile(pipe, os.O_WRONLY|syscall.O_NONBLOCK, 0); err == nil {
				_ = f.Close()
			}
		})
	}
	done := make(chan error, 1)
	go func() {
		_, err := importOutput(t, "import", "claude")
		done <- err
	}()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(30 * time.Second):
		t.Fatal("import stalled on a named pipe")
	}
}
