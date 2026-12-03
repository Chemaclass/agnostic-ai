//go:build unix

package emit

import (
	"io/fs"
	"os"
	"syscall"
)

const (
	hardLinked   = "it has another hard link"
	foreignOwner = "it belongs to another user"
)

// sharedOutput says why replacing the file by rename would change more
// than its bytes: another name would keep the old copy, or the file would
// pass from its owner to the current user. Root gives the owner back.
func sharedOutput(info fs.FileInfo) string {
	st, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		return ""
	}
	if st.Nlink > 1 {
		return hardLinked
	}
	if euid := os.Geteuid(); euid != 0 && int(st.Uid) != euid {
		return foreignOwner
	}
	return ""
}

func sharedOutputHint(reason string) string {
	if reason == hardLinked {
		return "remove the other link, or replace it with a copy, then sync again"
	}
	return "sync as its owner, or take ownership of it"
}

// keepOwner gives path back the owner and group of prior, which a
// replace by rename as root changes.
func keepOwner(path string, prior fs.FileInfo) error {
	st, ok := prior.Sys().(*syscall.Stat_t)
	if !ok || os.Geteuid() != 0 {
		return nil
	}
	return os.Chown(path, int(st.Uid), int(st.Gid))
}
