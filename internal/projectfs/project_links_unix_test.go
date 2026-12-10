//go:build unix

package projectfs

import (
	"errors"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

// Opening a pipe waits for a writer, so the check must come first.
func TestReadLinkedFile_RefusesAPipeWithoutWaitingOnIt(t *testing.T) {
	project, outside := linkProject(t)
	for _, pipe := range []string{filepath.Join(outside, "fifo"), filepath.Join(project, "fifo")} {
		if err := syscall.Mkfifo(pipe, 0o644); err != nil {
			t.Skipf("no named pipes here: %v", err)
		}
	}
	testutil.SymlinkOrSkip(t, filepath.Join(outside, "fifo"), filepath.Join(project, "out.md"))

	done := make(chan error, 2)
	go func() {
		_, err := ReadLinkedFile(filepath.Join(project, "out.md"), project)
		if _, ok := errors.AsType[*LinkRefusal](err); !ok {
			err = errors.New("a link to a pipe outside the project: want a refusal, got " + errString(err))
		} else {
			err = nil
		}
		done <- err
	}()
	go func() {
		_, err := ReadLinkedFile(filepath.Join(project, "fifo"), project)
		if err == nil || !strings.Contains(err.Error(), "not a file") {
			err = errors.New("a pipe inside the project: want an error that names the pipe, got " + errString(err))
		} else {
			err = nil
		}
		done <- err
	}()
	for range 2 {
		select {
		case err := <-done:
			if err != nil {
				t.Error(err)
			}
		case <-time.After(10 * time.Second):
			t.Fatal("the read waits on the pipe")
		}
	}
}

func errString(err error) string {
	if err == nil {
		return "no error"
	}
	return err.Error()
}
