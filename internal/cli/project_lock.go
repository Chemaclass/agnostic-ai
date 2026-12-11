package cli

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"time"

	"github.com/chemaclass/agnostic-ai/internal/atomicfile"
	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/filelock"
	"github.com/chemaclass/agnostic-ai/internal/projectfs"
)

const projectLockName = config.ProjectLockName

var errProjectLockUnsupported = fmt.Errorf("project locking is unsupported on %s", runtime.GOOS)

func tryLockProjectFile(file *os.File) error {
	if !filelock.NativeSupported {
		return errProjectLockUnsupported
	}
	// The callers own the file, and closing it releases the native lock.
	_, err := filelock.TryLock(file)
	return err
}

func lockProjectFileUntil(file *os.File, deadline time.Time, interval time.Duration) (func(), error) {
	if !filelock.NativeSupported {
		return nil, errProjectLockUnsupported
	}
	return filelock.LockUntil(file, deadline, interval)
}

func projectLockContended(err error) bool {
	return filelock.NativeSupported && filelock.HeldElsewhere(err)
}

func acquireProjectLock(root, command string) (*os.File, error) {
	return acquireProjectLockWithAccess(root, command, projectfs.Access{})
}

func acquireProjectLockWithAccess(root, command string, files projectfs.Access) (*os.File, error) {
	file, err := openProjectLockWithAccess(root, command, files)
	if err != nil {
		return nil, err
	}
	if err := ensureManagedGitignoreWithAccess(root, files); err != nil {
		_ = file.Close()
		return nil, fmt.Errorf("ignore project lock: %w", err)
	}
	return file, nil
}

// checkSpecFolderForLock refuses, before the lock is written there, a
// spec folder at root that the lock may not be written into: one linked
// outside the repository that no list allows (#4838), a link into a Git
// folder, or a folder that is no spec folder. The lock's own checks go
// first, as they name the link. A link to nothing is left to the lock,
// which names the missing spec folder.
func checkSpecFolderForLock(root string) error {
	return checkSpecFolderForLockWithAccess(root, projectfs.Access{})
}

func checkSpecFolderForLockWithAccess(root string, files projectfs.Access) error {
	dir := filepath.Join(root, defaultBaseDir)
	if _, err := os.Stat(dir); err != nil {
		return nil
	}
	if err := files.CheckBookkeepingPath(root, filepath.Join(dir, projectLockName)); err != nil {
		return err
	}
	return files.CheckWriteInsideRepository(root, dir)
}

// acquireLedgerLock is acquireProjectLock for a command that acts on the
// ledger: under the lock, before anything is written, it refuses a
// ledger a newer release wrote.
func acquireLedgerLock(root, command string) (*os.File, error) {
	return acquireLedgerLockWithAccess(root, command, projectfs.Access{})
}

func acquireLedgerLockWithAccess(root, command string, files projectfs.Access) (*os.File, error) {
	file, _, err := acquireUndoableLedgerLockWithAccess(root, command, files)
	return file, err
}

// acquireUndoableLedgerLock is acquireLedgerLock that also returns undo,
// which releases the lock and takes back what taking it wrote (see
// lockBookkeeping.undo). A refusal under the lock runs undo itself.
func acquireUndoableLedgerLock(root, command string) (*os.File, func() error, error) {
	return acquireUndoableLedgerLockWithAccess(root, command, projectfs.Access{})
}

func acquireUndoableLedgerLockWithAccess(root, command string, files projectfs.Access) (*os.File, func() error, error) {
	dir := filepath.Join(root, defaultBaseDir)
	dirMissing := !pathEntryExists(dir)
	lockMissing := !pathEntryExists(filepath.Join(dir, projectLockName))
	file, fresh, err := openNewProjectLockWithAccess(root, command, files)
	if err != nil {
		return nil, nil, err
	}
	// An empty lock file the project held before the run stays.
	b := noteLockBookkeeping(root, dirMissing, lockMissing && fresh)
	undo := func() error { return b.undo(file, files.Writer) }
	if err := readLedgerWithAccess(root, files).RefuseNewer(); err != nil {
		return nil, nil, errors.Join(err, undo())
	}
	if err := ensureManagedGitignoreWithAccess(root, files); err != nil {
		return nil, nil, errors.Join(fmt.Errorf("ignore project lock: %w", err), undo())
	}
	return file, undo, nil
}

// openProjectLock creates and holds the lock without touching ignore files.
func openProjectLock(root, command string) (*os.File, error) {
	return openProjectLockWithAccess(root, command, projectfs.Access{})
}

func openProjectLockWithAccess(root, command string, files projectfs.Access) (*os.File, error) {
	file, _, err := openNewProjectLockWithAccess(root, command, files)
	return file, err
}

