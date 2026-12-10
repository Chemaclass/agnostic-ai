//go:build unix

package emit

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/chemaclass/agnostic-ai/internal/projectfs"
)

// A hook script that is a pipe is a refusal that names it, not a script
// that is not found.
func TestReadHookCandidate_RefusesAPipe(t *testing.T) {
	dir := t.TempDir()
	script := filepath.Join(dir, "h.sh")
	if err := syscall.Mkfifo(script, 0o755); err != nil {
		t.Skipf("no named pipes here: %v", err)
	}
	_, _, found, err := readHookCandidate(script, script, []string{dir})
	if found || !errors.Is(err, projectfs.ErrNotRegularFile) {
		t.Fatalf("want a pipe refusal, got found=%v err=%v", found, err)
	}
}

// An output that is a pipe is refused by name, not waited on and not
// replaced with a regular file.
func TestSessionWriteFile_RefusesAnOutputThatIsAPipe(t *testing.T) {
	dir := t.TempDir()
	out := filepath.Join(dir, "CLAUDE.md")
	if err := syscall.Mkfifo(out, 0o644); err != nil {
		t.Skipf("no named pipes here: %v", err)
	}
	t.Cleanup(func() {
		if f, err := os.OpenFile(out, os.O_RDWR, 0); err == nil {
			_ = f.Close()
		}
	})
	done := make(chan error, 1)
	go func() { done <- NewSession(NewNotes(io.Discard)).WriteFile(out, "text\n", false) }()
	select {
	case err := <-done:
		if !errors.Is(err, projectfs.ErrNotRegularFile) || !strings.Contains(err.Error(), out) {
			t.Fatalf("want a refusal naming the pipe, got %v", err)
		}
		if info, err := os.Lstat(out); err != nil || info.Mode()&os.ModeNamedPipe == 0 {
			t.Errorf("the pipe must stay as it was: %v %v", info, err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("the write waits on a pipe")
	}
}

func TestReadFile_ReadsALinkToTheNullDeviceAsEmpty(t *testing.T) {
	link := filepath.Join(t.TempDir(), "CLAUDE.md")
	if err := os.Symlink(os.DevNull, link); err != nil {
		t.Skip(err)
	}
	if data, err := readFile(link, projectfs.Access{}); err != nil || len(data) != 0 {
		t.Fatalf("want an empty read, got %d bytes, %v", len(data), err)
	}
}
