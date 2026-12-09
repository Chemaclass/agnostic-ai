package filetxn

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

func CheckDirectories(root, path string) error {
	if filepath.Clean(path) == filepath.Clean(root) {
		return nil
	}
	rel, err := filepath.Rel(root, filepath.Dir(path))
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return fmt.Errorf("%s: outside the project", path)
	}
	current := root
	for _, part := range strings.Split(rel, string(filepath.Separator)) {
		current = filepath.Join(current, part)
		info, err := os.Lstat(current)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return fmt.Errorf("%s: %w", current, err)
		}
		if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("%s: web changes require real project directories; use the CLI", current)
		}
	}
	return nil
}

func ReadSnapshotAt(root *os.Root, path string) (Snapshot, error) {
	info, err := root.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return Snapshot{}, nil
	}
	if err != nil {
		return Snapshot{}, fmt.Errorf("%s: %w", path, err)
	}
	if !info.Mode().IsRegular() {
		return Snapshot{}, fmt.Errorf("%s: is not a regular project file", path)
	}
	file, err := root.Open(path)
	if err != nil {
		return Snapshot{}, fmt.Errorf("%s: %w", path, err)
	}
	defer func() { _ = file.Close() }()
	opened, err := file.Stat()
	if err != nil || !os.SameFile(info, opened) || !SameFileMetadata(info, opened) {
		return Snapshot{}, fmt.Errorf("%s: changed while opening", path)
	}
	data, err := io.ReadAll(file)
	if err != nil {
		return Snapshot{}, fmt.Errorf("%s: %w", path, err)
	}
	after, err := root.Lstat(path)
	if err != nil {
		return Snapshot{}, fmt.Errorf("%s: %w", path, err)
	}
	if !os.SameFile(opened, after) || opened.Mode() != after.Mode() || opened.Size() != after.Size() ||
		!opened.ModTime().Equal(after.ModTime()) || !SameFileMetadata(opened, after) {
		return Snapshot{}, fmt.Errorf("%s: changed while reading", path)
	}
	return Snapshot{info: after, data: data}, nil
}

func CheckSnapshotAt(root *os.Root, path string, before Snapshot) error {
	now, err := ReadSnapshotAt(root, path)
	if err != nil {
		return err
	}
	if !SameSnapshot(before, now) {
		return fmt.Errorf("%s: changed since it was read; keeping the current file", path)
	}
	return nil
}

func openPendingFile(root *os.Root, path string) (*os.File, string, error) {
	var token [16]byte
	if _, err := rand.Read(token[:]); err != nil {
		return nil, "", fmt.Errorf("%s: create pending edit name: %w", path, err)
	}
	temporary := filepath.Join(filepath.Dir(path), ".agnostic-ai-edit-"+hex.EncodeToString(token[:]))
	file, err := root.OpenFile(temporary, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return nil, "", fmt.Errorf("%s: %w", path, err)
	}
	return file, temporary, nil
}

func checkRemoval(root *os.Root, parents map[string]os.FileInfo, change Change) error {
	if err := checkParents(root, change.Path, parents, false); err != nil {
		return err
	}
	if change.Prepare == nil {
		return nil
	}
	// An unlink succeeds even if the group could not be restored on rollback.
	file, temporary, err := openPendingFile(root, change.Path)
	if err != nil {
		return err
	}
	prepareErr := change.Prepare(file)
	if err := errors.Join(prepareErr, file.Close(), root.Remove(temporary)); err != nil {
		return fmt.Errorf("%s: check rollback before removal: %w", change.Path, err)
	}
	if err := CheckSnapshotAt(root, change.Path, change.Before); err != nil {
		return err
	}
	return checkParents(root, change.Path, parents, false)
}

