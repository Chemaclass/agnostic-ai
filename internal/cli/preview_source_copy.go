package cli

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"syscall"

	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/filealias"
)

// copyImportSourceDir copies the source folder dir to target. A missing
// folder is left for the import to create, unless dir is a link, which
// the import cannot create through. The copy leaves each retained
// folder as it is. With mirror, target is where the import in the copy
// looks for dir, and a folder that cannot be copied is mirrored there
// (see mirrorImportSourcePath).
func copyImportSourceDir(dir, target, previewRoot string, retained []string, mirror bool, copied previewCopy) error {
	root, resolveErr := config.ResolveSourceAlias(dir)
	if mirror {
		if info, err := os.Stat(root); resolveErr != nil || err != nil || !info.IsDir() {
			return mirrorImportSourcePath(dir, target, previewRoot, copied.modes)
		}
	}
	if resolveErr != nil && !errors.Is(resolveErr, fs.ErrNotExist) {
		return fmt.Errorf("%s: %w", dir, resolveErr)
	}
	if resolveErr != nil {
		if info, err := os.Lstat(dir); err == nil && (info.Mode()&os.ModeSymlink != 0 || config.SourceDirectoryLink(info)) {
			return fmt.Errorf("%s: %w", dir, resolveErr)
		}
		return nil
	}
	if err := os.MkdirAll(target, 0o700); err != nil {
		return fmt.Errorf("create source preview: %w", err)
	}
	copier := previewCopier{root: root, dstRoot: target, detached: true,
		excluded: []string{config.ResolveSourceExisting(previewRoot)}, retainedDirs: retained, visited: map[string]bool{root: true}, outsideFiles: map[string]bool{}, nested: map[string]bool{}, files: copied.files, dirs: copied.dirs, sourceCopy: true, modes: copied.modes}
	if err := copier.copyDir(root, target); err != nil {
		return fmt.Errorf("copy source %s for preview: %w", dir, err)
	}
	return nil
}

// mirrorImportSourcePath gives the copy, at target, the nearest entry on
// the way to the source folder dir that exists: a folder with its mode,
// an empty file, or a link to nothing for a link to nothing, so the
// import in the copy stops where the real import stops. Nothing is made
// once the copy already holds the folder above.
func mirrorImportSourcePath(dir, target, previewRoot string, modes *previewModes) error {
	p, t := dir, target
	info, err := os.Lstat(p)
	for errors.Is(err, fs.ErrNotExist) || errors.Is(err, syscall.ENOTDIR) {
		parent := filepath.Dir(t)
		if parent == t || !filealias.IsBelow(previewRoot, parent) {
			return nil
		}
		if _, err := os.Lstat(parent); err == nil {
			// The copy holds that folder, without the mode that stops
			// the import creating dir in it.
			if info, err := os.Stat(filepath.Dir(p)); err == nil && info.IsDir() {
				modes.keepDir(parent, info.Mode().Perm())
			}
			return nil
		}
		p, t = filepath.Dir(p), parent
		info, err = os.Lstat(p)
	}
	if err != nil {
		return fmt.Errorf("%s: %w", dir, err)
	}
	if err := os.MkdirAll(filepath.Dir(t), 0o700); err != nil {
		return fmt.Errorf("create source preview: %w", err)
	}
	if info.Mode()&os.ModeSymlink != 0 || config.SourceDirectoryLink(info) {
		resolved, err := os.Stat(p)
		if err != nil {
			return os.Symlink(filepath.Join(previewRoot, "missing-source"), t)
		}
		info = resolved
	}
	if info.IsDir() {
		if err := os.Mkdir(t, 0o700); err != nil {
			return fmt.Errorf("create source preview: %w", err)
		}
		modes.keepDir(t, info.Mode().Perm())
		return nil
	}
	if err := os.WriteFile(t, nil, 0o600); err != nil {
		return fmt.Errorf("create source preview: %w", err)
	}
	modes.keepFile(t, info.Mode().Perm())
	return nil
}
