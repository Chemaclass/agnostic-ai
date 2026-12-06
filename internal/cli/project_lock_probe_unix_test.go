//go:build !windows

package cli

import (
	"os"
	"path/filepath"
	"testing"
)

// The lock path names a pipe, as when the check looked at it, while the
// file the check opened is regular: another process swapped them. The
// probe must leave that file as it was (#4874).
func TestProbeProjectLockFile_WritesNothingToAnOpenedRegularFile(t *testing.T) {
	dir := t.TempDir()
	pipe := filepath.Join(dir, projectLockName)
	fifoAt(t, pipe)
	regular := filepath.Join(dir, "swapped")
	if err := os.WriteFile(regular, []byte("AAAAAAAA"), 0o600); err != nil {
		t.Fatal(err)
	}
	file, err := os.OpenFile(regular, os.O_RDWR, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = file.Close() }()
	if err := probeProjectLockFile(file, pipe); err != nil {
		t.Fatalf("probe of a regular file: %v", err)
	}
	if data, err := os.ReadFile(regular); err != nil || string(data) != "AAAAAAAA" {
		t.Errorf("the probe changed the opened file to %q (%v)", data, err)
	}
}
