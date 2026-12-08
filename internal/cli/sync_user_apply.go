package cli

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"

	"github.com/chemaclass/agnostic-ai/internal/atomicfile"
)

// pruneEmptyUserDirs removes directories a removal left empty, such as
// a deleted skill folder or an Antigravity agent folder, stopping at the
// managed tree root. Best effort: a directory holding anything stays.
func pruneEmptyUserDirs(removals, trees []string) {
	for _, path := range removals {
		for dir := filepath.Dir(path); inManagedTree(dir, trees); dir = filepath.Dir(dir) {
			if os.Remove(dir) != nil {
				break
			}
		}
	}
}

// preflightUserWrites stops on an unrecorded file in a managed tree
// before anything is written. A file, or a whole skill folder, holding
// exactly what this run writes there is adopted instead, so a lost state
// does not strand earlier output. It returns the adopted paths.
func preflightUserWrites(writes []userWrite, trees []string, old, next userState) ([]string, error) {
	owned := map[string]bool{}
	for _, p := range old.Files {
		owned[p] = true
	}
	skillEntries := map[string]bool{}
	for _, paths := range next.Skills {
		for _, path := range paths {
			if filepath.Base(path) == "SKILL.md" {
				skillEntries[path] = true
			}
		}
	}
	planned := map[string][]byte{}
	for _, w := range writes {
		planned[w.path] = w.data
	}
	var adopted, folders []string
	for _, w := range writes {
		if inManagedTree(w.path, trees) && !owned[w.path] {
			if skillEntries[w.path] {
				dir := filepath.Dir(w.path)
				if _, err := os.Stat(dir); err == nil {
					same, err := userFolderMatches(dir, planned)
					if err != nil {
						return nil, err
					}
					if !same {
						return nil, fmt.Errorf("%s: unmanaged user-level skill collision", dir)
					}
					if _, err := os.Stat(w.path); err == nil {
						adopted = append(adopted, dir)
						folders = append(folders, dir)
					}
				}
			}
			if _, err := os.Stat(w.path); err == nil {
				if data, err := os.ReadFile(w.path); err != nil || !bytes.Equal(data, w.data) {
					return nil, fmt.Errorf("%s: unmanaged user-level spec collision", w.path)
				}
				if !inManagedTree(w.path, folders) {
					adopted = append(adopted, w.path)
				}
			}
		}
		// A single user file, such as CLAUDE.md or settings.json kept in
		// a dotfiles repo, is written through its link. A link inside a
		// tree sync owns file by file is refused.
		if info, err := os.Lstat(w.path); err == nil && info.Mode()&os.ModeSymlink != 0 {
			if data, err := os.ReadFile(w.path); err == nil && bytes.Equal(data, w.data) {
				continue
			}
			if inManagedTree(w.path, trees) {
				return nil, fmt.Errorf("%s: refusing to replace symlink", w.path)
			}
			if _, err := filepath.EvalSymlinks(w.path); err != nil {
				return nil, fmt.Errorf("%s: broken symlink: %w", w.path, err)
			}
		}
	}
	return adopted, nil
}

// userFolderMatches reports whether every file in dir is one this run
// writes, with the same bytes. Files the run adds are allowed, and so is
// the .bak copy that --backup keeps of one of them; a file of any other
// content, or one the run does not write, is not.
func userFolderMatches(dir string, planned map[string][]byte) (bool, error) {
	same := true
	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		if _, ok := planned[strings.TrimSuffix(path, ".bak")]; ok && strings.HasSuffix(path, ".bak") && d.Type().IsRegular() {
			return nil
		}
		want, ok := planned[path]
		if !ok || !d.Type().IsRegular() {
			same = false
			return filepath.SkipAll
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return fmt.Errorf("read %s: %w", path, err)
		}
		if !bytes.Equal(data, want) {
			same = false
			return filepath.SkipAll
		}
		return nil
	})
	return same, err
}

// inManagedTree reports whether path sits under one of the directory
// surfaces sync --scope user owns for the targets in this run.
func inManagedTree(path string, trees []string) bool {
	for _, tree := range trees {
		if strings.HasPrefix(path, tree+string(filepath.Separator)) {
			return true
		}
	}
	return false
}

func removePaths(paths, drop []string) []string {
	unwanted := map[string]bool{}
	for _, p := range drop {
		unwanted[p] = true
	}
	out := paths[:0]
	for _, p := range paths {
		if !unwanted[p] {
			out = append(out, p)
		}
	}
	return out
}

func removePathPrefix(paths []string, prefix string, keep func(string) bool) []string {
	out := paths[:0]
	for _, p := range paths {
		if !strings.HasPrefix(p, prefix) || keep(p) {
			out = append(out, p)
		}
	}
	return out
}

