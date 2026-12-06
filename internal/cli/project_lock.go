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
	"time"

	"github.com/chemaclass/agnostic-ai/internal/atomicfile"
	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/filelock"
)

const projectLockName = ".command-lock"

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
	file, err := openProjectLock(root, command)
	if err != nil {
		return nil, err
	}
	if err := ensureManagedGitignore(root); err != nil {
		_ = file.Close()
		return nil, fmt.Errorf("ignore project lock: %w", err)
	}
	return file, nil
}

// acquireLedgerLock is acquireProjectLock for a command that acts on the
// ledger: under the lock, before anything is written, it refuses a
// ledger a newer release wrote.
func acquireLedgerLock(root, command string) (*os.File, error) {
	file, _, err := acquireUndoableLedgerLock(root, command)
	return file, err
}

// acquireUndoableLedgerLock is acquireLedgerLock that also returns undo,
// which releases the lock and takes back what taking it wrote (see
// lockBookkeeping.undo). A refusal under the lock runs undo itself.
func acquireUndoableLedgerLock(root, command string) (*os.File, func() error, error) {
	dirMissing := !pathEntryExists(filepath.Join(root, defaultBaseDir))
	file, created, err := openNewProjectLock(root, command)
	if err != nil {
		return nil, nil, err
	}
	b := noteLockBookkeeping(root, dirMissing, created)
	undo := func() error { return b.undo(file) }
	if err := readLedger(root).refuseNewer(); err != nil {
		return nil, nil, errors.Join(err, undo())
	}
	if err := ensureManagedGitignore(root); err != nil {
		return nil, nil, errors.Join(fmt.Errorf("ignore project lock: %w", err), undo())
	}
	return file, undo, nil
}

// openProjectLock creates and holds the lock without touching ignore files.
func openProjectLock(root, command string) (*os.File, error) {
	file, _, err := openNewProjectLock(root, command)
	return file, err
}

// openNewProjectLock is openProjectLock that also reports whether it
// created the lock file.
func openNewProjectLock(root, command string) (*os.File, bool, error) {
	dir := filepath.Join(root, defaultBaseDir)
	path := filepath.Join(dir, projectLockName)
	if err := config.CheckBookkeepingPath(root, path); err != nil {
		return nil, false, err
	}
	for retried := false; ; retried = true {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return nil, false, fmt.Errorf("%s: %w", dir, err)
		}
		created := true
		file, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE|os.O_EXCL, 0o600)
		if errors.Is(err, fs.ErrExist) {
			created = false
			file, err = os.OpenFile(path, os.O_RDWR|os.O_CREATE, 0o600)
		}
		if errors.Is(err, fs.ErrNotExist) && !retried {
			// A refused run took back the folder it made in between.
			continue
		}
		if err != nil {
			return nil, false, fmt.Errorf("%s: %w", path, err)
		}
		held, err := holdProjectLock(file, path, command)
		return held, created, err
	}
}

// checkProjectLockPath runs, for a preview, the checks openProjectLock
// runs on the project at root, without writing: the preview copy holds a
// fresh lock file in a plain folder. A lock path that is not a file is
// opened and locked as the real run does, then released. A lock another
// command holds does not stop a preview, which reads only.
func checkProjectLockPath(root string) error {
	path := filepath.Join(root, defaultBaseDir, projectLockName)
	if err := config.CheckBookkeepingPath(root, path); err != nil {
		return err
	}
	info, err := os.Stat(path)
	if err != nil || info.Mode().IsRegular() {
		return nil
	}
	// Opened to read and write, a pipe does not wait for a writer.
	file, err := os.OpenFile(path, os.O_RDWR, 0)
	if err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	defer func() { _ = file.Close() }()
	if err := tryLockProjectFile(file); err != nil {
		if projectLockContended(err) {
			return nil
		}
		return fmt.Errorf("lock %s: %w", path, err)
	}
	// Where a pipe locks, as on Linux, the real run then fails to write
	// the holder at an offset. A write at an offset to a pipe always
	// fails and writes nothing, so the preview tries the same write.
	if info.Mode()&fs.ModeNamedPipe != 0 {
		if _, err := file.WriteAt([]byte{' '}, 1); err != nil {
			return fmt.Errorf("write lock holder %s: %w", path, err)
		}
	}
	return nil
}

func holdProjectLock(file *os.File, path, command string) (*os.File, error) {
	if err := tryLockProjectFile(file); err != nil {
		defer func() { _ = file.Close() }()
		if !projectLockContended(err) {
			return nil, fmt.Errorf("lock %s: %w", path, err)
		}
		holder := projectLockHolder(file)
		return nil, fmt.Errorf("%s: project is locked by agnostic-ai %s; retry when it finishes: %w", path, holder, err)
	}
	// Byte zero is reserved for Windows locking so contenders can read the holder.
	metadata := fmt.Sprintf("%-128s", fmt.Sprintf("%s (pid %d)", command, os.Getpid()))
	if _, err := file.WriteAt([]byte(metadata), 1); err != nil {
		_ = file.Close()
		return nil, fmt.Errorf("write lock holder %s: %w", path, err)
	}
	return file, nil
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
// at root wrote to take it: the lock file and its folder when it created
// them, and the root .gitignore as it was before the runtime entries.
type lockBookkeeping struct {
	root        string
	dirCreated  bool
	lockCreated bool
	// ignore is nil when .gitignore is a link or could not be read: the
	// write went through to a file undo does not track.
	ignore        *string
	ignoreMissing bool
	ignoreMode    fs.FileMode
}

// noteLockBookkeeping runs under the lock, so no other command changes
// .gitignore until it is released.
func noteLockBookkeeping(root string, dirMissing, lockCreated bool) lockBookkeeping {
	b := lockBookkeeping{root: root, dirCreated: dirMissing && lockCreated, lockCreated: lockCreated}
	path := filepath.Join(root, ".gitignore")
	info, err := os.Lstat(path)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		b.ignore, b.ignoreMissing = new(string), true
	case err == nil && info.Mode().IsRegular():
		if data, err := readBounded(path); err == nil {
			text := string(data)
			b.ignore, b.ignoreMode = &text, info.Mode().Perm()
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
func (b lockBookkeeping) undo(lock *os.File) error {
	var errs []error
	dir := filepath.Join(b.root, defaultBaseDir)
	path := filepath.Join(b.root, ".gitignore")
	if b.ignore != nil {
		current, err := readBounded(path)
		if err == nil && string(current) != *b.ignore && string(current) == withRuntimeIgnores(*b.ignore) {
			if b.ignoreMissing {
				err = os.Remove(path)
			} else {
				err = atomicfile.Write(path, []byte(*b.ignore), b.ignoreMode)
			}
			if err != nil {
				errs = append(errs, err)
			}
		}
	}
	if b.lockCreated {
		// Removed while still held, so a command that opened it in
		// between fails to lock it and stops. Windows removes no open
		// file: it is closed first, and left when another command has
		// it open.
		if runtime.GOOS == "windows" {
			_ = lock.Close()
			_ = os.Remove(filepath.Join(dir, projectLockName))
			return errors.Join(errs...)
		}
		if err := os.Remove(filepath.Join(dir, projectLockName)); err != nil && !errors.Is(err, fs.ErrNotExist) {
			errs = append(errs, err)
		}
	}
	_ = lock.Close()
	if b.dirCreated {
		// Only an empty folder goes: the run may have left another file.
		_ = os.Remove(dir)
	}
	return errors.Join(errs...)
}
