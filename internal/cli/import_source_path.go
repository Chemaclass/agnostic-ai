package cli

import (
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"go.yaml.in/yaml/v3"

	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/filealias"
	"github.com/chemaclass/agnostic-ai/internal/projectfs"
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
	// The preview folder can sit inside a source folder, as when TMPDIR
	// does, and a path in a copy names the copy already.
	if slices.ContainsFunc(importSourceCopies, func(c importSourceCopy) bool { return isBelow(c.shadow, path) }) {
		return path
	}
	for _, copy := range importSourceCopies {
		if rel, ok := filealias.PathBelow(copy.original, path); ok {
			return filepath.Join(copy.shadow, rel)
		}
	}
	return path
}

func importProjectSourcePath(root, path string) (string, string, bool) {
	return importer{}.importProjectSourcePath(root, path)
}

func (im importer) importProjectSourcePath(root, path string) (string, string, bool) {
	// A config loaded in a preview copy already names the copy.
	if original, ok := im.files.PreviewPath(path); ok {
		path = original
	}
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
	rel, inside := filealias.PathBelow(physical, resolveImportSourceExisting(path))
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
		if rel, ok := filealias.PathBelow(copy.shadow, abs); ok {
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
// of cfg that lead out of the project, once each, joined onto base: the
// folder the import takes their ".." from, as physicalJoin does.
func outsideRelativeImportSourceDirs(cfg *config.Config, project string) (base string, dirs []string) {
	base = leavingPathBase(project)
	for _, source := range sourceDirsByKind(cfg.Sources) {
		if source == "" || filepath.IsAbs(source) {
			continue
		}
		if dir := filepath.Join(base, source); !isBelow(base, dir) {
			dirs = append(dirs, dir)
		}
	}
	slices.Sort(dirs)
	return base, slices.Compact(dirs)
}

// coveredImportSourceTarget returns where dir already sits in an earlier
// copy: inside the copy of a parent directory, or behind a new alias when
// another path to the same directory was copied. It returns "" when no copy
// covers dir.
func coveredImportSourceTarget(copies []importSourceCopy, dir, physical, previewRoot string) (string, error) {
	for _, copy := range copies {
		if rel, nested := filealias.PathBelow(copy.original, dir); nested {
			return filepath.Join(copy.shadow, rel), nil
		}
		if rel, alias := filealias.PathBelow(copy.physical, physical); alias {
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
	projectPhysical := resolveImportSourceExisting(project)
	// A relative source outside the project must sit where its relative
	// path leads from the copy, so it is copied first, and an absolute
	// source naming the same folder reuses that copy.
	type sourceDir struct{ dir, fixed string }
	var dirs []sourceDir
	base, outside := outsideRelativeImportSourceDirs(cfg, project)
	for _, dir := range outside {
		rel, err := filepath.Rel(base, dir)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", dir, err)
		}
		if target := filepath.Join(shadow, rel); isBelow(previewRoot, target) {
			dirs = append(dirs, sourceDir{dir: dir, fixed: target})
		}
	}
	for _, dir := range absoluteImportSourceDirs(cfg) {
		dirs = append(dirs, sourceDir{dir: dir})
	}
	var copies []importSourceCopy
	for _, source := range dirs {
		dir := source.dir
		physical := resolveImportSourceExisting(dir)
		target, err := source.fixed, error(nil)
		if target == "" {
			target, err = coveredImportSourceTarget(copies, dir, physical, previewRoot)
			if err != nil {
				return nil, err
			}
		}
		if source.fixed != "" {
			// An earlier copy may already hold it there.
			held := slices.ContainsFunc(copies, func(c importSourceCopy) bool {
				rel, inside := filealias.PathBelow(c.original, dir)
				return inside && filepath.Join(c.shadow, rel) == target
			})
			_, statErr := os.Lstat(target)
			if !held && (statErr != nil || isBelow(target, shadow)) {
				if err := copyImportSourceDir(dir, target, previewRoot, retainedImportCopies(copies, target, shadow, projectPhysical), true, copied); err != nil {
					return nil, err
				}
			}
		} else if target == "" {
			if reused, ok := copied.dirs.shadow(physical); ok {
				_, exists := copied.dirs[physical]
				if _, statErr := os.Stat(physical); exists || errors.Is(statErr, fs.ErrNotExist) {
					if rel, inside := filealias.PathBelow(projectPhysical, physical); inside && reused == filepath.Join(shadow, rel) {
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
				if rel, ancestor := filealias.PathBelow(physical, projectPhysical); ancestor {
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
				var retained []string
				if copyAncestor {
					retained = retainedImportCopies(copies, target, shadow, projectPhysical)
				}
				if err := copyImportSourceDir(dir, target, previewRoot, retained, false, copied); err != nil {
					return nil, err
				}
			}
		}
		copies = append(copies, importSourceCopy{original: dir, shadow: target, physical: physical})
	}
	// A nested source directory must match before its parent.
	slices.SortFunc(copies, func(a, b importSourceCopy) int { return len(b.original) - len(a.original) })
	return copies, nil
}

// importPreviewProjectFile names the project file at path, relative to
// the project or absolute. A relative path leading out of the project
// takes its ".." where the import does.
func importPreviewProjectFile(project, path string) string {
	if filepath.IsAbs(path) || filepath.IsLocal(path) {
		return config.ResolveSourcePath(project, path)
	}
	return physicalJoin(project, path)
}

// importSourceCopyPath returns where a source copy holds path, matched
// by its spelling or its physical path, or "" when none does.
func importSourceCopyPath(path string) string {
	physical := resolveImportSourceExisting(path)
	for _, c := range importSourceCopies {
		if c.project {
			continue
		}
		if rel, inside := filealias.PathBelow(c.original, path); inside {
			return filepath.Join(c.shadow, rel)
		}
		if rel, inside := filealias.PathBelow(c.physical, physical); inside {
			return filepath.Join(c.shadow, rel)
		}
	}
	return ""
}

// retainedImportCopies lists the folders an ancestor copy at target
// keeps as they are: the project's, when target holds its copy, and each
// one an earlier source copy already filled below target.
func retainedImportCopies(copies []importSourceCopy, target, shadow, projectPhysical string) []string {
	var retained []string
	if isBelow(target, shadow) {
		retained = append(retained, projectPhysical)
	}
	for _, c := range copies {
		if isBelow(target, c.shadow) {
			retained = append(retained, c.physical)
		}
	}
	return retained
}

func isBelow(base, path string) bool {
	_, inside := filealias.PathBelow(base, path)
	return inside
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
	if rel, inside := filealias.PathBelow(base, path); inside {
		return filepath.ToSlash(rel)
	}
	if rel, inside := filealias.PathBelow(resolveImportSourceExisting(base), resolveImportSourceExisting(path)); inside {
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
		if _, inside := filealias.PathBelow(dir, physical); inside && len(dir) < len(ancestor) {
			ancestor = dir
		}
	}
	// A relative source is copied where its relative path leads from the
	// copy, so the copy sits as many folders deep as that path climbs from
	// where the import takes its "..", below folders of the same names: a
	// source that climbs back into the project then reaches the copy.
	base := leavingPathBase(project)
	holder := base
	for _, source := range sourceDirsByKind(cfg.Sources) {
		if source == "" || filepath.IsAbs(source) {
			continue
		}
		up := base
		for range leadingClimbs(source) {
			up = filepath.Dir(up)
		}
		if len(up) < len(holder) {
			holder = up
		}
	}
	if holder != base && ancestor == physical {
		rel, _ := filepath.Rel(holder, base)
		return filepath.Join(previewRoot, "source-root", rel)
	}
	climbed := physical
	for p := base; p != holder && filepath.Dir(climbed) != climbed; p = filepath.Dir(p) {
		climbed = filepath.Dir(climbed)
	}
	if len(climbed) < len(ancestor) {
		ancestor = climbed
	}
	if ancestor == physical {
		return filepath.Join(previewRoot, filepath.Base(project))
	}
	rel, _ := filepath.Rel(ancestor, physical)
	return filepath.Join(previewRoot, "source-root", rel)
}

// leadingClimbs counts the ".." a relative path starts with once clean.
func leadingClimbs(path string) int {
	n := 0
	for rest := filepath.Clean(path); !filealias.RelativePathBelow(rest); rest = strings.TrimPrefix(rest[2:], string(filepath.Separator)) {
		n++
	}
	return n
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

// checkImportSourceFolders refuses, before an import, its preview or use
// changes anything, a source folder of the project at root that leads
// outside its Git repository and that the user-level config does not
// allow: a cloned repository could name the user's own folder there and
// have import write its specs into it, or a preview report what the
// folder holds. Without a config there is nothing to check; a config
// that does not load is left to the command, which reports it.
func checkImportSourceFolders(root string) error {
	if _, _, err := config.ResolveConfigPath(root); err != nil {
		return nil
	}
	cfg, err := config.Load(root)
	if err != nil {
		return nil
	}
	return checkSourceFolders(root, cfg.Sources)
}

func checkSourceFolders(root string, sources config.Sources) error {
	dirs := sourceDirsByKind(sources)
	for _, kind := range slices.Sorted(maps.Keys(dirs)) {
		if dirs[kind] == "" {
			continue
		}
		if err := projectfs.CheckWriteInsideRepository(root, config.ResolveSourcePath(root, dirs[kind])); err != nil {
			return err
		}
	}
	return nil
}

// checkLocalSourceFolders is checkImportSourceFolders for a project that
// has only agnostic-ai.local.yaml, as init --from meets before it
// scaffolds: the sources that file sets are the ones the import uses.
func checkLocalSourceFolders(root string) error {
	path := filepath.Join(root, config.LocalOverrideFileName)
	if _, err := os.Lstat(path); err != nil {
		return nil
	}
	data, err := config.ReadConfigFile(root, path)
	if err != nil {
		return nil // the scaffold's config load reports it
	}
	var local struct {
		Sources config.Sources `yaml:"sources"`
	}
	if yaml.Unmarshal(data, &local) != nil {
		return nil
	}
	return checkSourceFolders(root, local.Sources)
}
