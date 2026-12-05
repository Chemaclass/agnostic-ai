package cli

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/chemaclass/agnostic-ai/internal/config"
)

type importSourceCopy struct {
	original string
	shadow   string
	physical string
	project  bool
}

var importSourceCopies []importSourceCopy

func importSourcePath(root, source string) string {
	return importPreviewSourcePath(config.ResolveSourcePath(root, source))
}

func importPreviewSourcePath(path string) string {
	for _, copy := range importSourceCopies {
		if rel, ok := pathBelow(copy.original, path); ok {
			return filepath.Join(copy.shadow, rel)
		}
	}
	return path
}

func importProjectSourcePath(root, path string) (string, string, bool) {
	base, err := filepath.Abs(root)
	if err != nil {
		return "", "", false
	}
	physical := resolveImportSourceExisting(base)
	shadow := physical
	for _, copy := range importSourceCopies {
		if copy.project {
			physical, shadow = copy.physical, copy.shadow
			break
		}
	}
	rel, inside := pathBelow(physical, resolveImportSourceExisting(path))
	if !inside || config.UnsafeProjectPath(rel) {
		return "", "", false
	}
	shadow = resolveImportSourceExisting(shadow)
	return filepath.Join(shadow, rel), shadow, true
}

func importOriginalSourcePath(path string) string {
	if !filepath.IsAbs(path) {
		return path
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		return path
	}
	for _, copy := range importSourceCopies {
		if rel, ok := pathBelow(copy.shadow, abs); ok {
			return filepath.Join(copy.original, rel)
		}
	}
	return path
}

// importProjectFilesRoot locates project files omitted from an import preview.
func importProjectFilesRoot(root string) string {
	if len(importSourceCopies) == 0 {
		return root
	}
	abs, err := filepath.Abs(root)
	if err != nil {
		return root
	}
	return importOriginalSourcePath(abs)
}

// absoluteImportSourceDirs lists the absolute source directories of cfg
// once each, a parent before the directories inside it.
func absoluteImportSourceDirs(cfg *config.Config) []string {
	var dirs []string
	for _, dir := range sourceDirsByKind(cfg.Sources) {
		if filepath.IsAbs(dir) {
			dirs = append(dirs, filepath.Clean(dir))
		}
	}
	slices.SortFunc(dirs, func(a, b string) int {
		ap, bp := resolveImportSourceExisting(a), resolveImportSourceExisting(b)
		if len(ap) != len(bp) {
			return len(ap) - len(bp)
		}
		if ap != bp {
			return strings.Compare(ap, bp)
		}
		return strings.Compare(a, b)
	})
	return slices.Compact(dirs)
}

// outsideRelativeImportSourceDirs lists the relative source directories
// of cfg that lead out of the project at physical, joined onto it once
// each: the system resolves a leading ".." from the physical folder.
func outsideRelativeImportSourceDirs(cfg *config.Config, physical string) []string {
	var dirs []string
	for _, source := range sourceDirsByKind(cfg.Sources) {
		if source == "" || filepath.IsAbs(source) {
			continue
		}
		dir := filepath.Join(physical, source)
		if _, inside := pathBelow(physical, dir); !inside {
			dirs = append(dirs, dir)
		}
	}
	slices.Sort(dirs)
	return slices.Compact(dirs)
}

// coveredImportSourceTarget returns where dir already sits in an earlier
// copy: inside the copy of a parent directory, or behind a new alias when
// another path to the same directory was copied. It returns "" when no copy
// covers dir.
func coveredImportSourceTarget(copies []importSourceCopy, dir, physical, previewRoot string) (string, error) {
	for _, copy := range copies {
		if rel, nested := pathBelow(copy.original, dir); nested {
			return filepath.Join(copy.shadow, rel), nil
		}
		if rel, alias := pathBelow(copy.physical, physical); alias {
			return newImportSourceAlias(previewRoot, filepath.Join(copy.shadow, rel))
		}
	}
	return "", nil
}

