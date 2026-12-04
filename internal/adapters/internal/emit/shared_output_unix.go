//go:build unix

package emit

import (
	"fmt"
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
	return "ask its owner to run sync, or list the path in sync.unmanaged to keep it"
}

func preserveOutputOwner(prior fs.FileInfo) func(*os.File) error {
	if prior == nil || !prior.Mode().IsRegular() {
		return nil
	}
	owner, ok := prior.Sys().(*syscall.Stat_t)
	if !ok {
		return nil
	}
	return func(replacement *os.File) error {
		euid := os.Geteuid()
		if euid != 0 && int(owner.Uid) != euid {
			return fmt.Errorf("preserve output owner: %s; %s: %w", foreignOwner, sharedOutputHint(foreignOwner), fs.ErrPermission)
		}
		info, err := replacement.Stat()
		if err != nil {
			return fmt.Errorf("inspect replacement ownership: %w", err)
		}
		if staged, ok := info.Sys().(*syscall.Stat_t); ok && staged.Uid == owner.Uid && staged.Gid == owner.Gid {
			return nil
		}
		uid := -1
		if euid == 0 {
			uid = int(owner.Uid)
		}
		if err := replacement.Chown(uid, int(owner.Gid)); err != nil {
			return fmt.Errorf("preserve output owner and group %d: %w", owner.Gid, err)
		}
		return nil
	}
}
