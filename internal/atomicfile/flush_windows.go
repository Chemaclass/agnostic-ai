package atomicfile

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"

	"golang.org/x/sync/errgroup"
	"golang.org/x/sys/windows"
)

// flushJobs bounds the files saved at once, as on the other systems.
const flushJobs = 8

// saveFile hands one file to the drive: FlushFileBuffers, which
// os.File.Sync calls, writes the file's data and metadata and empties the
// drive's cache for it. Windows has no call that saves many files for the
// price of one that x/sys/windows reaches (Git's batch mode uses
// NtFlushBuffersFileEx), so each file is saved on its own. Tests swap it.
var saveFile = func(path string) error {
	// The call needs write access; O_WRONLY does not truncate.
	f, err := os.OpenFile(path, os.O_WRONLY, 0)
	if err != nil {
		if skipFlush(err) {
			return nil
		}
		return &fs.PathError{Op: "open to flush", Path: path, Err: err}
	}
	defer func() { _ = f.Close() }()
	if err := f.Sync(); err != nil && !skipFlush(err) {
		return &fs.PathError{Op: "flush", Path: path, Err: err}
	}
	return nil
}

// Flush saves to disk the files at paths, written without a flush, a few
// at a time. A path that is gone, a folder, a file that is read-only or
// that another program holds open without sharing, or a file system
// without the call, is passed over, as on the other systems. A link has
// the file it points at saved. The names of the files are not saved
// separately: NTFS writes them to its journal with the file.
func Flush(paths []string) error {
	if len(paths) == 0 {
		return nil
	}
	files := errgroup.Group{}
	files.SetLimit(flushJobs)
	for _, path := range uniqueFlushPaths(paths) {
		files.Go(func() error { return saveFile(path) })
	}
	return files.Wait()
}

// FlushName does nothing on Windows: a folder cannot be flushed without
// the rights to flush its volume, and NTFS journals a name with its file.
func FlushName(string) error { return nil }

// uniqueFlushPaths returns each of paths once, as a clean path.
func uniqueFlushPaths(paths []string) []string {
	out := make([]string, 0, len(paths))
	seen := map[string]bool{}
	for _, path := range paths {
		path = filepath.Clean(path)
		if !seen[path] {
			seen[path] = true
			out = append(out, path)
		}
	}
	return slices.Clip(out)
}

// skipFlush reports an error that means path cannot or need not be saved:
// it is gone, is a folder, is read-only or held by another program, or
// lies on a file system without the call.
func skipFlush(err error) bool {
	if errors.Is(err, fs.ErrNotExist) || errors.Is(err, fs.ErrPermission) {
		return true
	}
	for _, skip := range []windows.Errno{
		windows.ERROR_SHARING_VIOLATION, windows.ERROR_LOCK_VIOLATION, windows.ERROR_ACCESS_DENIED,
		windows.ERROR_DIRECTORY, windows.ERROR_INVALID_FUNCTION, windows.ERROR_NOT_SUPPORTED,
		windows.ERROR_INVALID_PARAMETER, windows.ERROR_CANT_ACCESS_FILE, windows.ERROR_FILE_NOT_FOUND,
		windows.ERROR_PATH_NOT_FOUND,
	} {
		if errors.Is(err, skip) {
			return true
		}
	}
	return false
}
