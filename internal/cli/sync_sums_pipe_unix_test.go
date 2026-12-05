//go:build unix

package cli

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"

	"github.com/chemaclass/agnostic-ai/internal/spec"
)

// The sums sync records read each spec and skill file again after the
// load, so a pipe or device in a skill folder must not be waited on or
// read to its end.
// The device is /dev/null: the sum reads without a limit, so an endless
// device would run away if the refusal regressed.
func TestEntrySum_LeavesAPipeAndADeviceInASkillFolderUnread(t *testing.T) {
	dir := t.TempDir()
	skill := filepath.Join(dir, "SKILL.md")
	if err := os.WriteFile(skill, []byte("---\nname: s\ndescription: d\n---\nb\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	pipe := filepath.Join(dir, "run.sh")
	if err := syscall.Mkfifo(pipe, 0o644); err != nil {
		t.Skipf("no named pipes here: %v", err)
	}
	t.Cleanup(func() {
		if f, err := os.OpenFile(pipe, os.O_RDWR, 0); err == nil {
			_ = f.Close()
		}
	})
	if err := os.Symlink("/dev/null", filepath.Join(dir, "null.sh")); err != nil {
		t.Skip(err)
	}
	done := make(chan string, 1)
	go func() { done <- entrySum(spec.Entry{Name: "s", Path: skill}) }()
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("the sum waits on a pipe or reads a device")
	}
}