func copyImportAbsoluteSources(project, shadow, previewRoot string, copied previewCopy) ([]importSourceCopy, error) {
	if copied.files == nil {
		copied.files = map[previewFileKey][]previewCopiedFile{}
	}
	if copied.dirs == nil {
		copied.dirs = previewDirectoryCopies{resolveImportSourceExisting(project): shadow}
	}
	cfg, err := config.Load(shadow)
	if err != nil {
		return nil, nil
	} // The importer reports config errors.
	dirs := absoluteImportSourceDirs(cfg)
	projectPhysical := resolveImportSourceExisting(project)
	var copies []importSourceCopy
	for _, dir := range dirs {
		physical := resolveImportSourceExisting(dir)
		target, err := coveredImportSourceTarget(copies, dir, physical, previewRoot)
		if err != nil {
			return nil, err
		}
		if target == "" {
			if reused, ok := copied.dirs.shadow(physical); ok {
				_, exists := copied.dirs[physical]
				if _, statErr := os.Stat(physical); exists || errors.Is(statErr, fs.ErrNotExist) {
					if rel, inside := pathBelow(projectPhysical, physical); inside && reused == filepath.Join(shadow, rel) {
						target = reused
					} else {
						target, err = newImportSourceAlias(previewRoot, reused)
						if err != nil {
							return nil, previewAliasError(err, reused, dir)
						}
					}
				}
			}

			copyAncestor := false
			if target == "" {
				if rel, ancestor := pathBelow(physical, projectPhysical); ancestor {
					target = shadow
					for p := rel; p != "."; p = filepath.Dir(p) {
						target = filepath.Dir(target)
					}
					copyAncestor = true
				}
			}
			if target == "" || copyAncestor {
				if target == "" {
					target, err = os.MkdirTemp(previewRoot, "source-")
				}
				if err != nil {
					return nil, fmt.Errorf("create source preview: %w", err)
				}
				root, resolveErr := resolveImportSource(dir)
				if resolveErr != nil && !errors.Is(resolveErr, fs.ErrNotExist) {
					return nil, fmt.Errorf("%s: %w", dir, resolveErr)
				}
				if resolveErr != nil {
					if info, err := os.Lstat(dir); err == nil && (info.Mode()&os.ModeSymlink != 0 || importSourceDirectoryLink(info)) {
						return nil, fmt.Errorf("%s: %w", dir, resolveErr)
					}
				}
				if resolveErr == nil {
					var retained []string
					if copyAncestor {
						retained = []string{projectPhysical}
					}
					copier := previewCopier{root: root, dstRoot: target, detached: true,
						excluded: []string{resolveImportSourceExisting(previewRoot)}, retainedDirs: retained, visited: map[string]bool{root: true}, outsideFiles: map[string]bool{}, nested: map[string]bool{}, files: copied.files, dirs: copied.dirs, sourceCopy: true, modes: copied.modes}
					if err := copier.copyDir(root, target); err != nil {
						return nil, fmt.Errorf("copy source %s for preview: %w", dir, err)
					}
				}
			}
		}
		copies = append(copies, importSourceCopy{original: dir, shadow: target, physical: physical})
	}
	for _, dir := range outsideRelativeImportSourceDirs(cfg, projectPhysical) {
		rel, err := filepath.Rel(projectPhysical, dir)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", dir, err)
		}
		target := filepath.Join(shadow, rel)
		if _, inside := pathBelow(previewRoot, target); !inside {
			continue
		}
		copies = append(copies, importSourceCopy{original: dir, shadow: target, physical: resolveImportSourceExisting(dir)})
		if _, err := os.Lstat(target); err == nil {
			continue
		}
		root, resolveErr := resolveImportSource(dir)
		if errors.Is(resolveErr, fs.ErrNotExist) {
			continue
		}
		if resolveErr != nil {
			return nil, fmt.Errorf("%s: %w", dir, resolveErr)
		}
		if err := os.MkdirAll(target, 0o700); err != nil {
			return nil, fmt.Errorf("create source preview: %w", err)
		}
		copier := previewCopier{root: root, dstRoot: target, detached: true,
			excluded: []string{resolveImportSourceExisting(previewRoot)}, visited: map[string]bool{root: true}, outsideFiles: map[string]bool{}, nested: map[string]bool{}, files: copied.files, dirs: copied.dirs, sourceCopy: true, modes: copied.modes}
		if err := copier.copyDir(root, target); err != nil {
			return nil, fmt.Errorf("copy source %s for preview: %w", dir, err)
		}
	}
	// A nested source directory must match before its parent.
	slices.SortFunc(copies, func(a, b importSourceCopy) int { return len(b.original) - len(a.original) })
	return copies, nil
}

