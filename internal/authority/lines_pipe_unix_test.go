//go:build unix

package authority

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"

	"github.com/chemaclass/agnostic-ai/internal/spec"
)

func TestLineIndex_DoesNotWaitOnAPipeAtAnEntryPath(t *testing.T) {
	pipe := filepath.Join(t.TempDir(), "fifo")
	if err := syscall.Mkfifo(pipe, 0o644); err != nil {
		t.Skipf("no named pipes here: %v", err)
	}
	t.Cleanup(func() {
		if f, err := os.OpenFile(pipe, os.O_RDWR, 0); err == nil {
			_ = f.Close()
		}
	})
	done := make(chan *specDoc, 1)
	go func() { done <- newLineIndex().doc(spec.Entry{Path: pipe}) }()
	select {
	case d := <-done:
		if d != nil {
			t.Error("want no document for a pipe")
		}
	case <-time.After(10 * time.Second):
		t.Fatal("the line index waits on a pipe")
	}
}
