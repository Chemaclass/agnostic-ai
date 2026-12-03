package cli

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func TestApplyUserChanges_FailedWriteLeavesTheTargetUntouched(t *testing.T) {
	if runtime.GOOS == "windows" || os.Getuid() == 0 {
		t.Skip("needs a folder the process cannot write")
	}
	dir := filepath.Join(t.TempDir(), "claude")
	path := filepath.Join(dir, "settings.json")
	writeFile(t, path, "{\"a\": 1}\n")
	old := time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC)
	if err := os.Chtimes(path, old, old); err != nil {
		t.Fatal(err)
	}
	before, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(dir, 0o555); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(dir, 0o755) })

	writes := []userWrite{{path: path, data: []byte("{\"b\": 2}\n"), mode: 0o644}}
	if _, err := applyUserChanges(writes, nil, false, nil); err == nil {
		t.Fatal("a write into a read-only folder must fail")
	}
	after, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if !os.SameFile(before, after) {
		t.Error("the target must keep its inode")
	}
	if !after.ModTime().Equal(old) {
		t.Errorf("the undo must not rewrite a file the run never changed: modified %v", after.ModTime())
	}
	if got := readFile(t, path); got != "{\"a\": 1}\n" {
		t.Errorf("file = %q", got)
	}
}

func TestApplyUserChanges_FailedUndoNamesThePathLeftChanged(t *testing.T) {
	dir := t.TempDir()
	first := filepath.Join(dir, "first.json")
	second := filepath.Join(dir, "second.json")
	writeFile(t, first, "{}\n")
	writeFile(t, second, "{}\n")
	writeFailed := errors.New("disk full")
	undoFailed := errors.New("undo disk full")
	stubReplaceUserFile(t, func(path string, data []byte, mode fs.FileMode) error {
		switch {
		case path == second:
			return writeFailed
		case path == first && string(data) == "{}\n":
			return undoFailed
		}
		return replaceUserFileOnDisk(path, data, mode)
	})

	writes := []userWrite{
		{path: first, data: []byte("{\"a\": 1}\n"), mode: 0o644},
		{path: second, data: []byte("{\"b\": 2}\n"), mode: 0o644},
	}
	_, err := applyUserChanges(writes, nil, false, nil)
	if !errors.Is(err, writeFailed) || !errors.Is(err, undoFailed) {
		t.Fatalf("error must carry the cause and the failed undo: %v", err)
	}
	if !strings.Contains(err.Error(), first) {
		t.Errorf("error must name the file left changed: %v", err)
	}
}

func TestApplyUserChanges_UndoKeepsAFileAnotherToolRewrote(t *testing.T) {
	dir := t.TempDir()
	created := filepath.Join(dir, "created.json")
	failing := filepath.Join(dir, "failing.json")
	writeFile(t, failing, "{}\n")
	stubReplaceUserFile(t, func(path string, data []byte, mode fs.FileMode) error {
		if path == failing {
			if err := os.WriteFile(created, []byte("{\"tool\": true}\n"), 0o644); err != nil {
				t.Fatal(err)
			}
			return errors.New("disk full")
		}
		return replaceUserFileOnDisk(path, data, mode)
	})

	writes := []userWrite{
		{path: created, data: []byte("{\"a\": 1}\n"), mode: 0o644},
		{path: failing, data: []byte("{\"b\": 2}\n"), mode: 0o644},
	}
	if _, err := applyUserChanges(writes, nil, false, nil); err == nil {
		t.Fatal("the failing write must stop the run")
	}
	if got := readFile(t, created); got != "{\"tool\": true}\n" {
		t.Errorf("a file another tool wrote must survive the undo: %q", got)
	}
}

func TestApplyUserChanges_UndoRemovesAFileTheRunCreated(t *testing.T) {
	dir := t.TempDir()
	created := filepath.Join(dir, "created.json")
	failing := filepath.Join(dir, "failing.json")
	writeFile(t, failing, "{}\n")
	stubReplaceUserFile(t, func(path string, data []byte, mode fs.FileMode) error {
		if path == failing {
			return errors.New("disk full")
		}
		return replaceUserFileOnDisk(path, data, mode)
	})

	writes := []userWrite{
		{path: created, data: []byte("{\"a\": 1}\n"), mode: 0o644},
		{path: failing, data: []byte("{\"b\": 2}\n"), mode: 0o644},
	}
	if _, err := applyUserChanges(writes, nil, false, nil); err == nil {
		t.Fatal("the failing write must stop the run")
	}
	if _, err := os.Lstat(created); !os.IsNotExist(err) {
		t.Errorf("a file the run created must be removed: %v", err)
	}
	if got := readFile(t, failing); got != "{}\n" {
		t.Errorf("failing file = %q", got)
	}
}

func stubReplaceUserFile(t *testing.T, replace func(string, []byte, fs.FileMode) error) {
	t.Helper()
	replaceUserFile = replace
	t.Cleanup(func() { replaceUserFile = replaceUserFileOnDisk })
}
