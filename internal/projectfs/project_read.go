package projectfs

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// ReadWhole reads a file the way the load did: never a pipe or a
// device, which a file swapped in after the load could be, and with no
// size limit: it serves the files sync copies or compares, which can hold
// a skill asset larger than the limit of ReadBounded. A link to the null
// device, which turns a tool's file off, reads as empty.
func ReadWhole(path string) ([]byte, error) {
	return ReadWholeWithAccess(path, Access{})
}

func ReadWholeWithAccess(path string, access Access) ([]byte, error) {
	if PreviewStandsForNotAFile(path, access) {
		return nil, ErrNotRegularFile
	}
	data, err := access.ReadRegularFile(path, 0)
	if errors.Is(err, ErrNotRegularFile) && IsNullDevice(path) {
		return nil, nil
	}
	return data, err
}

// ReadBounded reads a project file that is not a spec: at most
// MaxFileBytes, and never a pipe or a device. Its errors do not
// name the file; callers add the path.
func ReadBounded(path string) ([]byte, error) {
	return ReadBoundedWithAccess(path, Access{})
}

func ReadBoundedWithAccess(path string, access Access) ([]byte, error) {
	data, err := access.ReadRegularFile(path, MaxFileBytes)
	if errors.Is(err, ErrNotRegularFile) && IsNullDevice(path) {
		return nil, nil
	}
	return data, err
}

// PreviewStandsForNotAFile reports whether path, in an import preview's
// copy, is the link to nothing that stands for a pipe, socket or device
// of the project, so a read of it refuses the file as the import's read
// of the project's file does, without opening it.
func PreviewStandsForNotAFile(path string, access Access) bool {
	if !PreviewLinkToNothing(path) {
		return false
	}
	original, ok := access.PreviewPath(path)
	if !ok {
		return false
	}
	info, err := os.Stat(original)
	return err == nil && WaitsOnOpen(info.Mode()) && !IsNullDevice(original)
}

// PreviewNotAFileDir is the missing folder a link to nothing in the copy
// points into when it stands for a pipe, socket or device the copy does
// not hold. The copy's other links to nothing point into another folder.
const PreviewNotAFileDir = ".agnostic-ai-preview-not-a-file"

// PreviewLinkToNothing reports whether path is a link the preview copy
// holds in place of a link to a pipe, socket or device: the project's
// file there is not missing, so reading it in the copy would say so
// wrongly.
func PreviewLinkToNothing(path string) bool {
	target, err := os.Readlink(path)
	return err == nil && slices.Contains(strings.Split(filepath.ToSlash(target), "/"), PreviewNotAFileDir)
}

// WaitsOnOpen reports whether a file of mode is a pipe, a socket or a
// device: opening a pipe waits for a writer, a socket does not open, and
// a device such as /dev/zero reads without end. The copy holds none of
// them, as ReadLinkedFile reads none. A Windows reparse point
// that is no link reports as irregular, yet it reads, so only these
// kinds count.
func WaitsOnOpen(mode fs.FileMode) bool {
	return mode&(fs.ModeNamedPipe|fs.ModeSocket|fs.ModeDevice|fs.ModeCharDevice) != 0
}