func replaceAt(root *os.Root, parents map[string]os.FileInfo, path string, before Snapshot, data []byte, mode os.FileMode, prepare func(*os.File) error) (Snapshot, error) {
	if err := checkParents(root, path, parents, false); err != nil {
		return Snapshot{}, err
	}
	if err := CheckSnapshotAt(root, path, before); err != nil {
		return Snapshot{}, err
	}
	file, temporary, err := openPendingFile(root, path)
	if err != nil {
		return Snapshot{}, err
	}
	defer func() { _ = file.Close(); _ = root.Remove(temporary) }()
	if prepare != nil {
		if err := prepare(file); err != nil {
			return Snapshot{}, fmt.Errorf("%s: %w", path, err)
		}
	}
	if err := file.Chmod(mode); err != nil {
		return Snapshot{}, fmt.Errorf("%s: %w", path, err)
	}
	if _, err := file.Write(data); err != nil {
		return Snapshot{}, fmt.Errorf("%s: %w", path, err)
	}
	info, err := file.Stat()
	if err != nil {
		return Snapshot{}, fmt.Errorf("%s: %w", path, err)
	}
	if err := file.Close(); err != nil {
		return Snapshot{}, fmt.Errorf("%s: %w", path, err)
	}
	pending, err := root.Lstat(temporary)
	if err != nil {
		return Snapshot{}, fmt.Errorf("%s: pending edit: %w", path, err)
	}
	if !os.SameFile(info, pending) || !SameFileMetadata(info, pending) {
		return Snapshot{}, fmt.Errorf("%s: pending edit changed", path)
	}
	if err := CheckSnapshotAt(root, path, before); err != nil {
		return Snapshot{}, err
	}
	if err := checkParents(root, path, parents, false); err != nil {
		return Snapshot{}, err
	}
	if err := root.Rename(temporary, path); err != nil {
		return Snapshot{}, fmt.Errorf("%s: %w", path, err)
	}
	return Snapshot{data: slices.Clone(data), info: pending}, nil
}

func parentPaths(path string) []string {
	var paths []string
	for parent := filepath.Dir(path); ; parent = filepath.Dir(parent) {
		paths = append(paths, parent)
		if parent == "." {
			break
		}
	}
	slices.Reverse(paths)
	return paths
}

func CaptureParents(root *os.Root, changes []Change) (map[string]os.FileInfo, error) {
	parents := map[string]os.FileInfo{}
	for _, change := range changes {
		for _, path := range parentPaths(change.Path) {
			if _, ok := parents[path]; ok {
				continue
			}
			info, err := root.Lstat(path)
			if errors.Is(err, os.ErrNotExist) {
				parents[path] = nil
				continue
			}
			if err != nil {
				return nil, fmt.Errorf("%s: %w", path, err)
			}
			if !info.IsDir() {
				return nil, fmt.Errorf("%s: parent is not a real directory", path)
			}
			file, err := root.Open(path)
			if err != nil {
				return nil, fmt.Errorf("%s: %w", path, err)
			}
			opened, err := file.Stat()
			_ = file.Close()
			if err != nil {
				return nil, fmt.Errorf("%s: %w", path, err)
			}
			if !os.SameFile(info, opened) {
				return nil, fmt.Errorf("%s: parent changed while reading", path)
			}
			parents[path] = opened
		}
	}
	return parents, nil
}

func checkParents(root *os.Root, path string, parents map[string]os.FileInfo, allowMissing bool) error {
	for _, parent := range parentPaths(path) {
		before, known := parents[parent]
		if !known {
			return fmt.Errorf("%s: parent was not recorded before the change", parent)
		}
		now, err := root.Lstat(parent)
		if errors.Is(err, os.ErrNotExist) && before == nil && allowMissing {
			continue
		}
		if err != nil {
			return fmt.Errorf("%s: %w", parent, err)
		}
		if before == nil || !now.IsDir() || !os.SameFile(before, now) || before.Mode() != now.Mode() {
			return fmt.Errorf("%s: parent directory changed; keeping its files", parent)
		}
	}
	return nil
}
