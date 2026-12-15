//go:build !windows

package importer

import (
	"os"
	"path/filepath"
	"testing"
)

// A folder the copy locks keeps that lock when the project's modes apply.
func TestPreviewModes_KeepALockedFolderLocked(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "rules")
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(dir, 0o700) })
	modes := &previewModes{}
	modes.keepDir(dir, 0o555)
	modes.lock(dir, 0o111)
	if err := modes.apply(); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(dir)
	if err != nil {
		t.Fatal(err)
	}
	if got := info.Mode().Perm(); got != 0o111 {
		t.Fatalf("mode = %v, want the locked 0111", got)
	}
}