func removedUserFiles(old, next []string, writes ...userWrite) []string {
	keep := map[string]bool{}
	for _, p := range next {
		keep[p] = true
	}
	for _, write := range writes {
		for _, path := range write.keepAliases {
			keep[path] = true
		}
	}
	var out []string
	for _, p := range old {
		if !keep[p] {
			out = append(out, p)
		}
	}
	return out
}

func removalChangedSincePlan(guards map[string]*diskSnapshot, path string, data []byte) error {
	if guard, ok := guards[path]; ok && (guard.absent || !bytes.Equal(guard.data, data)) {
		return fmt.Errorf("%s changed while sync ran, likely written by the tool itself; rerun the sync", path)
	}
	return nil
}

// applyUserChanges writes and removes files, rolling everything back
// on the first failure. It returns a note for each symlink it wrote
// through or removed.
func applyUserChanges(writes []userWrite, removals []string, backup bool, guards map[string]*diskSnapshot, commands ...map[string][]string) (linked []string, err error) {
	a := &userApply{backup: backup, guards: guards}
	if len(commands) != 0 {
		a.commands = commands[0]
	}
	for _, w := range writes {
		if err := a.write(w); err != nil {
			return nil, errors.Join(err, a.rollback())
		}
	}
	for _, path := range removals {
		if err := a.remove(path); err != nil {
			return nil, errors.Join(err, a.rollback())
		}
	}
	return a.linked, nil
}

// userApply is one run of applyUserChanges: what it changed so far,
// so a failure can put it back.
type userApply struct {
	backup   bool
	guards   map[string]*diskSnapshot
	commands map[string][]string
	done     []userPrior
	linked   []string
}

// userPrior is a path as it was before applyUserChanges changed it.
type userPrior struct {
	path   string
	data   []byte
	mode   fs.FileMode
	absent bool
	// wrote is what the run put at path; removed marks a path it deleted.
	wrote   []byte
	removed bool
	// link is the text of a symlink removed at path.
	link string
	// backupOf is the path whose .bak copy this entry wrote.
	backupOf string
	// dir marks a folder the run created.
	dir bool
}

func (a *userApply) rollback() error {
	var errs []error
	left := map[string]bool{}
	for _, p := range slices.Backward(a.done) {
		// The .bak of a file left changed is the only copy of its
		// bytes from before the run.
		if p.backupOf != "" && left[p.backupOf] {
			errs = append(errs, fmt.Errorf("kept %s, it holds %s as it was before the run", p.path, p.backupOf))
			continue
		}
		if err := p.undo(); err != nil {
			left[p.path] = true
			errs = append(errs, fmt.Errorf("could not undo %s, it is left changed: %w", p.path, err))
		}
	}
	return errors.Join(errs...)
}

func (p userPrior) undo() error {
	if p.dir {
		// A folder that holds anything stays, and so does its content.
		_ = os.Remove(p.path)
		return nil
	}
	if p.link != "" {
		return os.Symlink(p.link, p.path)
	}
	current, err := os.ReadFile(p.path)
	gone := errors.Is(err, fs.ErrNotExist)
	switch {
	case p.absent && gone:
		return nil
	case err != nil && (!p.removed || !gone):
		return err
	case p.removed != gone || !bytes.Equal(current, p.wrote):
		return errors.New("another tool wrote it during the run")
	case p.absent:
		return os.Remove(p.path)
	}
	return replaceUserFile(p.path, p.data, p.mode.Perm())
}

func (a *userApply) keepBackup(path, of string, data []byte, mode fs.FileMode) error {
	bak := path + ".bak"
	if info, err := os.Lstat(bak); err == nil && !info.Mode().IsRegular() {
		return fmt.Errorf("backup %s: %s is not a regular file; move it aside and rerun", path, bak)
	}
	old, err := os.ReadFile(bak)
	absent := os.IsNotExist(err)
	if err != nil && !absent {
		return fmt.Errorf("backup %s: %w", path, err)
	}
	oldMode := mode
	if info, err := os.Stat(bak); err == nil {
		oldMode = info.Mode()
	}
	// The copy of a private file must be private too.
	if err := replaceUserFile(bak, data, mode.Perm()); err != nil {
		return fmt.Errorf("backup %s: %w", path, err)
	}
	a.done = append(a.done, userPrior{path: bak, data: old, mode: oldMode, absent: absent, wrote: data, backupOf: of})
	return nil
}

