//go:build darwin || linux

package atomicfile

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"testing"

	"golang.org/x/sys/unix"
)

// flushCalls notes what Flush asks the system to save.
type flushCalls struct {
	mu                    sync.Mutex
	files, folders, names []string
	drives                []string
}

// recordFlushCalls swaps the system calls for ones that note their path.
// reach answers whether a drive flush got through; nil means it did.
func recordFlushCalls(t *testing.T, reach func(folder string) bool) *flushCalls {
	t.Helper()
	calls := &flushCalls{}
	file, folder, drive, name := saveFile, saveFolder, saveDrive, saveName
	t.Cleanup(func() { saveFile, saveFolder, saveDrive, saveName = file, folder, drive, name })
	saveFile = func(path string) error {
		calls.mu.Lock()
		defer calls.mu.Unlock()
		calls.files = append(calls.files, path)
		return nil
	}
	saveFolder = func(path string) error {
		calls.folders = append(calls.folders, path)
		return nil
	}
	saveDrive = func(path string) (bool, error) {
		calls.drives = append(calls.drives, path)
		return reach == nil || reach(path), nil
	}
	saveName = func(path string) error {
		calls.names = append(calls.names, path)
		return nil
	}
	return calls
}

// realDir is a temporary folder with links in its own path resolved, as
// a written-through link resolves them.
func realDir(t *testing.T) string {
	t.Helper()
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return dir
}

func deviceOf(t *testing.T, path string) uint64 {
	t.Helper()
	var st unix.Stat_t
	if err := unix.Stat(path, &st); err != nil {
		t.Fatal(err)
	}
	return uint64(st.Dev) //nolint:gosec // a device number is an id, signed on macOS
}

func TestFlush_SavesEachFileItsFoldersAndTheDriveOnce(t *testing.T) {
	dir := realDir(t)
	nested := filepath.Join(dir, "new", "nested")
	if err := os.MkdirAll(nested, 0o755); err != nil {
		t.Fatal(err)
	}
	a, b := filepath.Join(nested, "a.md"), filepath.Join(dir, "b.md")
	calls := recordFlushCalls(t, nil)

	if err := Flush([]string{a, b}); err != nil {
		t.Fatal(err)
	}

	slices.Sort(calls.files)
	if want := []string{b, a}; !slices.Equal(calls.files, want) {
		t.Errorf("saved files = %v, want %v", calls.files, want)
	}
	for _, want := range []string{nested, filepath.Dir(nested), dir} {
		if n := count(calls.folders, want); n != 1 {
			t.Errorf("folder %s saved %d times, want once: %v", want, n, calls.folders)
		}
	}
	if len(calls.drives) != 1 {
		t.Errorf("drive flushed %d times for one file system, want once: %v", len(calls.drives), calls.drives)
	}
}

func TestFlush_SavesTheFileALinkPointsAtAndItsFolder(t *testing.T) {
	dir := realDir(t)
	target := filepath.Join(dir, "real", "AGENTS.md")
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(dir, "CLAUDE.md")
	if err := os.Symlink(filepath.Join("real", "AGENTS.md"), link); err != nil {
		t.Fatal(err)
	}
	if err := WriteUnflushed(link, []byte("through the link"), 0o644); err != nil {
		t.Fatal(err)
	}
	calls := recordFlushCalls(t, nil)

	if err := Flush([]string{link}); err != nil {
		t.Fatal(err)
	}

	if !slices.Contains(calls.files, target) {
		t.Errorf("saved files = %v, want the link's target %s", calls.files, target)
	}
	if !slices.Contains(calls.folders, filepath.Dir(target)) {
		t.Errorf("saved folders = %v, want the target's folder", calls.folders)
	}
}

func TestFlush_FlushesEachFileSystemWhateverThePathOrder(t *testing.T) {
	dir := realDir(t)
	other := filepath.Join(dir, "linked")
	if err := os.Symlink("/dev", other); err != nil {
		t.Fatal(err)
	}
	if deviceOf(t, other) == deviceOf(t, dir) {
		t.Skip("/dev is on the temporary folder's file system")
	}
	inOther, inProject := filepath.Join(other, "gone", "x.md"), filepath.Join(dir, "CLAUDE.md")

	for _, paths := range [][]string{{inOther, inProject}, {inProject, inOther}} {
		calls := recordFlushCalls(t, nil)

		if err := Flush(paths); err != nil {
			t.Fatal(err)
		}

		if !slices.Contains(calls.folders, dir) {
			t.Errorf("paths %v: saved folders = %v, want %s", paths, calls.folders, dir)
		}
		var devices []uint64
		for _, d := range calls.drives {
			devices = append(devices, deviceOf(t, d))
		}
		slices.Sort(devices)
		want := []uint64{deviceOf(t, dir), deviceOf(t, other)}
		slices.Sort(want)
		if !slices.Equal(devices, want) {
			t.Errorf("paths %v: flushed file systems %v through %v, want %v", paths, devices, calls.drives, want)
		}
	}
}