func importSourceRelativePath(root, source string) string {
	base, err := filepath.Abs(root)
	if err != nil {
		return ""
	}
	path, err := filepath.Abs(importSourcePath(root, source))
	if err != nil {
		return ""
	}
	if rel, inside := pathBelow(base, path); inside {
		return filepath.ToSlash(rel)
	}
	if rel, inside := pathBelow(resolveImportSourceExisting(base), resolveImportSourceExisting(path)); inside {
		return filepath.ToSlash(rel)
	}
	return ""
}

func importPreviewProjectPath(project, previewRoot string) string {
	cfg, err := config.Load(project)
	if err != nil {
		return filepath.Join(previewRoot, filepath.Base(project))
	}
	physical := resolveImportSourceExisting(project)
	ancestor := physical
	for _, source := range sourceDirsByKind(cfg.Sources) {
		if !filepath.IsAbs(source) {
			continue
		}
		dir := resolveImportSourceExisting(source)
		if _, inside := pathBelow(dir, physical); inside && len(dir) < len(ancestor) {
			ancestor = dir
		}
	}
	// A relative source outside the project is copied where its relative
	// path leads from the copy, so the copy sits below the folder holding
	// both.
	for _, dir := range outsideRelativeImportSourceDirs(cfg, physical) {
		holder := ancestor
		for {
			if _, inside := pathBelow(holder, dir); inside || filepath.Dir(holder) == holder {
				break
			}
			holder = filepath.Dir(holder)
		}
		if len(holder) < len(ancestor) {
			ancestor = holder
		}
	}
	if ancestor == physical {
		return filepath.Join(previewRoot, filepath.Base(project))
	}
	rel, _ := filepath.Rel(ancestor, physical)
	return filepath.Join(previewRoot, "source-root", rel)
}

func importMappedSources(root string, sources config.Sources) config.Sources {
	mapped := func(source string) string {
		if source == "" {
			return ""
		}
		return resolveImportSourceExisting(importSourcePath(root, source))
	}
	return config.Sources{
		Agents: mapped(sources.Agents), Skills: mapped(sources.Skills), Rules: mapped(sources.Rules),
		Hooks: mapped(sources.Hooks), MCPs: mapped(sources.MCPs), Commands: mapped(sources.Commands),
		Settings: mapped(sources.Settings), Reviews: mapped(sources.Reviews),
		Environments: mapped(sources.Environments), Ignore: mapped(sources.Ignore),
	}
}

// previewAliasError names the project's folder where the copy could not
// create a missing source folder, in the words the importer uses when
// the real run cannot create it.
func previewAliasError(err error, shadow, original string) error {
	var pathErr *fs.PathError
	if !errors.As(err, &pathErr) || pathErr.Op != "mkdir" {
		return err
	}
	// MkdirAll fails at the first folder it cannot create, which can be
	// an ancestor of shadow, so shadow and original are walked up together.
	cause := &fs.PathError{Op: pathErr.Op, Path: pathErr.Path, Err: pathErr.Err}
	for s, o := shadow, original; ; s, o = filepath.Dir(s), filepath.Dir(o) {
		path := cause.Path
		if resolved := resolveImportSourceExisting(s); resolved != s {
			path = replacePathPrefix(path, resolved, o)
		}
		if path = replacePathPrefix(path, s, o); path != cause.Path {
			cause.Path = path
			break
		}
		if filepath.Dir(s) == s || filepath.Dir(o) == o {
			break
		}
	}
	return previewPathError{err: err, msg: fmt.Sprintf("mkdir %s: %v", original, cause)}
}
