package cli

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/chemaclass/agnostic-ai/internal/filetxn"
	"github.com/chemaclass/agnostic-ai/internal/projectfs"
)

type builtinProjectSnapshot struct {
	roots []string
	files map[string]filetxn.Snapshot
	dirs  map[string]os.FileInfo
}

func snapshotBuiltinProject(root string, roots []string) (builtinProjectSnapshot, error) {
	tree := builtinProjectSnapshot{roots: slices.Clone(roots), files: map[string]filetxn.Snapshot{}, dirs: map[string]os.FileInfo{}}
	rootInfo, err := os.Stat(root)
	if err != nil {
		return tree, fmt.Errorf("%s: %w", root, err)
	}
	tree.dirs["."] = rootInfo
	if roots == nil {
		roots = []string{"."}
	}
	add := func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		rel, err := builtinRelativePath(root, path)
		if err != nil {
			return err
		}
		if rel == ".agnostic-ai/"+projectLockName {
			return nil
		}
		if entry.Name() == ".git" {
			if entry.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		info, err := entry.Info()
		if err != nil {
			return fmt.Errorf("%s: %w", path, err)
		}
		if info.IsDir() {
			tree.dirs[rel] = info
			return nil
		}
		snap, err := filetxn.ReadSnapshot(path, projectfs.ReadWhole)
		if err != nil {
			return err
		}
		tree.files[rel] = snap
		return nil
	}
	for _, input := range roots {
		if strings.HasPrefix(input, "builtin:") {
			continue
		}
		input = strings.TrimSuffix(input, "/**")
		rel, err := builtinRelativePath(root, input)
		if err != nil {
			return tree, err
		}
		if rel == ".agnostic-ai/"+projectLockName {
			continue
		}
		path := filepath.Join(root, filepath.FromSlash(rel))
		if err := filetxn.CheckDirectories(root, path); err != nil {
			return tree, err
		}
		for parent := filepath.Dir(path); parent != root && path != root; parent = filepath.Dir(parent) {
			info, err := os.Lstat(parent)
			if errors.Is(err, os.ErrNotExist) {
				continue
			}
			if err != nil {
				return tree, fmt.Errorf("%s: %w", parent, err)
			}
			rel, err := builtinRelativePath(root, parent)
			if err != nil {
				return tree, err
			}
			tree.dirs[rel] = info
		}
		info, err := os.Lstat(path)
		if errors.Is(err, os.ErrNotExist) {
			tree.files[rel] = filetxn.Snapshot{}
			continue
		}
		if err != nil {
			return tree, fmt.Errorf("%s: %w", path, err)
		}
		if info.IsDir() {
			if err := filepath.WalkDir(path, add); err != nil {
				return tree, fmt.Errorf("snapshot %s: %w", path, err)
			}
		} else {
			snap, err := filetxn.ReadSnapshot(path, projectfs.ReadWhole)
			if err != nil {
				return tree, err
			}
			tree.files[rel] = snap
		}
	}
	return tree, nil
}

// adoptLockDir records the source folder that creating the project lock
// added, so the preview's snapshot still matches the project.
func (s builtinProjectSnapshot) adoptLockDir(root string) error {
	if _, recorded := s.dirs[defaultBaseDir]; recorded {
		return nil
	}
	info, err := os.Lstat(filepath.Join(root, defaultBaseDir))
	if err != nil {
		return fmt.Errorf("%s: %w", defaultBaseDir, err)
	}
	s.dirs[defaultBaseDir] = info
	return nil
}

func (s builtinProjectSnapshot) sameContent(other builtinProjectSnapshot) bool {
	if len(s.files) != len(other.files) || len(s.dirs) != len(other.dirs) {
		return false
	}
	for path, before := range s.files {
		after, ok := other.files[path]
		if !ok || (before.Info() == nil) != (after.Info() == nil) || !bytes.Equal(before.Data(), after.Data()) {
			return false
		}
		if before.Info() != nil && before.Info().Mode() != after.Info().Mode() {
			return false
		}
	}
	for path, before := range s.dirs {
		after, ok := other.dirs[path]
		if !ok || before.Mode() != after.Mode() {
			return false
		}
	}
	return true
}

func (s builtinProjectSnapshot) check(root string) error {
	now, err := snapshotBuiltinProject(root, s.roots)
	if err != nil {
		return err
	}
	if !s.sameContent(now) {
		return errors.New("project inputs or output files changed; refresh and preview again")
	}
	for path, before := range s.files {
		after := now.files[path].Info()
		if before.Info() != nil && (!os.SameFile(before.Info(), after) || !before.Info().ModTime().Equal(after.ModTime()) || !filetxn.SameFileMetadata(before.Info(), after)) {
			return fmt.Errorf("%s: changed since preview; refresh and preview again", path)
		}
	}
	for path, before := range s.dirs {
		if !os.SameFile(before, now.dirs[path]) {
			return fmt.Errorf("%s: directory changed since preview; refresh and preview again", path)
		}
	}
	return nil
}

func (s builtinProjectSnapshot) afterWrites(root string, journal filetxn.Journal) (builtinProjectSnapshot, error) {
	now, err := snapshotBuiltinProject(root, s.roots)
	if err != nil {
		return now, err
	}
	expected := make(map[string]filetxn.Snapshot, len(s.files))
	maps.Copy(expected, s.files)
	for _, write := range journal.Writes() {
		expected[write.Path()] = write.After()
	}
	for path, snap := range expected {
		current, ok := now.files[path]
		if !ok && snap.Info() == nil {
			continue
		}
		if !ok || !filetxn.SameSnapshot(snap, current) {
			return now, fmt.Errorf("%s: changed during the operation", path)
		}
	}
	for path, snap := range now.files {
		if old, ok := expected[path]; !ok || !filetxn.SameSnapshot(old, snap) {
			return now, fmt.Errorf("%s: appeared during the operation", path)
		}
	}
	expectedDirs := make(map[string]os.FileInfo, len(s.dirs))
	maps.Copy(expectedDirs, s.dirs)
	for _, dir := range journal.CreatedDirectories() {
		rel, err := builtinRelativePath(root, dir.Path)
		if err != nil {
			return now, err
		}
		expectedDirs[rel] = dir.Info
	}
	for path, info := range now.dirs {
		expected, ok := expectedDirs[path]
		if !ok || !os.SameFile(expected, info) || expected.Mode() != info.Mode() {
			return now, fmt.Errorf("%s: directory changed during the operation", path)
		}
	}
	for path := range s.dirs {
		if _, ok := now.dirs[path]; !ok {
			return now, fmt.Errorf("%s: directory disappeared during the operation", path)
		}
	}
	return now, nil
}
