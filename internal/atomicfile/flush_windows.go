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
// cache of the drive. Git's batch mode saves many files with one drive
// flush through NtFlushBuffersFileEx, which x/sys/windows does not wrap
// and which needs unsafe calls into ntdll, so each file is saved on its
// own. Tests swap it.
var saveFile = func(path string) error {
	// The call needs write access. The handle shares read, write and
	// delete, so a program that replaces the file meanwhile is not held
	// off, and nothing is truncated or created.
	name, err := extendedPath(path)
	if err != nil {
		return &fs.PathError{Op: "open to flush", Path: path, Err: err}
	}
	handle, err := windows.CreateFile(name, windows.GENERIC_WRITE, shareAll, nil, windows.OPEN_EXISTING, windows.FILE_ATTRIBUTE_NORMAL, 0)
	if err != nil {
		if skipFlush(err) {
			return nil
		}
		return &fs.PathError{Op: "open to flush", Path: path, Err: err}
	}
	f := os.NewFile(uintptr(handle), path)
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
// separately, as a folder cannot be flushed without the rights to flush
// its volume; FlushName saves the one rename the order of a sync needs.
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

// FlushName saves path, the state file a sync has just renamed into
// place: flushing a file after its rename also saves its name, which a
// flush of the folder would, and a folder cannot be flushed without the
// rights to flush its volume.
func FlushName(path string) error { return saveFile(path) }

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
