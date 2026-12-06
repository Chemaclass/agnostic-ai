//go:build unix

package config

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"syscall"
	"testing"
)

// pipeAndDanglingLink makes a pipe in project and, in copyRoot, a link to
// nothing at the same name, as a preview copy holds a pipe.
func pipeAndDanglingLink(t *testing.T) (project, copyRoot string) {
	t.Helper()
	project, copyRoot = t.TempDir(), t.TempDir()
	if err := syscall.Mkfifo(filepath.Join(project, "x.md"), 0o644); err != nil {
		t.Skip(err)
	}
	if err := os.Symlink(filepath.Join(copyRoot, "missing", "x.md"), filepath.Join(copyRoot, "x.md")); err != nil {
		t.Fatal(err)
	}
	return project, copyRoot
}

// Outside a preview, a link to nothing reads as a missing file, as
// before (#4806).
func TestReadRegularFile_ReadsALinkToNothingAsMissingOutsideAPreview(t *testing.T) {
	_, copyRoot := pipeAndDanglingLink(t)
	if _, err := ReadRegularFile(filepath.Join(copyRoot, "x.md"), 0); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("got %v, want a missing file", err)
	}
}

// In a preview, a link to nothing that stands for a pipe of the project
// refuses as the read of the pipe does, without opening it (#4806).
func TestReadRegularFile_RefusesALinkToNothingThatStandsForAPipe(t *testing.T) {
	project, copyRoot := pipeAndDanglingLink(t)
	t.Cleanup(CheckLinksInOriginals(map[string]string{copyRoot: project}))
	if _, err := ReadRegularFile(filepath.Join(copyRoot, "x.md"), 0); !errors.Is(err, ErrNotRegularFile) {
		t.Fatalf("got %v, want ErrNotRegularFile", err)
	}
}

// A missing file of the project stays missing in the copy.
func TestReadRegularFile_ReadsALinkToNothingAsMissingWhenTheProjectHasNoFile(t *testing.T) {
	project, copyRoot := t.TempDir(), t.TempDir()
	if err := os.Symlink(filepath.Join(copyRoot, "missing"), filepath.Join(copyRoot, "x.md")); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(CheckLinksInOriginals(map[string]string{copyRoot: project}))
	if _, err := ReadRegularFile(filepath.Join(copyRoot, "x.md"), 0); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("got %v, want a missing file", err)
	}
}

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
	if _, err := ReadLinkedFile(local, root); !errors.Is(err, fs.ErrNotExist) {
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
	t.Cleanup(CheckLinksInOriginals(map[string]string{copyRoot: project}))
	if _, err := Load(copyRoot); !errors.Is(err, ErrNotRegularFile) {
		t.Fatalf("load: %v, want ErrNotRegularFile", err)
	}
}
