package filetxn

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
)

type WrittenFile struct {
	change Change
	after  Snapshot
}

func (w WrittenFile) Path() string { return w.change.Path }

func (w WrittenFile) After() Snapshot { return w.after }

type Directory struct {
	Path string
	Info os.FileInfo
}

type Journal struct {
	rootInfo    os.FileInfo
	parents     map[string]os.FileInfo
	writes      []WrittenFile
	createdDirs []Directory
}

func (j Journal) Writes() []WrittenFile { return slices.Clone(j.writes) }

func (j Journal) CreatedDirectories() []Directory { return slices.Clone(j.createdDirs) }

func (j Journal) Empty() bool { return len(j.writes) == 0 && len(j.createdDirs) == 0 }

func (j Journal) RefreshSnapshots(files map[string]Snapshot) {
	for i := range j.writes {
		j.writes[i].after = files[j.writes[i].change.Path]
	}
}

func Apply(root string, changes []Change, beforeWrite func(string) error) (Journal, error) {
	anchored, err := os.OpenRoot(root)
	if err != nil {
		return Journal{}, fmt.Errorf("%s: %w", root, err)
	}
	defer func() { _ = anchored.Close() }()
	return ApplyAt(root, anchored, changes, beforeWrite)
}

func ApplyAt(root string, anchored *os.Root, changes []Change, beforeWrite func(string) error) (Journal, error) {
	var journal Journal
	var err error
	journal.rootInfo, err = anchored.Stat(".")
	if err != nil {
		return journal, fmt.Errorf("%s: %w", root, err)
	}
	journal.parents, err = CaptureParents(anchored, changes)
	if err != nil {
		return journal, err
	}
	for _, change := range changes {
		path := filepath.Join(root, filepath.FromSlash(change.Path))
		if err := CheckDirectories(root, path); err != nil {
			return journal, err
		}
		if beforeWrite != nil {
			if err := beforeWrite(change.Path); err != nil {
				return journal, fmt.Errorf("%s: %w", change.Path, err)
			}
		}
		if err := checkParents(anchored, change.Path, journal.parents, true); err != nil {
			return journal, err
		}
		if err := CheckSnapshotAt(anchored, change.Path, change.Before); err != nil {
			return journal, err
		}
		if change.Remove {
			if err := checkRemoval(anchored, journal.parents, change); err != nil {
				return journal, err
			}
			if err := anchored.Remove(change.Path); err != nil {
				return journal, fmt.Errorf("%s: %w", change.Path, err)
			}
			journal.writes = append(journal.writes, WrittenFile{change: change})
			continue
		}
		var missing []string
		for dir := filepath.Dir(change.Path); dir != "."; dir = filepath.Dir(dir) {
			_, err := anchored.Lstat(dir)
			if err == nil {
				break
			}
			if !errors.Is(err, os.ErrNotExist) {
				return journal, fmt.Errorf("%s: %w", dir, err)
			}
			missing = append(missing, dir)
		}
		slices.Reverse(missing)
		for _, dir := range missing {
			if err := checkParents(anchored, dir, journal.parents, false); err != nil {
				return journal, err
			}
			if err := anchored.Mkdir(dir, 0o755); err != nil {
				return journal, fmt.Errorf("%s: %w", dir, err)
			}
			info, err := anchored.Lstat(dir)
			if err != nil {
				return journal, fmt.Errorf("%s: %w", dir, err)
			}
			journal.parents[dir] = info
			journal.createdDirs = append(journal.createdDirs, Directory{Path: dir, Info: info})
		}
		mode := os.FileMode(0o644)
		if change.Before.info != nil {
			mode = change.Before.info.Mode().Perm()
		}
		if change.Mode != 0 {
			mode = change.Mode
		}
		written, err := replaceAt(anchored, journal.parents, change.Path, change.Before, change.After, mode, change.Prepare)
		if err != nil {
			return journal, err
		}
		journal.writes = append(journal.writes, WrittenFile{change: change, after: written})
	}
	return journal, nil
}

func (j Journal) Rollback(root string) (Journal, error) {
	restored := Journal{rootInfo: j.rootInfo, parents: j.parents}
	anchored, err := j.openRoot(root)
	if err != nil {
		return restored, err
	}
	defer func() { _ = anchored.Close() }()
	var failures []error
	for _, written := range slices.Backward(j.writes) {
		path := filepath.Join(root, written.change.Path)
		if err := CheckDirectories(root, path); err != nil {
			failures = append(failures, err)
			continue
		}
		if err := CheckSnapshotAt(anchored, written.change.Path, written.after); err != nil {
			failures = append(failures, err)
			continue
		}
		var after Snapshot
		if written.change.Before.info == nil {
			if err := checkParents(anchored, written.change.Path, j.parents, false); err != nil {
				failures = append(failures, err)
				continue
			}
			if err := anchored.Remove(written.change.Path); err != nil {
				failures = append(failures, fmt.Errorf("%s: %w", path, err))
				continue
			}
		} else {
			var err error
			after, err = replaceAt(anchored, j.parents, written.change.Path, written.after, written.change.Before.data, written.change.Before.info.Mode().Perm(), written.change.Prepare)
			if err != nil {
				failures = append(failures, err)
				continue
			}
		}
		restored.writes = append(restored.writes, WrittenFile{change: Change{Path: written.change.Path}, after: after})
	}
	if err := j.RemoveCreatedDirectories(root); err != nil {
		failures = append(failures, err)
	}
	return restored, errors.Join(failures...)
}

func (j Journal) Reverse() []Change {
	changes := make([]Change, 0, len(j.writes))
	for _, written := range slices.Backward(j.writes) {
		change := Change{Path: written.change.Path, Before: written.after, After: written.change.Before.data, Remove: written.change.Before.info == nil}
		if written.change.Before.info != nil {
			change.Mode = written.change.Before.info.Mode().Perm()
		}
		changes = append(changes, change)
	}
	return changes
}

func (j Journal) Check(root string, readFile func(string) ([]byte, error)) error {
	for _, written := range j.writes {
		path := filepath.Join(root, written.change.Path)
		if err := CheckDirectories(root, path); err != nil {
			return err
		}
		if err := written.after.Check(path, readFile); err != nil {
			return err
		}
	}
	return nil
}

func (j Journal) RemoveCreatedDirectories(root string) error {
	anchored, err := j.openRoot(root)
	if err != nil {
		return err
	}
	defer func() { _ = anchored.Close() }()
	var failures []error
	for _, dir := range slices.Backward(j.createdDirs) {
		info, err := anchored.Lstat(dir.Path)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			failures = append(failures, fmt.Errorf("%s: %w", dir.Path, err))
			continue
		}
		if !os.SameFile(dir.Info, info) || info.Mode() != dir.Info.Mode() {
			failures = append(failures, fmt.Errorf("%s: directory changed; kept it", dir.Path))
			continue
		}
		if err := checkParents(anchored, dir.Path, j.parents, false); err != nil {
			failures = append(failures, err)
			continue
		}
		if err := anchored.Remove(dir.Path); err != nil {
			failures = append(failures, fmt.Errorf("%s: kept directory: %w", dir.Path, err))
		}
	}
	return errors.Join(failures...)
}

func (j Journal) openRoot(path string) (*os.Root, error) {
	root, err := os.OpenRoot(path)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	info, err := root.Stat(".")
	if err != nil || j.rootInfo == nil || !os.SameFile(j.rootInfo, info) {
		_ = root.Close()
		return nil, fmt.Errorf("%s: project directory changed; keep current files", path)
	}
	return root, nil
}
