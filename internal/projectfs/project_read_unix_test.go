//go:build unix

package projectfs

import (
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

func mkPipe(t *testing.T, path string) {
	t.Helper()
	if err := syscall.Mkfifo(path, 0o644); err != nil {
		t.Skipf("no named pipes here: %v", err)
	}
	t.Cleanup(func() {
		if f, err := os.OpenFile(path, os.O_RDWR, 0); err == nil {
			_ = f.Close()
		}
	})
}

func returnsWithin(t *testing.T, what string, fn func()) {
	t.Helper()
	done := make(chan struct{})
	go func() {
		fn()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatalf("%s waits on a pipe", what)
	}
}

func bigFile(t *testing.T, path string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(strings.Repeat("a", MaxFileBytes+1)), 0o644); err != nil {
		t.Fatal(err)
	}
}

// A generated output can hold a skill asset larger than the cap, so the
// drift reads take no limit.
func TestReadRegular_ReadsAFileOverTheCap(t *testing.T) {
	path := filepath.Join(t.TempDir(), "data.bin")
	bigFile(t, path)
	data, err := ReadWhole(path)
	if err != nil || len(data) != MaxFileBytes+1 {
		t.Fatalf("want the whole file, got %d bytes, %v", len(data), err)
	}
	pipe := filepath.Join(t.TempDir(), "fifo")
	mkPipe(t, pipe)
	returnsWithin(t, "readRegular", func() {
		if _, err := ReadWhole(pipe); err == nil {
			t.Error("want a refusal for a pipe")
		}
	})
}

// A link to the null device turns a tool's file off, so it reads as empty.
func TestReadBoundedAndReadRegular_ReadALinkToTheNullDeviceAsEmpty(t *testing.T) {
	link := filepath.Join(t.TempDir(), "CLAUDE.md")
	if err := os.Symlink(os.DevNull, link); err != nil {
		t.Skip(err)
	}
	for name, read := range map[string]func(string) ([]byte, error){"readBounded": ReadBounded, "readRegular": ReadWhole} {
		if data, err := read(link); err != nil || len(data) != 0 {
			t.Errorf("%s: want an empty read, got %d bytes, %v", name, len(data), err)
		}
	}
}
