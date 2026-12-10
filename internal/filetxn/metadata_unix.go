//go:build unix

package filetxn

import (
	"os"
	"syscall"
)

func SameFileMetadata(before, after os.FileInfo) bool {
	a, aOK := before.Sys().(*syscall.Stat_t)
	b, bOK := after.Sys().(*syscall.Stat_t)
	if !aOK || !bOK {
		return aOK == bOK
	}
	return a.Uid == b.Uid && a.Gid == b.Gid && a.Nlink == b.Nlink
}