// openNewProjectLock is openProjectLock that also reports whether the
// lock file is new: no command held it before this one.
func openNewProjectLock(root, command string) (*os.File, bool, error) {
	return openNewProjectLockWithAccess(root, command, projectfs.Access{})
}

func openNewProjectLockWithAccess(root, command string, files projectfs.Access) (*os.File, bool, error) {
	dir := filepath.Join(root, defaultBaseDir)
	path := filepath.Join(dir, projectLockName)
	if err := files.CheckBookkeepingPath(root, path); err != nil {
		return nil, false, err
	}
	attempts := 0
	for retried := false; ; retried = true {
		if err := files.Writer.MkdirAll(dir, 0o755); err != nil {
			return nil, false, fmt.Errorf("%s: %w", dir, err)
		}
		if err := files.Writer.CheckGuarded(path, true); err != nil {
			return nil, false, err
		}
		file, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE, 0o600)
		if errors.Is(err, fs.ErrNotExist) && !retried {
			// A refused run took back the folder it made in between.
			continue
		}
		if err != nil {
			return nil, false, fmt.Errorf("%s: %w", path, err)
		}
		held, fresh, err := holdFreshProjectLock(file, path, command, func() (os.FileInfo, error) { return os.Stat(path) })
		if errors.Is(err, errProjectLockMoved) && attempts < 5 {
			attempts++
			continue
		}
		return held, fresh, err
	}
}

// checkProjectLockPath runs, for a preview, the checks openProjectLock
// runs on the project at root, without writing: the preview copy holds a
// fresh lock file in a plain folder. A spec folder name held by something
// that is no folder stops it as it stops the real run's mkdir. An existing
// lock path is opened to read and write as the real run opens it; a lock
// path that is not a file is also locked, then released. A lock file is
// never locked: a lock another command holds does not stop a preview,
// which reads only.
func checkProjectLockPath(root string) error {
	return checkProjectLockPathWithAccess(root, projectfs.Access{})
}

func checkProjectLockPathWithAccess(root string, files projectfs.Access) error {
	dir := filepath.Join(root, defaultBaseDir)
	path := filepath.Join(dir, projectLockName)
	if err := files.CheckBookkeepingPath(root, path); err != nil {
		return err
	}
	if err := checkSpecFolderName(dir); err != nil {
		return fmt.Errorf("%s: %w", dir, err)
	}
	if _, err := os.Stat(path); err != nil {
		return nil
	}
	// Opened to read and write, a pipe does not wait for a writer.
	file, err := os.OpenFile(path, os.O_RDWR, 0)
	if err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	defer func() { _ = file.Close() }()
	return probeProjectLockFile(file, path)
}

// checkSpecFolderName returns the error os.MkdirAll returns for dir
// without making it: none when dir is missing or a folder.
func checkSpecFolderName(dir string) error {
	if info, err := os.Lstat(dir); err != nil || info.IsDir() {
		return nil
	}
	info, err := os.Stat(dir)
	switch {
	case err != nil:
		return &fs.PathError{Op: "mkdir", Path: dir, Err: errMkdirNameTaken}
	case !info.IsDir():
		return &fs.PathError{Op: "mkdir", Path: dir, Err: syscall.ENOTDIR}
	}
	return nil
}

func probeProjectLockFile(file *os.File, path string) error {
	info, err := file.Stat()
	if err != nil || info.Mode().IsRegular() {
		return nil
	}
	if err := tryLockProjectFile(file); err != nil {
		if projectLockContended(err) {
			return nil
		}
		return fmt.Errorf("lock %s: %w", path, err)
	}
	// Where a pipe locks, as on Linux, the real run then fails to write
	// the holder at an offset. A write at an offset to a pipe always
	// fails and writes nothing, so the preview tries the same write, on
	// the file it opened: the path may name another file by now.
	if info.Mode()&fs.ModeNamedPipe != 0 {
		if _, err := file.WriteAt([]byte{' '}, 1); err != nil {
			return fmt.Errorf("write lock holder %s: %w", path, err)
		}
	}
	return nil
}

// errProjectLockMoved reports that the lock path no longer names the file
// a command locked: a refused run removed it after the open.
var errProjectLockMoved = errors.New("the lock file was removed while it was locked; run the command again")

