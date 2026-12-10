// Package atomicfile replaces a file whole, so a stop mid-write never
// leaves it short or empty.
package atomicfile

import (
	"errors"
	"fmt"
	"io/fs"
	"math/rand/v2"
	"os"
	"path/filepath"
	"strings"
)

const maxLinkHops = 40

// Write replaces path with data. A symlink at path keeps pointing at the
// file it resolves to. The file keeps its mode, or gets defaultMode when new.
// A file without owner write permission is not replaced.
func Write(path string, data []byte, defaultMode fs.FileMode) error {
	return (Writer{}).Write(path, data, defaultMode)
}

func (w Writer) Write(path string, data []byte, defaultMode fs.FileMode) error {
	target, mode, exists, err := resolve(path, defaultMode)
	if err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	if err := w.CheckGuarded(target, false); err != nil {
		return err
	}
	if err := replace(target, data, mode, exists); err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	return nil
}

// WriteMode is Write, but the file gets exactly mode, whatever its
// earlier mode and the umask.
func WriteMode(path string, data []byte, mode fs.FileMode) error {
	return (Writer{}).WriteMode(path, data, mode)
}

func (w Writer) WriteMode(path string, data []byte, mode fs.FileMode) error {
	target, _, _, err := resolve(path, mode)
	if err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	if err := w.CheckGuarded(target, false); err != nil {
		return err
	}
	if err := replace(target, data, mode, true); err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	return nil
}

// WriteUnflushed is Write without saving the new file to disk before the
// rename. A failed write still leaves the old bytes, but a power loss
// right after may leave the file empty. It suits many files at once,
// where a flush per file costs milliseconds each; Flush then saves them
// together.
func WriteUnflushed(path string, data []byte, defaultMode fs.FileMode) error {
	return (Writer{}).WriteUnflushed(path, data, defaultMode)
}

func (w Writer) WriteUnflushed(path string, data []byte, defaultMode fs.FileMode) error {
	return w.WritePreparedUnflushed(path, data, defaultMode, false, nil)
}

// WriteModeUnflushed is WriteMode without the flush WriteUnflushed skips.
func WriteModeUnflushed(path string, data []byte, mode fs.FileMode) error {
	return (Writer{}).WriteModeUnflushed(path, data, mode)
}

func (w Writer) WriteModeUnflushed(path string, data []byte, mode fs.FileMode) error {
	return w.WritePreparedUnflushed(path, data, mode, true, nil)
}

// WritePreparedUnflushed lets prepare set metadata on the open replacement
// after its bytes are written, before the final mode and rename.
func WritePreparedUnflushed(path string, data []byte, mode fs.FileMode, exact bool, prepare func(*os.File) error) error {
	return (Writer{}).WritePreparedUnflushed(path, data, mode, exact, prepare)
}

func (w Writer) WritePreparedUnflushed(path string, data []byte, mode fs.FileMode, exact bool, prepare func(*os.File) error) error {
	target, replacementMode, exists, err := resolve(path, mode)
	if err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	if err := w.CheckGuarded(target, false); err != nil {
		return err
	}
	if exact {
		replacementMode = mode
	}
	if err := replacePrepared(target, data, replacementMode, exact || exists, false, prepare); err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	return nil
}

// Replace writes data over path with exactly mode, whatever the umask. It
// does not follow a symlink at path: the link itself is replaced.
func Replace(path string, data []byte, mode fs.FileMode) error {
	return (Writer{}).Replace(path, data, mode)
}

func (w Writer) Replace(path string, data []byte, mode fs.FileMode) error {
	if err := w.CheckGuarded(path, false); err != nil {
		return err
	}
	if err := replace(path, data, mode, true); err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	return nil
}

// Create writes data to a new file at path with exactly mode. The file
// appears only once its bytes are on disk. It fails with fs.ErrExist when
// path exists, even if another process creates it during the call.
func Create(path string, data []byte, mode fs.FileMode) error {
	return (Writer{}).Create(path, data, mode)
}

func (w Writer) Create(path string, data []byte, mode fs.FileMode) error {
	if err := w.CheckGuarded(path, false); err != nil {
		return err
	}
	tmp, err := writeTemp(path, data, mode, true, true, nil)
	if err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	defer func() { _ = os.Remove(tmp) }()
	err = os.Link(tmp, path)
	if err != nil && !errors.Is(err, fs.ErrExist) {
		// Some file systems have no hard links; check, then rename.
		if _, statErr := os.Lstat(path); !errors.Is(statErr, fs.ErrNotExist) {
			return fmt.Errorf("%s: %w", path, fs.ErrExist)
		}
		err = rename(tmp, path)
	}
	if err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	return nil
}

