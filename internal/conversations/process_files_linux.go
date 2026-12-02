package conversations

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"golang.org/x/sys/unix"
)

type procProcessFiles string

func systemProcessFiles() (processFileReader, error) {
	return mountedProcessFiles("/proc")
}

func mountedProcessFiles(root string) (processFileReader, error) {
	var info unix.Statfs_t
	err := unix.Statfs(root, &info)
	switch {
	case errors.Is(err, fs.ErrNotExist), errors.Is(err, unix.ENOTDIR):
		return lsofProcessFiles{}, nil
	case err != nil:
		return nil, fmt.Errorf("%s: %w", root, err)
	case info.Type != unix.PROC_SUPER_MAGIC:
		return lsofProcessFiles{}, nil
	default:
		return procProcessFiles(root), nil
	}
}

func (proc procProcessFiles) cwds(pids []int) map[int]string {
	cwds := map[int]string{}
	ctx, cancel := context.WithTimeout(context.Background(), psTimeout)
	defer cancel()
	for _, pid := range pids {
		if ctx.Err() != nil {
			break
		}
		if pid <= 0 {
			continue
		}
		folder, err := os.Readlink(filepath.Join(string(proc), strconv.Itoa(pid), "cwd"))
		if err == nil {
			cwds[pid] = folder
		}
	}
	return cwds
}

func (proc procProcessFiles) holders(paths []string) (map[string]int, error) {
	asked := make(map[processFileID]string, len(paths))
	var pathErr error
	for _, path := range paths {
		var info unix.Stat_t
		if err := unix.Stat(path, &info); err != nil {
			pathErr = errors.Join(pathErr, fmt.Errorf("%s: %w", path, err))
			continue
		}
		// lsof reports the last requested name for paths that share an inode.
		asked[processFileIdentity(info)] = path
	}
	if len(asked) == 0 {
		return map[string]int{}, pathErr
	}
	held, err := proc.scanHolders(func(_ context.Context, descriptor string) string {
		var info unix.Stat_t
		if err := unix.Stat(descriptor, &info); err != nil {
			return ""
		}
		return asked[processFileIdentity(info)]
	})
	return held, errors.Join(pathErr, err)
}

func (proc procProcessFiles) holdersUnder(dir string) (map[string]int, error) {
	resolved, err := absoluteFilePath(dir)
	if err != nil {
		return map[string]int{}, err
	}
	var store unix.Stat_t
	if err := unix.Stat(resolved, &store); err != nil {
		return map[string]int{}, fmt.Errorf("%s: %w", dir, err)
	}
	if store.Mode&unix.S_IFMT != unix.S_IFDIR {
		return map[string]int{}, fmt.Errorf("%s: %w", dir, unix.ENOTDIR)
	}
	mount := holderMount(resolved)
	prefix := strings.TrimSuffix(resolved, "/") + "/"
	nestedMount := proc.hasMountUnder(prefix)
	var linkedNames map[processFileID]string
	held, err := proc.scanHolders(func(ctx context.Context, descriptor string) string {
		open, err := os.Readlink(descriptor)
		if err != nil || !filepath.IsAbs(open) {
			return ""
		}
		var info unix.Stat_t
		if err := unix.Stat(descriptor, &info); err != nil {
			return ""
		}
		id := processFileIdentity(info)
		rel, ok := strings.CutPrefix(open, prefix)
		if ok && rel != "" {
			path := filepath.Join(dir, rel)
			var named unix.Stat_t
			if err := unix.Stat(path, &named); err == nil && processFileIdentity(named) == id {
				return path
			}
		}
		if info.Mode&unix.S_IFMT != unix.S_IFREG || info.Nlink == 0 {
			return ""
		}
		// An unlinked descriptor name can still have a live hard link in the store.
		if !nestedMount && info.Nlink == 1 && !strings.HasSuffix(open, " (deleted)") {
			// A second view of a bind-mounted store can name the same inode.
			if info.Dev != store.Dev || mount != 0 && mount == holderMount(descriptor) {
				return ""
			}
		}
		if linkedNames == nil {
			linkedNames = holderLinkedNames(ctx, resolved, dir)
		}
		return linkedNames[id]
	})
	for path := range outOfSight(filepath.Clean(dir), slices.Collect(maps.Keys(held)), nil) {
		delete(held, path)
	}
	return held, err
}