func (a *userApply) write(w userWrite) error {
	old, err := os.ReadFile(w.path)
	absent := os.IsNotExist(err)
	if err != nil && !absent {
		return fmt.Errorf("read %s: %w", w.path, err)
	}
	if !absent && reflect.DeepEqual(old, w.data) {
		return nil
	}
	if w.planned != nil && (w.planned.absent != absent || !bytes.Equal(w.planned.data, old)) {
		return fmt.Errorf("%s changed while sync ran, likely written by the tool itself; rerun the sync", w.path)
	}
	mode := fs.FileMode(0o644)
	if info, statErr := os.Stat(w.path); statErr == nil {
		mode = info.Mode()
	}
	// Replace the file a symlink points at, so the link stays.
	target := w.path
	if info, err := os.Lstat(w.path); err == nil && info.Mode()&os.ModeSymlink != 0 {
		if target, err = filepath.EvalSymlinks(w.path); err != nil {
			return fmt.Errorf("%s: broken symlink: %w", w.path, err)
		}
		a.linked = append(a.linked, "wrote through symlink "+w.path+" -> "+target)
	}
	if err := a.mkdirAll(filepath.Dir(target)); err != nil {
		return fmt.Errorf("create directory for %s: %w", w.path, err)
	}
	if a.backup && !absent {
		if err := a.keepBackup(w.path, target, old, mode); err != nil {
			return err
		}
	}
	// A user's own file, such as an MCP config holding API keys at
	// 0600, keeps its permission bits.
	perm := w.mode
	if (!w.owned || w.keepMode) && !absent {
		perm = mode.Perm()
	}
	if err := replaceUserFile(target, w.data, perm); err != nil {
		return err
	}
	a.done = append(a.done, userPrior{path: target, data: old, mode: mode, absent: absent, wrote: w.data})
	return nil
}

// mkdirAll creates dir and records each folder it created, outermost
// first, so the undo removes the deepest first.
func (a *userApply) mkdirAll(dir string) error {
	var missing []string
	for d := dir; filepath.Dir(d) != d; d = filepath.Dir(d) {
		if _, err := os.Lstat(d); !errors.Is(err, fs.ErrNotExist) {
			break
		}
		missing = append(missing, d)
	}
	for _, d := range slices.Backward(missing) {
		err := os.Mkdir(d, 0o755)
		if err == nil {
			a.done = append(a.done, userPrior{path: d, dir: true})
			continue
		}
		if !errors.Is(err, fs.ErrExist) {
			return err
		}
	}
	return os.MkdirAll(dir, 0o755)
}

func (a *userApply) remove(path string) error {
	// Removing a file reached through a symlink removes the file the
	// link points at, then the link, so no stale copy stays behind
	// in a dotfiles repository.
	if info, err := os.Lstat(path); err == nil && info.Mode()&os.ModeSymlink != 0 {
		for _, paths := range a.commands {
			if slices.Contains(paths, path) {
				return fmt.Errorf("%s: refusing to remove a command through a symlink", path)
			}
		}
		return a.removeLink(path)
	}
	data, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("read managed %s: %w", path, err)
	}
	if err := removalChangedSincePlan(a.guards, path, data); err != nil {
		return err
	}
	info, err := os.Stat(path)
	if err != nil {
		return fmt.Errorf("stat managed %s: %w", path, err)
	}
	if a.backup {
		if err := a.keepBackup(path, path, data, info.Mode()); err != nil {
			return err
		}
	}
	if err := os.Remove(path); err != nil {
		return fmt.Errorf("remove managed %s: %w", path, err)
	}
	a.done = append(a.done, userPrior{path: path, data: data, mode: info.Mode(), removed: true})
	return nil
}

func (a *userApply) removeLink(path string) error {
	text, err := os.Readlink(path)
	if err != nil {
		return fmt.Errorf("read symlink %s: %w", path, err)
	}
	if target, err := filepath.EvalSymlinks(path); err == nil {
		data, readErr := os.ReadFile(target)
		targetInfo, statErr := os.Stat(target)
		if readErr != nil || statErr != nil {
			return fmt.Errorf("read managed %s: %w", target, errors.Join(readErr, statErr))
		}
		if err := removalChangedSincePlan(a.guards, path, data); err != nil {
			return err
		}
		if a.backup {
			if err := a.keepBackup(path, target, data, targetInfo.Mode()); err != nil {
				return err
			}
		}
		if err := os.Remove(target); err != nil {
			return fmt.Errorf("remove managed %s: %w", target, err)
		}
		a.done = append(a.done, userPrior{path: target, data: data, mode: targetInfo.Mode(), removed: true})
		a.linked = append(a.linked, "removed "+target+" and its symlink "+path)
	}
	if err := os.Remove(path); err != nil {
		return fmt.Errorf("remove managed %s: %w", path, err)
	}
	a.done = append(a.done, userPrior{path: path, link: text})
	return nil
}

// replaceUserFileOnDisk puts every file on disk before it takes its
// path, so a crash never leaves a short file beside the state or a backup
// that records it. It refuses a file another tool created since the check.
func replaceUserFileOnDisk(path string, data []byte, mode fs.FileMode) error {
	if _, err := os.Lstat(path); !errors.Is(err, fs.ErrNotExist) {
		return atomicfile.Replace(path, data, mode)
	}
	return atomicfile.Create(path, data, mode)
}

var replaceUserFile = replaceUserFileOnDisk
