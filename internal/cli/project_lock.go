package cli

import (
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
	file, err := openProjectLock(root, command)
	if err != nil {
		return nil, err
	}
	if err := readLedger(root).refuseNewer(); err != nil {
		_ = file.Close()
		return nil, err
	}
	if err := ensureManagedGitignore(root); err != nil {
		_ = file.Close()
		return nil, fmt.Errorf("ignore project lock: %w", err)
	}
	return file, nil
}

// openProjectLock creates and holds the lock without touching ignore files.
func openProjectLock(root, command string) (*os.File, error) {
	dir := filepath.Join(root, defaultBaseDir)
	path := filepath.Join(dir, projectLockName)
	if err := config.CheckBookkeepingPath(root, path); err != nil {
		return nil, err
	}
	if err := atomicfile.MkdirAll(dir, 0o755); err != nil {
		return nil, fmt.Errorf("%s: %w", dir, err)
	}
	if err := atomicfile.CheckGuarded(path, true); err != nil {
		return nil, err
	}
	file, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE, 0o600)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return holdProjectLock(file, path, command)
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
