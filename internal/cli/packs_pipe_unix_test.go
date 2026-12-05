//go:build unix

package cli

import (
	"bytes"
	"errors"
	"net"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

// withinDeadline runs fn and fails the test when it does not return, so a
// copy that waits on a pipe fails fast. A stuck call is released by
// opening the pipe for writing, which a test that makes one passes in
// unblock.
func withinDeadline(t *testing.T, what string, unblock func(), fn func() error) error {
	t.Helper()
	done := make(chan error, 1)
	go func() { done <- fn() }()
	select {
	case err := <-done:
		return err
	case <-time.After(15 * time.Second):
		if unblock != nil {
			unblock()
		}
		t.Fatalf("%s waits on a pipe in the pack", what)
		return nil
	}
}

func releasePipe(path string) func() {
	return func() {
		if f, err := os.OpenFile(path, os.O_WRONLY|syscall.O_NONBLOCK, 0); err == nil {
			_ = f.Close()
		}
	}
}

func makePipePack(t *testing.T, root, name string) (pack, pipe string) {
	t.Helper()
	pack = filepath.Join(root, name)
	writeFile(t, filepath.Join(pack, "rules", "x.md"), "---\nname: x\n---\nv1")
	pipe = filepath.Join(pack, "skills", "s", "pipe")
	if err := os.MkdirAll(filepath.Dir(pipe), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := syscall.Mkfifo(pipe, 0o644); err != nil {
		t.Skipf("no FIFO here: %v", err)
	}
	return pack, pipe
}

func TestPacksAdd_ALocalPackHoldingAPipeIsRefusedAtOnce(t *testing.T) {
	root := testutil.TempCwd(t)
	pack, pipe := makePipePack(t, root, "shared")

	var out bytes.Buffer
	err := withinDeadline(t, "packs add", releasePipe(pipe), func() error {
		return runPacksAdd(t.Context(), root, pack, "", &out)
	})

	if err == nil || !strings.Contains(err.Error(), "not a regular file") || !strings.Contains(err.Error(), "pipe") {
		t.Fatalf("err = %v, want a refusal that names the pipe as not a regular file", err)
	}
	if _, statErr := os.Lstat(filepath.Join(root, packsDir, "shared")); !errors.Is(statErr, os.ErrNotExist) {
		t.Errorf("a refused add left a pack behind: %v", statErr)
	}
	if _, statErr := os.Lstat(filepath.Join(root, packsLockfile)); !errors.Is(statErr, os.ErrNotExist) {
		t.Errorf("a refused add wrote a lockfile entry: %v", statErr)
	}
}

func TestPacksAdd_ALocalPackLinkingToAPipeInsideItIsRefused(t *testing.T) {
	root := testutil.TempCwd(t)
	pack, pipe := makePipePack(t, root, "shared")
	if err := os.Symlink(filepath.Join("..", "skills", "s", "pipe"), filepath.Join(pack, "rules", "linked.md")); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}

	var out bytes.Buffer
	err := withinDeadline(t, "packs add", releasePipe(pipe), func() error {
		return runPacksAdd(t.Context(), root, pack, "", &out)
	})

	if err == nil || !strings.Contains(err.Error(), "not a regular file") {
		t.Fatalf("err = %v, want a refusal that names the link target as not a regular file", err)
	}
}

func TestPacksAdd_ALocalPackHoldingASocketIsRefused(t *testing.T) {
	root := testutil.TempCwd(t)
	pack := filepath.Join(root, "shared")
	writeFile(t, filepath.Join(pack, "rules", "x.md"), "---\nname: x\n---\nv1")
	listener, err := net.Listen("unix", filepath.Join(pack, "rules", "s"))
	if err != nil {
		t.Skipf("no unix socket here: %v", err)
	}
	t.Cleanup(func() { _ = listener.Close() })

	var out bytes.Buffer
	err = withinDeadline(t, "packs add", nil, func() error {
		return runPacksAdd(t.Context(), root, pack, "", &out)
	})

	if err == nil || !strings.Contains(err.Error(), "not a regular file") {
		t.Fatalf("err = %v, want a refusal that names the socket as not a regular file", err)
	}
}

func TestPacksUpdate_ALocalPackThatNowHoldsAPipeIsRefusedAndKeepsTheInstalledPack(t *testing.T) {
	root := testutil.TempCwd(t)
	pack := filepath.Join(root, "shared")
	writeFile(t, filepath.Join(pack, "rules", "x.md"), "---\nname: x\n---\nv1")
	var out bytes.Buffer
	if err := runPacksAdd(t.Context(), root, pack, "", &out); err != nil {
		t.Fatalf("add: %v", err)
	}
	lockBefore, err := os.ReadFile(filepath.Join(root, packsLockfile))
	if err != nil {
		t.Fatal(err)
	}
	pipe := filepath.Join(pack, "skills", "s", "pipe")
	if err := os.MkdirAll(filepath.Dir(pipe), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := syscall.Mkfifo(pipe, 0o644); err != nil {
		t.Skipf("no FIFO here: %v", err)
	}

	out.Reset()
	err = withinDeadline(t, "packs update", releasePipe(pipe), func() error {
		return runPacksUpdate(t.Context(), root, "", false, &out)
	})

	if err == nil || !strings.Contains(err.Error(), "not a regular file") {
		t.Fatalf("err = %v, want a refusal that names the pipe as not a regular file", err)
	}
	if got, _ := os.ReadFile(filepath.Join(root, packsDir, "shared", "rules", "x.md")); !strings.Contains(string(got), "v1") {
		t.Errorf("the installed pack changed: %q", got)
	}
	if _, statErr := os.Lstat(filepath.Join(root, packsDir, "shared", "skills")); !errors.Is(statErr, os.ErrNotExist) {
		t.Errorf("the installed pack gained the new folder: %v", statErr)
	}
	if lockAfter, _ := os.ReadFile(filepath.Join(root, packsLockfile)); !bytes.Equal(lockAfter, lockBefore) {
		t.Errorf("the lockfile changed:\n%s", lockAfter)
	}
}

func TestCheckPackEntry_NamesWhatIsNotARegularFileFolderOrLink(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "file"), "x")
	pipe := filepath.Join(dir, "pipe")
	if err := syscall.Mkfifo(pipe, 0o644); err != nil {
		t.Skipf("no FIFO here: %v", err)
	}
	for name, target := range map[string]string{"link-file": "file", "link-dir": ".", "link-pipe": "pipe", "link-broken": "missing"} {
		if err := os.Symlink(target, filepath.Join(dir, name)); err != nil {
			t.Skipf("symlinks unavailable: %v", err)
		}
	}
	for name, wantRefused := range map[string]bool{
		"file": false, "link-file": false, "link-dir": false, ".": false,
		"pipe": true, "link-pipe": true,
	} {
		err := checkPackEntry(filepath.Join(dir, name))
		if refused := errors.Is(err, errNotRegularEntry); refused != wantRefused || (err != nil) != wantRefused {
			t.Errorf("checkPackEntry(%q) = %v, want refused = %v", name, err, wantRefused)
		}
	}
	if err := checkPackEntry(filepath.Join(dir, "link-broken")); err == nil || errors.Is(err, errNotRegularEntry) {
		t.Errorf("a link to nothing = %v, want the read error, not a refusal as a pipe", err)
	}
}

