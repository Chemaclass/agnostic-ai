package conversations

import (
	"context"
	"errors"
	"io/fs"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

func TestSystemProcesses_ReadsLinuxFoldersAndOpenFilesWithoutLsof(t *testing.T) {
	root := t.TempDir()
	realRoot, err := filepath.EvalSymlinks(root)
	if err != nil {
		t.Fatal(err)
	}
	t.Chdir(root)
	t.Setenv("PATH", t.TempDir())

	target := filepath.Join(root, "store")
	open := filepath.Join(target, "nested", "open.lock")
	closed := filepath.Join(target, "closed.lock")
	outside := filepath.Join(root, "store-other", "open.lock")
	for _, path := range []string{open, closed, outside} {
		write(t, path, "")
	}
	holdProcessFile(t, open)
	holdProcessFile(t, outside)
	link := filepath.Join(root, "linked-store")
	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}

	processes := SystemProcesses{}
	pid := os.Getpid()
	if got := processes.Cwds([]int{pid, -1, 0, 1 << 30}); !maps.Equal(got, map[int]string{pid: realRoot}) {
		t.Errorf("working folders = %v, want %d at %s", got, pid, realRoot)
	}
	linked := filepath.Join(link, "nested", "open.lock")
	want := map[string]int{linked: pid}
	if got, err := processes.Holders([]string{linked, closed}); err != nil || !maps.Equal(got, want) {
		t.Errorf("named holders = %v, %v, want %v", got, err, want)
	}
	if got, err := processes.HoldersUnder(link); err != nil || !maps.Equal(got, want) {
		t.Errorf("holders under linked directory = %v, %v, want %v", got, err, want)
	}
}

func TestScan_ReportsLiveAndClosedLinuxSessionsWithoutLsof(t *testing.T) {
	ps, err := exec.LookPath("ps")
	if err != nil {
		t.Fatal(err)
	}
	bin := t.TempDir()
	if err := os.Symlink(ps, filepath.Join(bin, "ps")); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin)

	scanner := codexUnreadScanner(t, `[
		{"id":"`+idSafari+`","cwd":"/tmp/app","originator":"codex-tui","source":"cli","name":"Open","updated_at_ms":1762510000000},
		{"id":"`+idCache+`","cwd":"/tmp/app","originator":"codex-tui","source":"cli","name":"Closed","updated_at_ms":1762510000000}
	]`, "", "")
	scanner.Processes = SystemProcesses{}
	locks := filepath.Join(scanner.Stores.CodexDir, "thread-writer-locks")
	open := filepath.Join(locks, idSafari+".lock")
	write(t, open, "")
	holdProcessFile(t, open)
	write(t, filepath.Join(locks, idCache+".lock"), "")

	view := scanner.Scan(context.Background(), ScanOptions{})
	if live := byID(t, view, idSafari); !live.Live || !live.liveRead {
		t.Errorf("open Codex thread live = %v, liveRead = %v, want true, true", live.Live, live.liveRead)
	}
	if closed := byID(t, view, idCache); closed.Live || !closed.liveRead {
		t.Errorf("closed Codex thread live = %v, liveRead = %v, want false, true", closed.Live, closed.liveRead)
	}
}

func TestSystemProcesses_LinuxHoldersSkipUnlinkedAndReplacedFiles(t *testing.T) {
	dir := t.TempDir()
	unlinked := filepath.Join(dir, "unlinked.lock")
	replaced := filepath.Join(dir, "replaced.lock")
	literal := filepath.Join(dir, "literal.lock (deleted)")
	for _, path := range []string{unlinked, replaced, literal} {
		write(t, path, "")
		holdProcessFile(t, path)
	}
	for _, path := range []string{unlinked, replaced} {
		if err := os.Remove(path); err != nil {
			t.Fatal(err)
		}
	}
	write(t, unlinked+" (deleted)", "")
	write(t, replaced, "")

	processes := SystemProcesses{}
	want := map[string]int{literal: os.Getpid()}
	if got, err := processes.Holders([]string{unlinked + " (deleted)", replaced, literal}); err != nil || !maps.Equal(got, want) {
		t.Errorf("named holders = %v, %v, want %v", got, err, want)
	}
	if got, err := processes.HoldersUnder(dir); err != nil || !maps.Equal(got, want) {
		t.Errorf("directory holders = %v, %v, want %v", got, err, want)
	}
}

func TestSystemProcesses_LinuxHoldersFindHardLinksAlongsideMissingFiles(t *testing.T) {
	dir := t.TempDir()
	outside := filepath.Join(t.TempDir(), "open.lock")
	alias := filepath.Join(dir, "alias.lock")
	missing := filepath.Join(dir, "gone.lock")
	write(t, outside, "")
	holdProcessFile(t, outside)
	if err := os.Link(outside, alias); err != nil {
		t.Fatal(err)
	}

	processes := SystemProcesses{}
	want := map[string]int{alias: os.Getpid()}
	if got, err := processes.Holders([]string{missing, alias}); !errors.Is(err, fs.ErrNotExist) || !maps.Equal(got, want) {
		t.Errorf("named holders = %v, %v, want %v and a missing path error", got, err, want)
	}
	if got, err := processes.HoldersUnder(dir); err != nil || !maps.Equal(got, want) {
		t.Errorf("directory holders = %v, %v, want %v", got, err, want)
	}
	if err := os.Remove(outside); err != nil {
		t.Fatal(err)
	}
	if got, err := processes.HoldersUnder(dir); err != nil || !maps.Equal(got, want) {
		t.Errorf("directory holders after unlinking the opened name = %v, %v, want %v", got, err, want)
	}
	second := filepath.Join(dir, "second.lock")
	if err := os.Link(alias, second); err != nil {
		t.Fatal(err)
	}
	for _, paths := range [][]string{{alias, second}, {second, alias}} {
		want := map[string]int{paths[1]: os.Getpid()}
		if got, err := processes.Holders(paths); err != nil || !maps.Equal(got, want) {
			t.Errorf("named holders for %v = %v, %v, want %v", paths, got, err, want)
		}
	}
}

