//go:build unix

package gitquery

import (
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

// Git reads .gitignore and .git/info/exclude itself, so a pipe at either
// path blocks any Git call that reads ignore rules. The check names the
// file before Git starts.
func TestExcludeFileProblem_NamesAPipeBeforeGitStarts(t *testing.T) {
	for _, rel := range []string{".gitignore", ".git/info/exclude"} {
		t.Run(rel, func(t *testing.T) {
			Reset()
			t.Cleanup(Reset)
			dir := t.TempDir()
			git(t, dir, "init", "-q")
			path := filepath.Join(dir, filepath.FromSlash(rel))
			if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
				t.Fatal(err)
			}
			_ = os.Remove(path) // git init writes a template info/exclude
			if err := syscall.Mkfifo(path, 0o644); err != nil {
				t.Skipf("no named pipes here: %v", err)
			}
			t.Cleanup(func() {
				if f, err := os.OpenFile(path, os.O_RDWR, 0); err == nil {
					_ = f.Close()
				}
			})
			done := make(chan error, 3)
			go func() { done <- ExcludeFileProblem(dir) }()
			go func() { _, err := IgnoredOrFail(dir, filepath.Join(dir, "x.md")); done <- err }()
			go func() { _, _, err := (*Query)(nil).ignoredIn(dir, []string{filepath.Join(dir, "x.md")}); done <- err }()
			for range 3 {
				select {
				case err := <-done:
					if err == nil || !strings.Contains(err.Error(), filepath.Base(path)) || !strings.Contains(err.Error(), "pipe") {
						t.Errorf("want an error naming the pipe, got %v", err)
					}
				case <-time.After(10 * time.Second):
					t.Fatal("a Git call waits on the pipe")
				}
			}
		})
	}
}

func TestExcludeFileProblem_AcceptsAFileAndAnOutsideFolder(t *testing.T) {
	Reset()
	t.Cleanup(Reset)
	dir := t.TempDir()
	git(t, dir, "init", "-q")
	must(t, os.WriteFile(filepath.Join(dir, ".gitignore"), []byte(".env\n"), 0o644))
	if err := ExcludeFileProblem(dir); err != nil {
		t.Errorf("a plain .gitignore is no problem: %v", err)
	}
	if err := ExcludeFileProblem(t.TempDir()); err != nil {
		t.Errorf("a folder outside a work tree is no problem: %v", err)
	}
}

// Git does not follow a link at the work tree's .gitignore, so one that
// leads to a pipe is no problem; it does follow one at info/exclude.
func TestExcludeFileProblem_GitignoreLinkIsSkippedButExcludeLinkIsNot(t *testing.T) {
	Reset()
	t.Cleanup(Reset)
	dir := t.TempDir()
	git(t, dir, "init", "-q")
	pipe := filepath.Join(t.TempDir(), "pipe")
	if err := syscall.Mkfifo(pipe, 0o644); err != nil {
		t.Skipf("no named pipes here: %v", err)
	}
	t.Cleanup(func() {
		if f, err := os.OpenFile(pipe, os.O_RDWR, 0); err == nil {
			_ = f.Close()
		}
	})
	must(t, os.Symlink(pipe, filepath.Join(dir, ".gitignore")))
	if err := ExcludeFileProblem(dir); err != nil {
		t.Errorf("a link at .gitignore is not read through: %v", err)
	}
	exclude := filepath.Join(dir, ".git", "info", "exclude")
	_ = os.Remove(exclude)
	must(t, os.Symlink(pipe, exclude))
	if err := ExcludeFileProblem(dir); err == nil || !strings.Contains(err.Error(), "exclude") {
		t.Errorf("a link at info/exclude is read through: want a problem, got %v", err)
	}
}