func replace(target string, data []byte, mode fs.FileMode, chmod bool) error {
	return replacePrepared(target, data, mode, chmod, true, nil)
}

func replacePrepared(target string, data []byte, mode fs.FileMode, chmod, flush bool, prepare func(*os.File) error) error {
	tmp, err := writeTemp(target, data, mode, chmod, flush, prepare)
	if err != nil {
		return err
	}
	if err := rename(tmp, target); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}

// writeTemp writes data to a new file beside target, synced to disk
// when flush is set.
func writeTemp(target string, data []byte, mode fs.FileMode, chmod, flush bool, prepare func(*os.File) error) (string, error) {
	tmp, err := createTemp(filepath.Dir(target), "."+filepath.Base(target), mode)
	if err != nil {
		return "", err
	}
	_, werr := tmp.Write(data)
	var prepErr error
	if werr == nil && prepare != nil {
		prepErr = prepare(tmp)
	}
	var cerr error
	if chmod {
		cerr = tmp.Chmod(mode)
	}
	var serr error
	if flush {
		serr = tmp.Sync()
	}
	if err := errors.Join(werr, prepErr, cerr, serr, tmp.Close()); err != nil {
		_ = os.Remove(tmp.Name())
		return "", err
	}
	return tmp.Name(), nil
}

// createTemp opens a new file the way os.WriteFile creates one, so the
// process umask applies to mode.
func createTemp(dir, prefix string, mode fs.FileMode) (*os.File, error) {
	for try := 0; ; try++ {
		name := filepath.Join(dir, fmt.Sprintf("%s.%d.tmp", prefix, rand.Uint64()))
		f, err := os.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, mode)
		if errors.Is(err, fs.ErrExist) && try < 100 {
			continue
		}
		return f, err
	}
}

// Target returns the file a write to path replaces, following links as
// the write does, whether or not that file exists yet.
func Target(path string) (string, error) {
	target, _, err := resolveTarget(path)
	return target, err
}

// resolve returns the file to replace, the mode its replacement gets, and
// whether that file exists.
func resolve(path string, defaultMode fs.FileMode) (string, fs.FileMode, bool, error) {
	target, info, err := resolveTarget(path)
	if err != nil {
		return "", 0, false, err
	}
	if info == nil {
		return target, defaultMode, false, nil
	}
	if info.Mode().Perm()&0o200 == 0 {
		return "", 0, false, fs.ErrPermission
	}
	return target, info.Mode().Perm(), true, nil
}

// resolveTarget returns the file path leads to and its info, nil when it
// does not exist. Folders resolve before a ".." in a link is applied, as
// the kernel does.
func resolveTarget(path string) (string, fs.FileInfo, error) {
	target := path
	for hops := 0; ; hops++ {
		var err error
		if target, err = resolveFolder(target); err != nil {
			return "", nil, err
		}
		info, err := os.Lstat(target)
		if errors.Is(err, fs.ErrNotExist) {
			return target, nil, nil
		}
		if err != nil {
			return "", nil, err
		}
		if info.Mode()&fs.ModeSymlink == 0 {
			return target, info, nil
		}
		if resolved, err := filepath.EvalSymlinks(target); err == nil {
			target = resolved
			continue
		} else if !errors.Is(err, fs.ErrNotExist) {
			return "", nil, err
		}
		if hops == maxLinkHops {
			return "", nil, errors.New("too many symbolic links")
		}
		link, err := os.Readlink(target)
		if err != nil {
			return "", nil, err
		}
		if !filepath.IsAbs(link) {
			link = target[:strings.LastIndexByte(target, filepath.Separator)+1] + link
		}
		target = link
	}
}

// resolveFolder resolves the folder part of path, leaving its last element.
func resolveFolder(path string) (string, error) {
	i := strings.LastIndexByte(path, filepath.Separator)
	dir, base := path[:i+1], path[i+1:]
	if dir == "" {
		return path, nil
	}
	if base == "" || base == "." || base == ".." {
		return filepath.EvalSymlinks(path)
	}
	resolved, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return "", err
	}
	return filepath.Join(resolved, base), nil
}
