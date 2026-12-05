//go:build unix

package cli

import (
	"strings"
	"syscall"
	"testing"
	"time"
)

func TestPacksCheck_RefusesAFileThatIsNotRegularInsteadOfWaitingOnIt(t *testing.T) {
	makePackCheckFixture(t)
	if err := syscall.Mkfifo("pack/skills/guide/notes.md", 0o644); err != nil {
		t.Skipf("no FIFO here: %v", err)
	}
	done := make(chan error, 1)
	go func() {
		_, err := runCLI(t, "packs", "check", "pack")
		done <- err
	}()
	select {
	case err := <-done:
		if err == nil || !strings.Contains(err.Error(), "notes.md") {
			t.Errorf("a FIFO in the pack did not stop the check naming it: %v", err)
		}
	case <-time.After(20 * time.Second):
		t.Fatal("packs check waits on a FIFO in the pack")
	}
}
