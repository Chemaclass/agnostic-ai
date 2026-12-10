//go:build unix

package projectfs

import (
	"errors"
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

func TestReadRegularFile_RefusesWhatCannotBeReadToTheEnd(t *testing.T) {
	pipe := filepath.Join(t.TempDir(), "fifo")
	if err := syscall.Mkfifo(pipe, 0o644); err != nil {
		t.Skipf("no named pipes here: %v", err)
	}
	t.Cleanup(func() {
		if f, err := os.OpenFile(pipe, os.O_RDWR, 0); err == nil {
			_ = f.Close()
		}
	})
	link := filepath.Join(t.TempDir(), "null")
	if err := os.Symlink("/dev/null", link); err != nil {
		t.Skip(err)
	}
	// /dev/zero never ends, so these reads carry a limit: a regression
	// reads 1 MiB and fails the test, not the machine.
	for name, path := range map[string]string{"pipe": pipe, "device": "/dev/null", "endless device": "/dev/zero", "link to a device": link} {
		t.Run(name, func(t *testing.T) {
			done := make(chan error, 1)
			go func() {
				_, err := ReadRegularFile(path, 1<<20)
				done <- err
			}()
			select {
			case err := <-done:
				if !errors.Is(err, ErrNotRegularFile) {
					t.Fatalf("want ErrNotRegularFile, got %v", err)
				}
			case <-time.After(10 * time.Second):
				t.Fatal("the read waits")
			}
		})
	}
}

// The check on the open handle is what catches a file swapped for a pipe
// after the path check, so reach it without the path check.
func TestReadOpenFile_RefusesAPipeOpenedWithoutWaiting(t *testing.T) {
	pipe := filepath.Join(t.TempDir(), "fifo")
	if err := syscall.Mkfifo(pipe, 0o644); err != nil {
		t.Skipf("no named pipes here: %v", err)
	}
	file, err := os.OpenFile(pipe, os.O_RDONLY|openNoWait, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = file.Close() }()
	if _, err := readOpenFile(file, 100); !errors.Is(err, ErrNotRegularFile) {
		t.Fatalf("want ErrNotRegularFile, got %v", err)
	}
}
