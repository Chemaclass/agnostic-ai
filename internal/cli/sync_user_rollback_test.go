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

	"github.com/chemaclass/agnostic-ai/internal/atomicfile"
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
	_, err := applyUserChanges(writes, nil, false, nil)
	if err == nil || !strings.Contains(err.Error(), "could not undo "+created) {
		t.Fatalf("error must name the file another tool wrote: %v", err)
	}
	if got := readFile(t, created); got != "{\"tool\": true}\n" {
		t.Errorf("a file another tool wrote must survive the undo: %q", got)
	}
}

func TestApplyUserChanges_UndoKeepsTheBackupOfAFileItCannotRestore(t *testing.T) {
	dir := t.TempDir()
	first := filepath.Join(dir, "first.json")
	failing := filepath.Join(dir, "failing.json")
	writeFile(t, first, "ORIGINAL\n")
	writeFile(t, failing, "{}\n")
	stubReplaceUserFile(t, func(path string, data []byte, mode fs.FileMode) error {
		if path == failing {
			if err := os.WriteFile(first, []byte("TOOL\n"), 0o644); err != nil {
				t.Fatal(err)
			}
			return errors.New("disk full")
		}
		return replaceUserFileOnDisk(path, data, mode)
	})

	writes := []userWrite{
		{path: first, data: []byte("SYNC\n"), mode: 0o644},
		{path: failing, data: []byte("{\"b\": 2}\n"), mode: 0o644},
	}
	_, err := applyUserChanges(writes, nil, true, nil)
	if err == nil || !strings.Contains(err.Error(), "could not undo "+first) || !strings.Contains(err.Error(), first+".bak") {
		t.Fatalf("error must name the file left changed and its backup: %v", err)
	}
	if got := readFile(t, first); got != "TOOL\n" {
		t.Errorf("the undo must keep the tool's bytes: %q", got)
	}
	if got := readFile(t, first+".bak"); got != "ORIGINAL\n" {
		t.Errorf("the backup must keep the bytes from before the run: %q", got)
	}
}

func TestApplyUserChanges_UndoRemovesFoldersTheRunCreated(t *testing.T) {
	root := t.TempDir()
	created := filepath.Join(root, "a", "b", "SKILL.md")
	failing := filepath.Join(root, "failing.json")
	writeFile(t, failing, "{}\n")
	stubReplaceUserFile(t, func(path string, data []byte, mode fs.FileMode) error {
		if path == failing {
			return errors.New("disk full")
		}
		return replaceUserFileOnDisk(path, data, mode)
	})

	writes := []userWrite{
		{path: created, data: []byte("skill\n"), mode: 0o644},
		{path: failing, data: []byte("{\"b\": 2}\n"), mode: 0o644},
	}
	if _, err := applyUserChanges(writes, nil, false, nil); err == nil || strings.Contains(err.Error(), "could not undo") {
		t.Fatalf("the failing write must stop the run and undo cleanly: %v", err)
	}
	if _, err := os.Lstat(filepath.Join(root, "a")); !os.IsNotExist(err) {
		t.Errorf("a folder the run created must be removed: %v", err)
	}
}

func TestApplyUserChanges_UndoKeepsACreatedFolderAnotherToolFilled(t *testing.T) {
	root := t.TempDir()
	created := filepath.Join(root, "a", "b", "SKILL.md")
	other := filepath.Join(root, "a", "other.md")
	failing := filepath.Join(root, "failing.json")
	writeFile(t, failing, "{}\n")
	stubReplaceUserFile(t, func(path string, data []byte, mode fs.FileMode) error {
		if path == failing {
			writeFile(t, other, "tool\n")
			return errors.New("disk full")
		}
		return replaceUserFileOnDisk(path, data, mode)
	})

	writes := []userWrite{
		{path: created, data: []byte("skill\n"), mode: 0o644},
		{path: failing, data: []byte("{\"b\": 2}\n"), mode: 0o644},
	}
	if _, err := applyUserChanges(writes, nil, false, nil); err == nil || strings.Contains(err.Error(), "could not undo") {
		t.Fatalf("a folder holding another file is not an undo failure: %v", err)
	}
	if got := readFile(t, other); got != "tool\n" {
		t.Errorf("other = %q", got)
	}
	if _, err := os.Lstat(filepath.Join(root, "a", "b")); !os.IsNotExist(err) {
		t.Errorf("the empty folder the run created must be removed: %v", err)
	}
}

