package projectfs

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
)

// MaxFileBytes is the most one text file sync reads whole may hold: a
// spec, an instructions file, a config file, an overlay, an imported
// file or a hook script. The largest of each in this repository and in
// docs/examples is under 14 KB, so 8 MiB is hundreds of times real use.
// Skill assets are copied as they are and have no limit.
const MaxFileBytes = 8 << 20

// ErrNotRegularFile is why a read turned away a pipe, socket or device.
var ErrNotRegularFile = errors.New("it is a pipe or a device, not a file")

// FileTooLargeError is the refusal for a file over the byte limit of its
// reader. Exact is false when the file grew past the limit while it was
// read, so Size is only a lower bound.
type FileTooLargeError struct {
	Size, Limit int64
	Exact       bool
}

func (e *FileTooLargeError) Error() string {
	more := ""
	if !e.Exact {
		more = "at least "
	}
	return fmt.Sprintf("it is %s%d bytes, over the limit of %d bytes", more, e.Size, e.Limit)
}

// irregularMode is what an open can wait on or never finish reading.
// Since Go 1.23 a Windows reparse point that is no link, as a cloud
// drive uses for a file it keeps online, reports as irregular, yet it
// reads, so only these types are turned away.
const irregularMode = fs.ModeNamedPipe | fs.ModeSocket | fs.ModeDevice

// ReadRegularFile reads the file at path, following links, and refuses a
// pipe, socket or device with ErrNotRegularFile, and a file over limit
// bytes with *FileTooLargeError; a limit of 0 or less sets none. The
// type is checked before the open, so a pipe is not waited on, and again
// on the open handle, so a file swapped for a pipe in between is caught
// too. The open does not block, and the read stops one byte past limit
// whatever the file grows to. Errors do not name path, except the
// ones the open itself gives.
func ReadRegularFile(path string, limit int64) ([]byte, error) {
	return (Access{}).ReadRegularFile(path, limit)
}

func (access Access) ReadRegularFile(path string, limit int64) ([]byte, error) {
	info, err := os.Stat(path)
	if err == nil && info.Mode()&irregularMode != 0 {
		return nil, ErrNotRegularFile
	}
	if errors.Is(err, fs.ErrNotExist) && access.previewStandsForIrregular(path) {
		return nil, ErrNotRegularFile
	}
	file, err := os.OpenFile(path, os.O_RDONLY|openNoWait, 0)
	if err != nil {
		return nil, err
	}
	defer func() { _ = file.Close() }()
	return readOpenFile(file, limit)
}

// previewStandsForIrregular reports whether path is a link to nothing in
// a preview copy that stands for a pipe, socket or device of the project:
// the copy holds one so that no open waits on it, and a read refuses it
// as the read of the project's file does. Outside a preview it is false.
func (access Access) previewStandsForIrregular(path string) bool {
	original, ok := access.PreviewStandIn(path)
	return ok && !IsNullDevice(original)
}

// PreviewStandIn returns the project file that path, a link to nothing
// in a preview copy, stands for, when that file is a pipe, socket or
// device, the null device included.
func (access Access) PreviewStandIn(path string) (string, bool) {
	if access.preview == nil {
		return "", false
	}
	if info, err := os.Lstat(path); err != nil || info.Mode()&fs.ModeSymlink == 0 {
		return "", false
	}
	original, ok := access.PreviewPath(path)
	if !ok {
		return "", false
	}
	info, err := os.Stat(original)
	return original, err == nil && info.Mode()&irregularMode != 0
}

// readOpenFile is ReadRegularFile for a file that is already open.
func readOpenFile(file *os.File, limit int64) ([]byte, error) {
	info, err := file.Stat()
	if err != nil {
		return nil, err
	}
	if info.Mode()&irregularMode != 0 {
		return nil, ErrNotRegularFile
	}
	if limit <= 0 {
		return io.ReadAll(file)
	}
	if info.Mode().IsRegular() && info.Size() > limit {
		return nil, &FileTooLargeError{Size: info.Size(), Limit: limit, Exact: true}
	}
	return readLimited(file, limit)
}

// readLimited reads r to its end, or one byte past limit.
func readLimited(r io.Reader, limit int64) ([]byte, error) {
	data, err := io.ReadAll(io.LimitReader(r, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > limit {
		return nil, &FileTooLargeError{Size: int64(len(data)), Limit: limit}
	}
	return data, nil
}

// ReadError names path in a refusal ReadRegularFile gives, which does not
// name it; any other error, such as the open's, already does.
func ReadError(path string, err error) error {
	if errors.Is(err, ErrNotRegularFile) || isTooLarge(err) {
		return fmt.Errorf("read %s: %w", path, err)
	}
	return err
}

// IsNullDevice reports whether path is, or links to, the null device,
// which a user links a tool's file to in order to turn it off.
func IsNullDevice(path string) bool {
	info, err := os.Stat(path)
	if err != nil {
		return false
	}
	null, err := os.Stat(os.DevNull)
	return err == nil && os.SameFile(info, null)
}

// IsPipeOrDevice reports whether mode is a pipe, socket or device, which
// a read turns away.
func IsPipeOrDevice(mode fs.FileMode) bool { return mode&irregularMode != 0 }

// NamesFile reports whether err is a refusal ReadLinkedFile or ReadError
// already worded with the file's path, which a caller should not name again.
func NamesFile(err error) bool {
	return errors.Is(err, ErrNotRegularFile) || isTooLarge(err)
}

func isTooLarge(err error) bool {
	_, ok := errors.AsType[*FileTooLargeError](err)
	return ok
}