// holdFreshProjectLock locks file, the project lock at path, writes the
// holder, and reports whether the file was empty once locked: every
// holder writes its name, so an empty file is one no command held
// before. current returns the file the lock path names now: a lock on a
// file the path no longer names is released, as another command would
// lock the new one too.
func holdFreshProjectLock(file *os.File, path, command string, current func() (os.FileInfo, error)) (*os.File, bool, error) {
	if err := tryLockProjectFile(file); err != nil {
		defer func() { _ = file.Close() }()
		if !projectLockContended(err) {
			return nil, false, fmt.Errorf("lock %s: %w", path, err)
		}
		holder := projectLockHolder(file)
		return nil, false, fmt.Errorf("%s: project is locked by agnostic-ai %s; retry when it finishes: %w", path, holder, err)
	}
	info, err := file.Stat()
	if named, namedErr := current(); err != nil || namedErr != nil || !os.SameFile(info, named) {
		_ = file.Close()
		return nil, false, fmt.Errorf("%s: %w", path, errProjectLockMoved)
	}
	fresh := info.Mode().IsRegular() && info.Size() == 0
	// Byte zero is reserved for Windows locking so contenders can read the holder.
	if _, err := file.WriteAt([]byte(projectLockMetadata(command)), 1); err != nil {
		_ = file.Close()
		return nil, false, fmt.Errorf("write lock holder %s: %w", path, err)
	}
	return file, fresh, nil
}

func projectLockMetadata(command string) string {
	return fmt.Sprintf("%-128s", fmt.Sprintf("%s (pid %d)", command, os.Getpid()))
}

func projectLockHolder(file *os.File) string {
	for range 10 {
		data := make([]byte, 128)
		n, err := file.ReadAt(data, 1)
		if err == nil || err == io.EOF {
			if holder := strings.TrimSpace(string(data[:n])); holder != "" {
				return holder
			}
		}
		time.Sleep(10 * time.Millisecond)
	}
	return "another command"
}

// lockBookkeeping is what a command that holds the lock of the project
// at root wrote to take it: the lock file and its folder when they are
// new, and the file the root .gitignore leads to, as it was before the
// runtime entries.
type lockBookkeeping struct {
	root        string
	dirCreated  bool
	lockCreated bool
	// ignorePath is the file a write to .gitignore replaces, through
	// any link; empty when it cannot be told or read.
	ignorePath    string
	ignore        string
	ignoreMissing bool
	ignoreMode    fs.FileMode
}

// noteLockBookkeeping runs under the lock, so no other command changes
// .gitignore or the lock folder until it is released. The folder counts
// as new when it was missing before the run, or when it holds only a new
// lock file: another run that made it and lost the lock left nothing.
func noteLockBookkeeping(root string, dirMissing, lockCreated bool) lockBookkeeping {
	dir := filepath.Join(root, defaultBaseDir)
	b := lockBookkeeping{root: root, lockCreated: lockCreated}
	if lockCreated {
		entries, err := os.ReadDir(dir)
		b.dirCreated = dirMissing || err == nil && len(entries) == 1 && entries[0].Name() == projectLockName
	}
	target, err := atomicfile.Target(filepath.Join(root, ".gitignore"))
	if err != nil {
		return b
	}
	info, err := os.Lstat(target)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		b.ignorePath, b.ignoreMissing = target, true
	case err == nil && info.Mode().IsRegular():
		if data, err := projectfs.ReadBounded(target); err == nil {
			b.ignorePath, b.ignore, b.ignoreMode = target, string(data), info.Mode().Perm()
		}
	}
	return b
}

func pathEntryExists(path string) bool {
	_, err := os.Lstat(path)
	return !errors.Is(err, fs.ErrNotExist)
}

// undo releases lock and takes back what taking it wrote, for a run that
// stopped and put back its own writes. The .gitignore goes back only
// while it holds exactly the runtime entries the lock added.
func (b lockBookkeeping) undo(lock *os.File, writer atomicfile.Writer) error {
	if runtime.GOOS == "windows" {
		// Windows removes no open file, so the lock file could go only
		// once released, when packs apply may have opened it with
		// delete sharing (os.Root) and locked it. It stays, with its
		// .gitignore entries, as before.
		return lock.Close()
	}
	var errs []error
	dir := filepath.Join(b.root, defaultBaseDir)
	lockPath := filepath.Join(dir, projectLockName)
	if b.ignorePath != "" {
		current, err := projectfs.ReadBounded(b.ignorePath)
		if err == nil && string(current) != b.ignore && string(current) == withRuntimeIgnores(b.ignore) {
			if b.ignoreMissing {
				err = writer.Remove(b.ignorePath)
			} else {
				err = writer.Write(b.ignorePath, []byte(b.ignore), b.ignoreMode)
			}
			if err != nil {
				errs = append(errs, err)
			}
		}
	}
	if b.lockCreated {
		// Removed while still held. A command that opened it before then
		// finds the lock path names no file, or another, once it locks
		// it, and opens it again (see holdFreshProjectLock).
		if err := writer.Remove(lockPath); err != nil && !errors.Is(err, fs.ErrNotExist) {
			errs = append(errs, err)
		}
	}
	_ = lock.Close()
	if b.dirCreated {
		// Only an empty folder goes: the run may have left another file.
		_ = writer.Remove(dir)
	}
	return errors.Join(errs...)
}
