//go:build unix

package cli

import (
	"fmt"
	"os"
	"syscall"
)

// settingsFileShared says why replacing the file by rename would change
// more than its text: another name would keep the old copy, or the new
// file would belong to the current user instead of the owner.
func settingsFileShared(info os.FileInfo) string {
	st, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		return ""
	}
	if st.Nlink > 1 {
		return "has another hard link"
	}
	if int(st.Uid) != os.Geteuid() {
		return "belongs to another user"
	}
	return ""
}

func sameSettingsFileMetadata(before, after os.FileInfo) bool {
	a, aOK := before.Sys().(*syscall.Stat_t)
	b, bOK := after.Sys().(*syscall.Stat_t)
	if !aOK || !bOK {
		return aOK == bOK
	}
	return a.Uid == b.Uid && a.Gid == b.Gid && a.Nlink == b.Nlink
}

func preserveSettingsFileGroup(before os.FileInfo) func(*os.File) error {
	if before == nil {
		return nil
	}
	prior, ok := before.Sys().(*syscall.Stat_t)
	if !ok {
		return nil
	}
	return func(pending *os.File) error {
		info, err := pending.Stat()
		if err != nil {
			return fmt.Errorf("inspect pending file group: %w", err)
		}
		if staged, ok := info.Sys().(*syscall.Stat_t); ok && staged.Gid == prior.Gid {
			return nil
		}
		if err := pending.Chown(-1, int(prior.Gid)); err != nil {
			return fmt.Errorf("preserve file group %d: %w", prior.Gid, err)
		}
		return nil
	}
}
