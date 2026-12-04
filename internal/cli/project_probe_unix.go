//go:build unix

package cli

import (
	"os"
	"syscall"

	"golang.org/x/sys/unix"
)

const projectProbeReadFlags = os.O_RDONLY | unix.O_NONBLOCK

func projectProbeIdentity(_ *os.File, info os.FileInfo) ([2]uint64, bool) {
	if stat, ok := info.Sys().(*syscall.Stat_t); ok {
		return [2]uint64{uint64(stat.Dev), stat.Ino}, true
	}
	return [2]uint64{}, false
}

func projectProbePrivate(_ *os.File, info os.FileInfo) bool {
	stat, ok := info.Sys().(*syscall.Stat_t)
	return ok && int(stat.Uid) == os.Geteuid() && info.Mode().Perm()&0o077 == 0
}

func projectProbeCanExecute(path string) bool {
	return unix.Access(path, unix.X_OK) == nil
}