func TestApplyUserChanges_StopAfterAWriteDoesNotSayNothingWasWritten(t *testing.T) {
	dir := t.TempDir()
	first := filepath.Join(dir, "first.json")
	shared := filepath.Join(dir, "shared.json")
	removed := filepath.Join(dir, "removed.json")
	writeFile(t, shared, "{\"tool\": true}\n")
	writeFile(t, removed, "{\"tool\": true}\n")

	for name, run := range map[string]func() error{
		"write": func() error {
			writes := []userWrite{
				{path: first, data: []byte("{\"a\": 1}\n"), mode: 0o644},
				{path: shared, data: []byte("{\"b\": 2}\n"), mode: 0o644, planned: &diskSnapshot{data: []byte("{}\n")}},
			}
			_, err := applyUserChanges(writes, nil, false, nil)
			return err
		},
		"removal": func() error {
			writes := []userWrite{{path: first, data: []byte("{\"a\": 1}\n"), mode: 0o644}}
			guards := map[string]*diskSnapshot{removed: {data: []byte("{}\n")}}
			_, err := applyUserChanges(writes, []string{removed}, false, guards)
			return err
		},
	} {
		err := run()
		if err == nil || !strings.Contains(err.Error(), "changed while sync ran") || strings.Contains(err.Error(), "nothing was written") {
			t.Errorf("%s: err = %v, want the stop without \"nothing was written\"", name, err)
		}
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

func TestApplyUserChanges_UndoNamesACreatedFileItCannotRead(t *testing.T) {
	dir := t.TempDir()
	created := filepath.Join(dir, "created.json")
	failing := filepath.Join(dir, "failing.json")
	writeFile(t, failing, "{}\n")
	stubReplaceUserFile(t, func(path string, data []byte, mode fs.FileMode) error {
		if path == failing {
			if err := os.Remove(created); err != nil {
				t.Fatal(err)
			}
			if err := os.Mkdir(created, 0o755); err != nil {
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
	_, err := applyUserChanges(writes, nil, false, nil)
	if err == nil || !strings.Contains(err.Error(), "could not undo "+created) {
		t.Fatalf("error must name the created file it could not check: %v", err)
	}
}

func TestApplyUserChanges_UndoKeepsAnExistingFileAnotherToolRewrote(t *testing.T) {
	dir := t.TempDir()
	first := filepath.Join(dir, "first.json")
	failing := filepath.Join(dir, "failing.json")
	writeFile(t, first, "{}\n")
	writeFile(t, failing, "{}\n")
	stubReplaceUserFile(t, func(path string, data []byte, mode fs.FileMode) error {
		if path == failing {
			if err := os.WriteFile(first, []byte("{\"tool\": true}\n"), 0o644); err != nil {
				t.Fatal(err)
			}
			return errors.New("disk full")
		}
		return replaceUserFileOnDisk(path, data, mode)
	})

	writes := []userWrite{
		{path: first, data: []byte("{\"a\": 1}\n"), mode: 0o644},
		{path: failing, data: []byte("{\"b\": 2}\n"), mode: 0o644},
	}
	_, err := applyUserChanges(writes, nil, false, nil)
	if err == nil || !strings.Contains(err.Error(), "could not undo "+first) {
		t.Fatalf("error must name the file another tool rewrote: %v", err)
	}
	if got := readFile(t, first); got != "{\"tool\": true}\n" {
		t.Errorf("the undo must keep the tool's bytes: %q", got)
	}
}

func TestApplyUserChanges_FailedBackupLeavesTheOldBackupUntouched(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "settings.json")
	bak := path + ".bak"
	writeFile(t, path, "{\"a\": 1}\n")
	writeFile(t, bak, "{\"old\": true}\n")
	before := agedFile(t, bak)
	stubReplaceUserFile(t, func(p string, data []byte, mode fs.FileMode) error {
		if p == bak && string(data) == "{\"a\": 1}\n" {
			return errors.New("disk full")
		}
		return replaceUserFileOnDisk(p, data, mode)
	})

	writes := []userWrite{{path: path, data: []byte("{\"b\": 2}\n"), mode: 0o644}}
	if _, err := applyUserChanges(writes, nil, true, nil); err == nil {
		t.Fatal("a failed backup must stop the write")
	}
	assertUntouched(t, bak, before, "{\"old\": true}\n")
	if got := readFile(t, path); got != "{\"a\": 1}\n" {
		t.Errorf("file = %q", got)
	}
}

func TestApplyUserChanges_FailedRemovalLeavesTheFileUntouched(t *testing.T) {
	if runtime.GOOS == "windows" || os.Getuid() == 0 {
		t.Skip("needs a folder the process cannot write")
	}
	dir := filepath.Join(t.TempDir(), "skills")
	path := filepath.Join(dir, "SKILL.md")
	writeFile(t, path, "skill\n")
	before := agedFile(t, path)
	if err := os.Chmod(dir, 0o555); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(dir, 0o755) })

	_, err := applyUserChanges(nil, []string{path}, false, nil)
	if err == nil || strings.Contains(err.Error(), "could not undo") {
		t.Fatalf("the removal must fail with nothing to undo: %v", err)
	}
	assertUntouched(t, path, before, "skill\n")
}

func TestApplyUserChanges_FailedLinkRemovalRestoresOnlyTheTarget(t *testing.T) {
	if runtime.GOOS == "windows" || os.Getuid() == 0 {
		t.Skip("needs a folder the process cannot write")
	}
	link, target := symlinkedUserTestFile(t, "{}\n")
	dir := filepath.Dir(link)
	if err := os.Chmod(dir, 0o555); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(dir, 0o755) })
	guards := map[string]*diskSnapshot{link: {data: []byte("{}\n")}}

	_, err := applyUserChanges(nil, []string{link}, false, guards)
	if err == nil || strings.Contains(err.Error(), "could not undo") {
		t.Fatalf("the link removal must fail and the target come back: %v", err)
	}
	if got := readFile(t, target); got != "{}\n" {
		t.Errorf("target = %q", got)
	}
	if got, err := os.Readlink(link); err != nil || got != target {
		t.Errorf("the symlink must stay: %q, %v", got, err)
	}
}

func agedFile(t *testing.T, path string) os.FileInfo {
	t.Helper()
	old := time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC)
	if err := os.Chtimes(path, old, old); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	return info
}

