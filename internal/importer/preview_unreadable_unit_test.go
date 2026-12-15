//go:build !windows

package importer

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"testing"
)

// A run can leave in the copy a folder its owner cannot list, such as a
// spec folder of mode 0300 the import wrote into. The copy is removed
// all the same.
func TestRemoveImportPreviewDir_RemovesAFolderItCannotList(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root lists a folder of mode 0300")
	}
	// The removal takes only a prefixed folder right below the temp dir.
	t.Setenv("TMPDIR", t.TempDir())
	dir := filepath.Join(os.TempDir(), importPreviewDirPrefix+"locked")
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	locked := filepath.Join(dir, "project", ".agnostic-ai", "rules")
	writeFile(t, filepath.Join(locked, "p.md"), "Rule p\n")
	if err := os.Chmod(locked, 0o300); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = os.Chmod(locked, 0o700)
	})
	removeImportPreviewDir(dir)
	if _, err := os.Lstat(dir); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("the preview copy is still there: %v", err)
	}
}

// The open of a file can fail although its mode lets its owner read it,
// as when an access list denies the read. The copy must still hold it
// as a file nobody reads, so a reader there fails as in the project.
func TestLockedPreviewFile_HoldsNoReadPermission(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root reads any file")
	}
	to := filepath.Join(t.TempDir(), "f")
	if err := lockedPreviewFile(to, 0o644); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(to, 0o600) })
	info, err := os.Stat(to)
	if err != nil {
		t.Fatal(err)
	}
	if got := info.Mode().Perm(); got&0o444 != 0 {
		t.Fatalf("the copy of an unreadable file has mode %v, readable", got)
	}
	if _, err := os.ReadFile(to); !errors.Is(err, fs.ErrPermission) {
		t.Fatalf("a read of the copy ends with %v, want permission denied", err)
	}
}