func TestProcProcessFiles_FindsTheStoreNameOnANestedMount(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "session store\U000000A0folder")
	nested := filepath.Join(dir, "nested")
	path := filepath.Join(nested, "held.lock")
	write(t, path, "")
	folder, err := os.Open(nested)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = folder.Close() })
	alias := filepath.Join("/proc/self/fd", strconv.FormatUint(uint64(folder.Fd()), 10), "held.lock")
	proc := t.TempDir()
	write(t, filepath.Join(proc, "self", "mountinfo"), "12 10 0:1 /original "+strings.ReplaceAll(nested, " ", `\040`)+" rw - ext4 /dev/test rw\n")
	write(t, filepath.Join(proc, "21", "comm"), "node\n")
	fds := filepath.Join(proc, "21", "fd")
	if err := os.Mkdir(fds, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(alias, filepath.Join(fds, "3")); err != nil {
		t.Fatal(err)
	}
	if held, err := procProcessFiles(proc).holdersUnder(dir); err != nil || held[path] != 21 {
		t.Errorf("held = %v, %v, want the lock under its store name", held, err)
	}
}

func TestProcProcessFiles_FiltersAndPrefersHolders(t *testing.T) {
	dir := t.TempDir()
	shared := filepath.Join(dir, "shared.lock")
	sqlite := filepath.Join(dir, "sqlite-only.lock")
	tied := filepath.Join(dir, "tied.lock")
	for _, path := range []string{shared, sqlite, tied} {
		write(t, path, "")
	}
	proc := t.TempDir()
	for _, process := range []struct {
		pid     int
		command string
		links   []string
	}{
		{2, "node", []string{shared}},
		{3, "sqlite3", []string{shared, sqlite}},
		{9, "tail", []string{tied}},
		{10, "rg", []string{shared, tied, "pipe:[5]", "socket:[7]", "anon_inode:[eventpoll]"}},
		{20, "cursor-agent", []string{filepath.Join(dir, "disappeared.lock")}},
	} {
		folder := filepath.Join(proc, strconv.Itoa(process.pid))
		write(t, filepath.Join(folder, "comm"), process.command+"\n")
		fds := filepath.Join(folder, "fd")
		if err := os.Mkdir(fds, 0o700); err != nil {
			t.Fatal(err)
		}
		for i, path := range process.links {
			if err := os.Symlink(path, filepath.Join(fds, strconv.Itoa(i))); err != nil {
				t.Fatal(err)
			}
		}
	}
	write(t, filepath.Join(proc, "21", "comm"), "node\n")
	write(t, filepath.Join(proc, "22", "fd"), "")

	want := map[string]int{shared: 2, tied: 10}
	if got, err := procProcessFiles(proc).holdersUnder(dir); err != nil || !maps.Equal(got, want) {
		t.Errorf("directory holders = %v, %v, want %v", got, err, want)
	}
	missing := filepath.Join(dir, "missing.lock")
	if got, err := procProcessFiles(proc).holders([]string{shared, missing, sqlite, tied}); !errors.Is(err, fs.ErrNotExist) || !maps.Equal(got, want) {
		t.Errorf("named holders = %v, %v, want %v and a missing path error", got, err, want)
	}

	if os.Geteuid() != 0 {
		fds := filepath.Join(proc, "2", "fd")
		if err := os.Chmod(fds, 0); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.Chmod(fds, 0o700) })
		want[shared] = 10
		if got, err := procProcessFiles(proc).holdersUnder(dir); err != nil || !maps.Equal(got, want) {
			t.Errorf("holders with an unreadable process = %v, %v, want %v", got, err, want)
		}
	}
}

func TestMountedProcessFiles_UsesLsofWhenProcIsUnmounted(t *testing.T) {
	bin := t.TempDir()
	lsof := filepath.Join(bin, "lsof")
	write(t, lsof, "#!/bin/sh\nprintf 'p42\\nn/fallback\\n'\n")
	if err := os.Chmod(lsof, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin)

	for _, root := range []string{t.TempDir(), filepath.Join(t.TempDir(), "missing")} {
		files, err := mountedProcessFiles(root)
		if err != nil {
			t.Fatal(err)
		}
		if got := files.cwds([]int{42}); got[42] != "/fallback" {
			t.Errorf("working folders without a proc mount = %v, want the lsof result", got)
		}
	}
}

func holdProcessFile(t *testing.T, path string) {
	t.Helper()
	file, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = file.Close() })
}