func assertUntouched(t *testing.T, path string, before os.FileInfo, want string) {
	t.Helper()
	after, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if !os.SameFile(before, after) || !after.ModTime().Equal(before.ModTime()) {
		t.Errorf("%s must not be rewritten", path)
	}
	if got := readFile(t, path); got != want {
		t.Errorf("%s = %q", path, got)
	}
}

func TestReplaceUserFileOnDisk_CreatesNewFilesWithTheirModeAndReplacesOldOnes(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "new.json")
	if err := replaceUserFileOnDisk(path, []byte("new"), 0o600); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(path)
	if err != nil || info.Mode().Perm() != 0o600 && runtime.GOOS != "windows" {
		t.Errorf("new file mode = %v, %v", info.Mode().Perm(), err)
	}
	if err := replaceUserFileOnDisk(path, []byte("again"), 0o644); err != nil {
		t.Fatal(err)
	}
	if data, _ := os.ReadFile(path); string(data) != "again" {
		t.Errorf("replaced file holds %q", data)
	}
}

func TestApplyUserChanges_RefusesAFileAnotherToolCreatedSinceTheCheck(t *testing.T) {
	dir := t.TempDir()
	first := filepath.Join(dir, "first.json")
	late := filepath.Join(dir, "late.json")
	stubReplaceUserFile(t, func(path string, data []byte, mode fs.FileMode) error {
		if path == late {
			writeFile(t, late, "{\"tool\": true}\n")
			return atomicfile.Create(path, data, mode)
		}
		return replaceUserFileOnDisk(path, data, mode)
	})

	writes := []userWrite{
		{path: first, data: []byte("{\"a\": 1}\n"), mode: 0o644},
		{path: late, data: []byte("{\"b\": 2}\n"), mode: 0o644},
	}
	_, err := applyUserChanges(writes, nil, false, nil)
	if !errors.Is(err, fs.ErrExist) {
		t.Fatalf("want the run to stop on the file that appeared: %v", err)
	}
	if got := readFile(t, late); got != "{\"tool\": true}\n" {
		t.Errorf("the other tool's file = %q", got)
	}
	if _, err := os.Lstat(first); !os.IsNotExist(err) {
		t.Errorf("a file the run created must be removed: %v", err)
	}
	if entries, _ := os.ReadDir(dir); len(entries) != 1 {
		t.Errorf("leftover files: %v", entries)
	}
}