type processFileID struct {
	device uint64
	inode  uint64
}

func processFileIdentity(info unix.Stat_t) processFileID {
	return processFileID{device: uint64(info.Dev), inode: info.Ino} //nolint:unconvert // Linux MIPS uses a 32-bit device ID.
}

func holderMount(path string) uint64 {
	var info unix.Statx_t
	if err := unix.Statx(unix.AT_FDCWD, path, 0, unix.STATX_MNT_ID, &info); err != nil || info.Mask&unix.STATX_MNT_ID == 0 {
		return 0
	}
	return info.Mnt_id
}

func (proc procProcessFiles) hasMountUnder(prefix string) bool {
	raw, err := os.ReadFile(filepath.Join(string(proc), "self", "mountinfo"))
	if err != nil {
		return true
	}
	// The mount-point field escapes these four characters even within a path.
	prefix = strings.NewReplacer(`\`, `\134`, " ", `\040`, "\t", `\011`, "\n", `\012`).Replace(prefix)
	for line := range strings.Lines(string(raw)) {
		fields := strings.SplitN(line, " ", 6)
		if len(fields) > 4 && strings.HasPrefix(fields[4], prefix) {
			return true
		}
	}
	return false
}

func holderLinkedNames(ctx context.Context, resolved, dir string) map[processFileID]string {
	links := map[processFileID]string{}
	_ = filepath.WalkDir(resolved, func(path string, entry fs.DirEntry, err error) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		if err == nil && entry.Type().IsRegular() {
			var info unix.Stat_t
			if err := unix.Lstat(path, &info); err == nil {
				links[processFileIdentity(info)] = filepath.Join(dir, strings.TrimPrefix(path, resolved))
			}
		}
		return nil
	})
	return links
}

func absoluteFilePath(path string) (string, error) {
	absolute, err := filepath.Abs(path)
	if err != nil {
		return "", fmt.Errorf("%s: %w", path, err)
	}
	return filepath.EvalSymlinks(absolute)
}

func (proc procProcessFiles) scanHolders(name func(context.Context, string) string) (map[string]int, error) {
	held := newFileHolders()
	ctx, cancel := context.WithTimeout(context.Background(), psTimeout)
	defer cancel()

	entries, err := os.ReadDir(string(proc))
	if err != nil {
		return held.pids, err
	}
	var pids []int
	for _, entry := range entries {
		if pid, err := strconv.Atoi(entry.Name()); err == nil && pid > 0 && entry.IsDir() {
			pids = append(pids, pid)
		}
	}
	slices.Sort(pids)
	for _, pid := range pids {
		if ctx.Err() != nil {
			break
		}
		proc.recordHolders(ctx, pid, name, held)
	}
	if err := ctx.Err(); err != nil {
		return held.pids, fmt.Errorf("%s: %w", proc, err)
	}
	return held.pids, nil
}

func (proc procProcessFiles) recordHolders(ctx context.Context, pid int, name func(context.Context, string) string, held fileHolders) {
	process := filepath.Join(string(proc), strconv.Itoa(pid))
	folder := filepath.Join(process, "fd")
	fds, err := os.ReadDir(folder)
	if err != nil {
		return
	}
	var command string
	commandRead := false
	for _, fd := range fds {
		if ctx.Err() != nil {
			return
		}
		if fd.Type()&fs.ModeSymlink == 0 {
			continue
		}
		path := name(ctx, filepath.Join(folder, fd.Name()))
		if path == "" {
			continue
		}
		if !commandRead {
			raw, err := os.ReadFile(filepath.Join(process, "comm"))
			if err != nil {
				return
			}
			command = strings.TrimSuffix(string(raw), "\n")
			commandRead = true
		}
		held.add(path, pid, command)
	}
}