func TestIsWaitingKind_LetsAnIrregularEntryThrough(t *testing.T) {
	if isWaitingKind(os.ModeIrregular) {
		t.Error("a reparse point that is no link reads, so it is not refused")
	}
	for _, mode := range []os.FileMode{os.ModeNamedPipe, os.ModeSocket, os.ModeDevice, os.ModeDevice | os.ModeCharDevice} {
		if !isWaitingKind(mode) {
			t.Errorf("%v is refused", mode)
		}
	}
}

func TestPacksApply_ALocalPackHoldingAPipeIsRefusedAtOnce(t *testing.T) {
	makePackApplyFixture(t, false)
	pipe := filepath.Join(packApplyFixtureSource, "rules", "x.md")
	if err := os.MkdirAll(filepath.Dir(pipe), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := syscall.Mkfifo(pipe, 0o644); err != nil {
		t.Skipf("no FIFO here: %v", err)
	}
	var out string
	err := withinDeadline(t, "packs apply", releasePipe(pipe), func() error {
		var runErr error
		out, runErr = runCLI(t, "packs", "apply", packApplyFixtureSource, "--targets", "claude")
		return runErr
	})
	if err == nil || !strings.Contains(err.Error(), "not a regular file") {
		t.Fatalf("err = %v\n%s, want a refusal that names the pipe", err, out)
	}
}
