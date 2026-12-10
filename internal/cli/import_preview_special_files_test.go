//go:build !windows

package cli

import (
	"errors"
	"io/fs"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/projectfs"
	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

// makeSpecialFile makes a named pipe or a socket at path.
func makeSpecialFile(t *testing.T, path, kind string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	switch kind {
	case "pipe":
		if err := syscall.Mkfifo(path, 0o644); err != nil {
			t.Skipf("mkfifo: %v", err)
		}
	case "socket":
		// Bound by its base name: a socket path has a short length limit.
		wd, err := os.Getwd()
		if err != nil {
			t.Fatal(err)
		}
		testutil.Chdir(t, filepath.Dir(path))
		l, err := net.Listen("unix", filepath.Base(path))
		if err != nil {
			t.Skipf("listen unix: %v", err)
		}
		l.(*net.UnixListener).SetUnlinkOnClose(false)
		_ = l.Close()
		testutil.Chdir(t, wd)
	default:
		t.Fatalf("unknown kind %q", kind)
	}
}

// releasePipesAfter opens each pipe below roots for writing, again and
// again, once d has passed, so a reader blocked on one gets an end of
// file and the test fails instead of hanging. The returned func stops
// it and reports whether it had to release a reader.
func releasePipesAfter(d time.Duration, roots ...string) func() bool {
	var mu sync.Mutex
	stopped, fired := false, false
	stop := make(chan struct{})
	timer := time.AfterFunc(d, func() {
		for {
			select {
			case <-stop:
				return
			default:
			}
			for _, root := range roots {
				_ = filepath.WalkDir(root, func(p string, e os.DirEntry, err error) error {
					if err == nil && e.Type()&os.ModeNamedPipe != 0 {
						if f, err := os.OpenFile(p, os.O_WRONLY|syscall.O_NONBLOCK, 0); err == nil {
							mu.Lock()
							fired = true
							mu.Unlock()
							_ = f.Close()
						}
					}
					return nil
				})
			}
			time.Sleep(50 * time.Millisecond)
		}
	})
	return func() bool {
		timer.Stop()
		mu.Lock()
		defer mu.Unlock()
		if !stopped {
			stopped = true
			close(stop)
		}
		return fired
	}
}

// A pipe, a socket or a device has no bytes to copy: opening a pipe
// waits for a writer, a socket cannot be opened. A real import that
// reads no such entry ends at once, so its preview must too, with the
// same plan. Each preview runs under a deadline that releases a reader
// blocked on a pipe, so a regression fails instead of hanging.
func TestImportPreview_DoesNotOpenAPipeOrSocketTheImportDoesNotRead(t *testing.T) {
	const ignore = "private/\nfifo-dir/\n"
	cases := []struct {
		name, source string
		// special is the path, project-relative or below the outside
		// folder when it starts with "out/", of the pipe or socket.
		special string
		// links maps a link to its target, both read like special.
		links map[string]string
		// stops is set when the import and the preview both stop.
		stops bool
	}{
		{name: "link behind a folder link out of the project", source: "codex",
			special: "out/p", links: map[string]string{"sub": "out", "out/pl": "p"}},
		{name: "link behind a folder link to an ignored folder", source: "codex",
			special: "fifo-dir/p", links: map[string]string{"sub": "private", "private/pl": "../fifo-dir/p"}},
		{name: "link at the root to an ignored folder", source: "codex",
			special: "fifo-dir/p", links: map[string]string{"pl": "fifo-dir/p"}},
		{name: "link at the root to an ignored folder, claude", source: "claude",
			special: "fifo-dir/p", links: map[string]string{"pl": "fifo-dir/p"}},
		{name: "instructions file an importer opens by name, linked to an ignored folder", source: "claude",
			special: "fifo-dir/p", links: map[string]string{"CLAUDE.md": "fifo-dir/p"}, stops: true},
		{name: "instructions file an importer opens by name, linked out of the project", source: "codex",
			special: "out/p", links: map[string]string{"AGENTS.md": "out/p"}, stops: true},
		{name: "file the import writes, linked to an ignored folder", source: "claude",
			special: "fifo-dir/p", links: map[string]string{".agnostic-ai/AGNOSTIC_AI.md": "../fifo-dir/p"}, stops: true},
		{name: "rule in a tool folder, linked to an ignored folder", source: "claude",
			special: "fifo-dir/p", links: map[string]string{".claude/rules/pl.md": "../../fifo-dir/p"}, stops: true},
	}
	for _, kind := range []string{"pipe", "socket"} {
		for _, tc := range cases {
			t.Run(kind+"/"+tc.name, func(t *testing.T) {
				var roots []string
				place := func(root, outside, p string) string {
					if rest, ok := cutOut(p); ok {
						return filepath.Join(outside, rest)
					}
					return filepath.Join(root, p)
				}
				build := func(t *testing.T, root, outside string) {
					t.Helper()
					roots = append(roots, root, outside)
					writeFile(t, filepath.Join(root, config.ConfigFileName), "version: 1\ntargets: [claude, codex]\n")
					writeFile(t, filepath.Join(root, ".gitignore"), ignore)
					if tc.links["AGENTS.md"] == "" {
						writeFile(t, filepath.Join(root, "AGENTS.md"), "# Notes\n")
					}
					writeFile(t, filepath.Join(root, "private", "keep.txt"), "kept\n")
					if err := os.MkdirAll(outside, 0o755); err != nil {
						t.Fatal(err)
					}
					makeSpecialFile(t, place(root, outside, tc.special), kind)
					for link, target := range tc.links {
						at := place(root, outside, link)
						if rest, ok := cutOut(target); ok {
							rel, err := filepath.Rel(filepath.Dir(at), filepath.Join(outside, rest))
							if err != nil {
								t.Fatal(err)
							}
							target = rel
						}
						if err := os.MkdirAll(filepath.Dir(at), 0o755); err != nil {
							t.Fatal(err)
						}
						testutil.SymlinkOrSkip(t, target, at)
					}
				}
				var stop func() bool
				_, err := previewAndImport(t, func(t *testing.T, root, outside string) {
					t.Helper()
					build(t, root, outside)
					if len(roots) == 4 {
						stop = releasePipesAfter(5*time.Second, roots...)
						t.Cleanup(func() { stop() })
					}
				}, tc.source)
				if stop != nil && stop() {
					t.Fatal("the preview or the import waited on a pipe")
				}
				if (err != nil) != tc.stops {
					t.Fatalf("the preview ends with %v, want stop=%v", err, tc.stops)
				}
				// The import refuses the link before it opens anything.
				if err != nil && !strings.HasPrefix(err.Error(), "refusing to read ") {
					t.Fatalf("the preview ends with %v, want the refusal of the import", err)
				}
			})
		}
	}
}

// cutOut returns p below the outside folder when p starts with "out".
func cutOut(p string) (string, bool) {
	if p == "out" {
		return ".", true
	}
	return strings.CutPrefix(p, "out/")
}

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
