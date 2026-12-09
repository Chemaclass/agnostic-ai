package cli

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/chemaclass/agnostic-ai/internal/adapters"
	"github.com/chemaclass/agnostic-ai/internal/term"
)

// errNotRegularEntry marks a pack entry that is neither a regular file,
// a folder nor a link to one. Opening a pipe waits for a writer, and a
// device or socket has no end to read.
var errNotRegularEntry = errors.New("is not a regular file or folder")

type notRegularEntryError struct{ kind string }

func (e *notRegularEntryError) Error() string {
	return errNotRegularEntry.Error() + " (it is " + e.kind + ")"
}
func (e *notRegularEntryError) Is(target error) bool { return target == errNotRegularEntry }

// checkPackEntry reads the type of path before anything opens it, and
// follows a link to the type of its target. It returns an error that
// matches errNotRegularEntry for a pipe, socket, device or any other
// entry that is not a regular file or a folder that a read could wait on,
// and the read error when
// the entry or the target of a link cannot be read.
func checkPackEntry(path string) error {
	info, err := os.Lstat(path)
	if err != nil {
		return err
	}
	if info.Mode()&(fs.ModeSymlink|fs.ModeIrregular) != 0 {
		if info, err = os.Stat(path); err != nil {
			return err
		}
	}
	if isWaitingKind(info.Mode()) {
		return &notRegularEntryError{kind: specialKind(info.Mode())}
	}
	return nil
}

// isWaitingKind is a pipe, socket or device: what an open or a read can
// wait on or never finish. Another irregular mode is let through, since
// Go reports a Windows reparse point that is no link, such as a cloud
// drive's placeholder for a file it keeps online, that way, and it reads.
func isWaitingKind(mode fs.FileMode) bool {
	return mode&(fs.ModeNamedPipe|fs.ModeSocket|fs.ModeDevice|fs.ModeCharDevice) != 0
}

func specialKind(mode fs.FileMode) string {
	switch {
	case mode&fs.ModeNamedPipe != 0:
		return "a named pipe"
	case mode&fs.ModeSocket != 0:
		return "a socket"
	case mode&(fs.ModeDevice|fs.ModeCharDevice) != 0:
		return "a device"
	}
	return "a special file"
}

// readPackFile reads the regular file at path, after checkPackEntry has
// passed it, and returns its mode. The open does not wait for a writer,
// and the opened file is checked again, so an entry swapped for a pipe
// after the check is refused instead of waited on.
func readPackFile(path string) ([]byte, fs.FileMode, error) {
	file, err := openWithoutWaiting(path)
	if err != nil {
		return nil, 0, err
	}
	defer func() { _ = file.Close() }()
	info, err := file.Stat()
	if err != nil {
		return nil, 0, err
	}
	if info.IsDir() {
		return nil, 0, errors.New("is a link to a folder, which a pack cannot hold as a file")
	}
	if isWaitingKind(info.Mode()) {
		return nil, 0, &notRegularEntryError{kind: specialKind(info.Mode())}
	}
	data, err := io.ReadAll(file)
	return data, info.Mode(), err
}

// pathErrorCause drops the path a failed file call repeats, so a caller
// that names the path itself, quoted, names it once.
func pathErrorCause(err error) error {
	if pathErr, ok := errors.AsType[*fs.PathError](err); ok {
		return pathErr.Err
	}
	return err
}

// checkPackTree refuses a pipe, socket or device anywhere in the pack
// folder, before the spec loader, which would wait on it, opens a file.
func checkPackTree(pack string) error {
	return filepath.WalkDir(pack, func(path string, _ os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if err := checkPackEntry(path); err != nil {
			rel, _ := filepath.Rel(pack, path)
			if errors.Is(err, errNotRegularEntry) {
				return fmt.Errorf("%s %w", term.Printable(filepath.ToSlash(rel)), err)
			}
			return err
		}
		return nil
	})
}

// packPathError names path, quoted when it holds a control character, with
// the cause of err. A pack chooses its own file names, so the path of a
// failed call, which the system error repeats raw, never goes to the
// terminal as it is.
func packPathError(path string, err error) error {
	return fmt.Errorf("%s: %w", term.Printable(path), pathErrorCause(err))
}

// quoteRefusalPath quotes the spec path a target's refusal names, since a
// pack chooses its file names.
func quoteRefusalPath(err error) error {
	if refusal, ok := errors.AsType[*adapters.Refusal](err); ok {
		refusal.Path = term.Printable(refusal.Path)
	}
	return err
}
