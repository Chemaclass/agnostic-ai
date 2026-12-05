package atomicfile

import "golang.org/x/sys/unix"

// One syncfs writes every pending file and folder of a file system and
// empties the drive cache once, so files and folders need no call of
// their own. Tests swap these.
var (
	saveFile   func(path string) error
	saveFolder func(path string) error
	saveDrive  = func(folder string) (bool, error) {
		return flushOpen(folder, unix.O_DIRECTORY, unix.Syncfs)
	}
	saveName = func(folder string) error {
		_, err := flushOpen(folder, unix.O_DIRECTORY, unix.Fsync)
		return err
	}
)