func TestFlush_TriesAnotherFolderWhenOneCannotReachTheDrive(t *testing.T) {
	dir := realDir(t)
	nested := filepath.Join(dir, "nested")
	if err := os.MkdirAll(nested, 0o755); err != nil {
		t.Fatal(err)
	}
	calls := recordFlushCalls(t, func(folder string) bool { return folder != nested })

	if err := Flush([]string{filepath.Join(nested, "a.md")}); err != nil {
		t.Fatal(err)
	}

	if want := []string{nested, dir}; !slices.Equal(calls.drives, want) {
		t.Errorf("drive flushes = %v, want %v", calls.drives, want)
	}
}

func TestFlushName_SavesTheFolderThatNamesTheFile(t *testing.T) {
	dir := realDir(t)
	calls := recordFlushCalls(t, nil)

	if err := FlushName(filepath.Join(dir, "state.json")); err != nil {
		t.Fatal(err)
	}

	if want := []string{dir}; !slices.Equal(calls.names, want) {
		t.Errorf("saved names = %v, want %v", calls.names, want)
	}
}

func TestFlushOpen_RetriesAnInterruptedCallAndPassesOverAnUnsupportedOne(t *testing.T) {
	dir := t.TempDir()
	tries := 0
	made, err := flushOpen(dir, unix.O_DIRECTORY, func(int) error {
		if tries++; tries == 1 {
			return unix.EINTR
		}
		return unix.ENOTSUP
	})
	if !made || err != nil || tries != 2 {
		t.Errorf("flushOpen = %v, %v after %d tries, want made, no error, 2 tries", made, err, tries)
	}

	made, err = flushOpen(filepath.Join(dir, "gone"), 0, func(int) error { return nil })
	if made || err != nil {
		t.Errorf("flushOpen on a missing path = %v, %v, want not made, no error", made, err)
	}

	_, err = flushOpen(dir, unix.O_DIRECTORY, func(int) error { return unix.EIO })
	if !errors.Is(err, unix.EIO) {
		t.Errorf("flushOpen = %v, want the input/output error", err)
	}
}

func TestFlush_RealCallsReachTheDriveAndPassOverWhatTheyCannotOpen(t *testing.T) {
	dir := t.TempDir()
	if reached, err := saveDrive(dir); !reached || err != nil {
		t.Errorf("saveDrive on a folder = %v, %v, want reached, no error", reached, err)
	}
	if reached, err := saveDrive(filepath.Join(dir, "gone")); reached || err != nil {
		t.Errorf("saveDrive on a missing folder = %v, %v, want not reached, no error", reached, err)
	}
	if os.Geteuid() == 0 {
		return
	}
	locked := filepath.Join(dir, "locked")
	if err := os.Mkdir(locked, 0o000); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(locked, 0o700) }) //nolint:gosec // a folder needs the owner's search bit to be removed
	if reached, err := saveDrive(locked); reached || err != nil {
		t.Errorf("saveDrive on an unreadable folder = %v, %v, want not reached, no error", reached, err)
	}
}

func TestSkipFlush_PassesOverMissingUnreadableAndUnsupportedOnly(t *testing.T) {
	for _, err := range []error{
		unix.ENOENT, unix.ENOTDIR, unix.ELOOP, unix.EACCES, unix.EPERM, unix.ENXIO,
		unix.EINVAL, unix.ENOTSUP, unix.ENOTTY, unix.ENOSYS, unix.EROFS,
	} {
		if !skipFlush(err) {
			t.Errorf("skipFlush(%v) = false, want it passed over", err)
		}
	}
	for _, err := range []error{unix.EIO, unix.ENOSPC, unix.EDQUOT, unix.EINTR} {
		if skipFlush(err) {
			t.Errorf("skipFlush(%v) = true, want it reported", err)
		}
	}
}

func TestFlush_RealCallsSaveWrittenFilesWithoutError(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "new", "out.md")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := WriteUnflushed(path, []byte("bytes"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := Flush([]string{path}); err != nil {
		t.Fatalf("Flush: %v", err)
	}
	if err := FlushName(path); err != nil {
		t.Fatalf("FlushName: %v", err)
	}
}

func count(list []string, want string) int {
	n := 0
	for _, s := range list {
		if s == want {
			n++
		}
	}
	return n
}
