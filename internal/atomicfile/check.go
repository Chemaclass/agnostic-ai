package atomicfile

import (
	"errors"
	"fmt"
	"io/fs"
	"math/rand/v2"
	"os"
	"path/filepath"
	"syscall"
)

// CheckWrite returns the error Write(path, ..., defaultMode) would return
// for want of permission, and changes nothing: it follows path as the
// write does, refuses a file without write permission, and needs a folder
// it can create the replacement in. Where the system offers no access
// check, only the file mode is checked.
func CheckWrite(path string, defaultMode fs.FileMode) error {
	target, _, _, err := resolve(path, defaultMode)
	if err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	dir := filepath.Dir(target)
	if err := CheckMkdirAll(dir); err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	if _, err := os.Stat(dir); err != nil {
		return nil
	}
	name := filepath.Join(dir, fmt.Sprintf(".%s.%d.tmp", filepath.Base(target), rand.Uint64()))
	if err := CheckCreate(name); err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	return nil
}

// CheckCreate returns the error creating a new file at path, in a folder
// that exists, would return for want of permission, and creates nothing.
// A link at path is followed, as the create follows it.
func CheckCreate(path string) error {
	target := path
	for range 40 {
		info, err := os.Lstat(target)
		if err != nil || info.Mode()&fs.ModeSymlink == 0 {
			break
		}
		next, err := os.Readlink(target)
		if err != nil {
			break
		}
		if !filepath.IsAbs(next) {
			next = filepath.Join(filepath.Dir(target), next)
		}
		target = next
	}
	dir := filepath.Dir(target)
	if _, err := os.Stat(dir); err != nil {
		return &fs.PathError{Op: "open", Path: path, Err: errors.Unwrap(err)}
	}
	if err := writable(dir); err != nil {
		return &fs.PathError{Op: "open", Path: path, Err: err}
	}
	return nil
}

// CheckMkdirAll returns the error os.MkdirAll(dir) would return for want
// of permission, and creates nothing.
func CheckMkdirAll(dir string) error {
	missing := ""
	for p := dir; ; p = filepath.Dir(p) {
		info, err := os.Stat(p)
		if err == nil {
			if !info.IsDir() {
				return &fs.PathError{Op: "mkdir", Path: p, Err: syscall.ENOTDIR}
			}
			if missing == "" {
				return nil
			}
			if err := writable(p); err != nil {
				return &fs.PathError{Op: "mkdir", Path: missing, Err: err}
			}
			return nil
		}
		// A file higher up makes Stat say "not a directory"; MkdirAll
		// fails at that file, so the walk goes on up to it.
		if (!errors.Is(err, fs.ErrNotExist) && !errors.Is(err, syscall.ENOTDIR)) || filepath.Dir(p) == p {
			return nil
		}
		missing = p
	}
}
