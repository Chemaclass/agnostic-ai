//go:build darwin || linux

package atomicfile

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"

	"golang.org/x/sync/errgroup"
	"golang.org/x/sys/unix"
)

// flushJobs bounds the files saved at once. Past eight the drive, not
// the caller, sets the pace.
const flushJobs = 8

// Flush saves to disk the files at paths, written without a flush, and
// the folders that name them, with one drive flush per file system where
// a flush per file would empty the drive cache every time. A path that
// is gone, such as a removed output, still has its folder saved, and a
// link has the file it points at saved too. A file or folder that cannot
// be opened, or a file system without the calls, is passed over.
func Flush(paths []string) error {
	if len(paths) == 0 {
		return nil
	}
	paths = withLinkTargets(paths)
	if saveFile != nil {
		files := errgroup.Group{}
		files.SetLimit(flushJobs)
		for _, path := range paths {
			files.Go(func() error { return saveFile(path) })
		}
		if err := files.Wait(); err != nil {
			return err
		}
	}
	folders := flushFolders(paths)
	if saveFolder != nil {
		for _, f := range folders {
			if err := saveFolder(f.path); err != nil {
				return err
			}
		}
	}
	flushed := map[uint64]bool{}
	for _, f := range folders {
		if flushed[f.device] {
			continue
		}
		reached, err := saveDrive(f.path)
		if err != nil {
			return err
		}
		flushed[f.device] = reached
	}
	return nil
}

// FlushName saves to disk the folder that names path, for a file whose
// bytes are there already, such as one Replace wrote.
func FlushName(path string) error {
	return saveName(filepath.Dir(path))
}

// withLinkTargets adds the file each symbolic link among paths resolves
// to. A write through a link replaces that file, in its own folder.
func withLinkTargets(paths []string) []string {
	out := paths
	for _, path := range paths {
		info, err := os.Lstat(path)
		if err != nil || info.Mode()&os.ModeSymlink == 0 {
			continue
		}
		if target, err := filepath.EvalSymlinks(path); err == nil {
			out = append(slices.Clip(out), target)
		}
	}
	return out
}

// folder is a directory to save and the file system that holds it.
type folder struct {
	path   string
	device uint64
}

// flushFolders returns each existing folder above paths once, as far up
// as its file system reaches. A new folder is on disk only once the
// folder that names it is, so the parents count too. A relative path
// stops at the working directory.
func flushFolders(paths []string) []folder {
	seen := map[string]bool{}
	var out []folder
	for _, path := range paths {
		var below *uint64
		for dir := filepath.Dir(path); !seen[dir]; dir = filepath.Dir(dir) {
			var st unix.Stat_t
			err := unix.Stat(dir, &st)
			for errors.Is(err, unix.EINTR) {
				err = unix.Stat(dir, &st)
			}
			if err != nil || st.Mode&unix.S_IFMT != unix.S_IFDIR {
				seen[dir] = true
				continue
			}
			device := uint64(st.Dev) //nolint:gosec // a device number is an id, signed on macOS
			if below != nil && *below != device {
				// Another path may still start in this folder.
				break
			}
			seen[dir] = true
			below = &device
			out = append(out, folder{path: dir, device: device})
		}
	}
	return out
}

// openToFlush opens path read-only. It returns -1 and no error for a
// path that cannot or need not be saved.
func openToFlush(path string, flag int) (int, error) {
	for {
		fd, err := unix.Open(path, unix.O_RDONLY|unix.O_NONBLOCK|unix.O_CLOEXEC|flag, 0)
		switch {
		case err == nil:
			return fd, nil
		case errors.Is(err, unix.EINTR):
			continue
		case skipFlush(err):
			return -1, nil
		}
		return -1, fmt.Errorf("open %s to flush: %w", path, err)
	}
}

// flushOpen runs flush on path's open descriptor. It reports whether the
// call was made: false when path could not be opened.
func flushOpen(path string, flag int, flush func(fd int) error) (bool, error) {
	fd, err := openToFlush(path, flag)
	if fd < 0 {
		return false, err
	}
	defer func() { _ = unix.Close(fd) }()
	for {
		err := flush(fd)
		if errors.Is(err, unix.EINTR) {
			continue
		}
		if err != nil && !skipFlush(err) {
			return true, fmt.Errorf("flush %s: %w", path, err)
		}
		return true, nil
	}
}

// skipFlush reports an error that means path cannot or need not be
// saved: it is gone, is a link, cannot be opened, or lies on a file
// system without the call.
func skipFlush(err error) bool {
	for _, skip := range []error{
		unix.ENOENT, unix.ENOTDIR, unix.ELOOP, unix.EACCES, unix.EPERM, unix.ENXIO,
		unix.EINVAL, unix.ENOTSUP, unix.ENOTTY, unix.ENOSYS, unix.EROFS,
	} {
		if errors.Is(err, skip) {
			return true
		}
	}
	return false
}
