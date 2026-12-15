//go:build !windows

package importer

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/chemaclass/agnostic-ai/internal/projectfs"
)

// A regular file the walk saw can be swapped for a pipe before the copy
// opens it. The open must not wait for a writer, and the copy must turn
// the pipe away instead of reading it.
func TestCopyPreviewFile_TurnsAwayAPipeSwappedInAfterTheCheck(t *testing.T) {
	dir := t.TempDir()
	pipe := filepath.Join(dir, "p")
	makeSpecialFile(t, pipe, "pipe")
	stop := releasePipesAfter(5*time.Second, dir)
	defer stop()
	err := copyPreviewFile(pipe, filepath.Join(dir, "copy"), 0o644)
	if stop() {
		t.Fatal("the copy waited on the pipe")
	}
	if !errors.Is(err, errPreviewNotAFile) {
		t.Fatalf("copy of a pipe ends with %v, want %v", err, errPreviewNotAFile)
	}
	if _, err := os.Lstat(filepath.Join(dir, "copy")); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("the copy wrote a file for the pipe: %v", err)
	}
}

// A socket swapped in after the check fails the open itself, before the
// opened file can be checked; the copy turns it away all the same.
func TestCopyPreviewFile_TurnsAwayASocketSwappedInAfterTheCheck(t *testing.T) {
	dir := t.TempDir()
	sock := filepath.Join(dir, "s")
	makeSpecialFile(t, sock, "socket")
	if err := copyPreviewFile(sock, filepath.Join(dir, "copy"), 0o644); !errors.Is(err, errPreviewNotAFile) {
		t.Fatalf("copy of a socket ends with %v, want %v", err, errPreviewNotAFile)
	}
}

// The copy holds a pipe it met as a regular file as a link to a name in
// the copy that holds nothing, so a read there finds nothing.
func TestPreviewCopier_HoldsAPipeSwappedInAsALinkToNothing(t *testing.T) {
	dir := t.TempDir()
	pipe := filepath.Join(dir, "src", "p")
	makeSpecialFile(t, pipe, "pipe")
	info, err := os.Lstat(pipe)
	if err != nil {
		t.Fatal(err)
	}
	dst := filepath.Join(dir, "copy")
	if err := os.MkdirAll(filepath.Join(dst, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	stop := releasePipesAfter(5*time.Second, dir)
	defer stop()
	c := previewCopier{dstRoot: dst, files: map[previewFileKey][]previewCopiedFile{}}
	to := filepath.Join(dst, "sub", "p")
	if err := c.copyFile(pipe, to, info); err != nil {
		t.Fatal(err)
	}
	if stop() {
		t.Fatal("the copy waited on the pipe")
	}
	raw, err := os.Readlink(to)
	if err != nil {
		t.Fatalf("the copy holds no link for the pipe: %v", err)
	}
	if want := filepath.Join("..", projectfs.PreviewNotAFileDir, "p"); raw != want {
		t.Fatalf("the link points at %q, want %q", raw, want)
	}
	if _, err := os.Stat(to); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("the link leads to something: %v", err)
	}
}
