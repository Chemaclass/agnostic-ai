package atomicfile

import "golang.org/x/sys/unix"

// A plain fsync hands a file or folder to the drive, which may keep it
// in its cache; F_FULLFSYNC then empties that cache, once per file
// system. Go's File.Sync does both on every call. Tests swap these.
var (
	saveFile = func(path string) error {
		_, err := flushOpen(path, unix.O_NOFOLLOW, unix.Fsync)
		return err
	}
	saveFolder = func(path string) error {
		_, err := flushOpen(path, unix.O_DIRECTORY, unix.Fsync)
		return err
	}
	saveDrive = func(folder string) (bool, error) {
		return flushOpen(folder, unix.O_DIRECTORY, func(fd int) error {
			_, err := unix.FcntlInt(uintptr(fd), unix.F_FULLFSYNC, 0) //nolint:gosec // a file descriptor is not negative
			return err
		})
	}
	saveName = func(folder string) error {
		if err := saveFolder(folder); err != nil {
			return err
		}
		_, err := saveDrive(folder)
		return err
	}
)
