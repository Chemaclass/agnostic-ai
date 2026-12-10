//go:build unix

package config

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"syscall"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/projectfs"
)

// Outside a preview, a personal config that links to nothing is skipped
// and a linked read of it is a missing file, as before (#4813).
func TestLoad_SkipsAPersonalConfigLinkedToNothingOutsideAPreview(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, ConfigFileName), []byte("version: 1\ntargets: [claude]\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	local := filepath.Join(root, LocalOverrideFileName)
	if err := os.Symlink(filepath.Join(root, "missing.yaml"), local); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(root); err != nil {
		t.Fatalf("load: %v", err)
	}
	if _, err := projectfs.ReadLinkedFile(local, root); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("linked read: %v, want a missing file", err)
	}
}

// In a preview, a personal config that stands for a pipe refuses as the
// read of the pipe does (#4813).
func TestLoad_RefusesAPersonalConfigThatStandsForAPipe(t *testing.T) {
	project, copyRoot := t.TempDir(), t.TempDir()
	for _, dir := range []string{project, copyRoot} {
		if err := os.WriteFile(filepath.Join(dir, ConfigFileName), []byte("version: 1\ntargets: [claude]\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := syscall.Mkfifo(filepath.Join(project, LocalOverrideFileName), 0o644); err != nil {
		t.Skip(err)
	}
	if err := os.Symlink(filepath.Join(copyRoot, "missing", "x"), filepath.Join(copyRoot, LocalOverrideFileName)); err != nil {
		t.Fatal(err)
	}
	access := (projectfs.Access{}).WithPreviewCopies(map[string]string{copyRoot: project})
	if _, _, err := LoadWithAccess(copyRoot, access); !errors.Is(err, projectfs.ErrNotRegularFile) {
		t.Fatalf("load: %v, want ErrNotRegularFile", err)
	}
}
