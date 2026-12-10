package cli

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/errs"
	"github.com/chemaclass/agnostic-ai/internal/filealias"
	"github.com/chemaclass/agnostic-ai/internal/gitquery"
	"github.com/chemaclass/agnostic-ai/internal/projectfs"
	"github.com/chemaclass/agnostic-ai/internal/spec"
)

// newPlace is where new writes a spec at one scope.
type newPlace struct {
	scope string
	path  string
	root  string
	// override is a local spec that edits a shared one of the same kind
	// and name. It starts with the name only, since local fields merge
	// into the shared ones.
	override bool
	// cfg is the project config; nil at user scope.
	cfg *config.Config
}

// resolveNewPlace returns the file new creates for kind and name at
// scope. A project or local spec needs a project; a user spec goes to
// the home sync --scope user reads, from any directory.
func resolveNewPlace(scope, kind, name string, requirements requirementOptions, out runOutput) (newPlace, error) {
	if scope == specScopeUser {
		source, err := userSourceRoot(os.Getenv)
		if err != nil {
			return newPlace{}, err
		}
		path, err := newSpecPathIn(source, userSources, kind, name)
		if err != nil {
			return newPlace{}, err
		}
		if path == "" {
			return newPlace{}, errs.Coded(errs.CodeFlagConflict, "--scope %s has no %s specs; it takes: %s", specScopeUser, kind, strings.Join(userScopeKinds(), ", "))
		}
		return newPlace{scope: scope, path: path, root: source}, nil
	}
	if err := refuseUserSource(".", userHomeNewRemedy); err != nil {
		return newPlace{}, err
	}
	if scope != specScopeLocal {
		cfg, err := config.Load(".")
		if err != nil {
			return newPlace{}, err
		}
		path, err := newSpecPath(cfg, kind, name)
		if err != nil {
			return newPlace{}, err
		}
		root, err := newProjectWriteRoot(path)
		if err != nil {
			return newPlace{}, err
		}
		return newPlace{scope: scope, path: path, root: root, cfg: cfg}, nil
	}
	// A local spec merges into a lower one by kind and name, wherever
	// that file sits, so the loaded specs decide what this one changes.
	// A pack that is listed but missing hides its specs, and a full
	// scaffold over one of their names would replace it once installed.
	if err := stopOnMissingPacks("."); err != nil {
		return newPlace{}, err
	}
	cfg, bundle, err := loadProjectWithRequirements(".", requirements, out)
	if err != nil {
		return newPlace{}, fmt.Errorf("new --scope %s reads the project's specs to tell a new one from a change to a shared one: %w", specScopeLocal, err)
	}
	layers, err := resolveLayers(".", cfg)
	if err != nil {
		return newPlace{}, err
	}
	path, err := newSpecPathIn(defaultProjectUser, defaultLayerSources(), kind, name)
	if err != nil {
		return newPlace{}, err
	}
	place := newPlace{scope: scope, path: path, root: ".", cfg: cfg}
	for _, e := range bundle.All() {
		if string(e.Kind) != kind || e.Name != name {
			continue
		}
		if e.Layer == layerNameProjectUser {
			return newPlace{}, fmt.Errorf("%s already exists", filepath.ToSlash(e.Path))
		}
		place.override = true
		place.path = localPathOver(layers, kind, path, e)
	}
	return place, nil
}

// Select the root from the configured spelling before following any source links.
func newProjectWriteRoot(path string) (string, error) {
	if !filepath.IsAbs(path) {
		return ".", nil
	}
	project, err := filepath.Abs(".")
	if err != nil {
		return "", fmt.Errorf("%s: %w", path, err)
	}
	if _, inside := filealias.PathBelow(project, path); inside {
		return ".", nil
	}
	if _, inside := filealias.PathBelow(filealias.ResolveSymlinks(project), path); inside {
		return ".", nil
	}
	return filepath.Dir(path), nil
}

func (p newPlace) checkedPath() (string, error) {
	root, err := filepath.Abs(p.root)
	if err != nil {
		return "", fmt.Errorf("%s: %w", p.root, err)
	}
	path, err := filepath.Abs(p.path)
	if err != nil {
		return "", fmt.Errorf("%s: %w", p.path, err)
	}
	realRoot := filealias.ResolveSymlinks(root)
	rel, inside := filealias.PathBelow(root, path)
	if !inside {
		rel, inside = filealias.PathBelow(realRoot, path)
	}
	if !inside || config.UnsafeProjectPath(rel) {
		return "", projectfs.Refuse("refusing to write %s: use a path inside %s and outside Git folders", p.path, p.root)
	}
	if err := projectfs.CheckProjectLinks(root, filepath.Join(root, rel), "write", true); err != nil {
		return "", err
	}
	if _, err := os.Lstat(path); err == nil {
		return "", fmt.Errorf("%s already exists", p.path)
	} else if !errors.Is(err, os.ErrNotExist) {
		return "", fmt.Errorf("%s: %w", p.path, err)
	}
	// Root refuses absolute symlinks, even those pointing inside it.
	parent, inside := filealias.PathBelow(realRoot, filealias.ResolveSymlinks(filepath.Dir(path)))
	if !inside || config.UnsafeProjectPath(parent) {
		return "", projectfs.Refuse("refusing to write %s: use a path inside %s and outside Git folders", p.path, p.root)
	}
	return filepath.Join(parent, filepath.Base(path)), nil
}

func (p newPlace) writeTemplate(rel, body string) error {
	if p.root != "." {
		if err := os.MkdirAll(p.root, 0o755); err != nil {
			return fmt.Errorf("mkdir %s: %w", p.root, err)
		}
	}
	root, err := os.OpenRoot(p.root)
	if err != nil {
		return fmt.Errorf("%s: %w", p.root, err)
	}
	defer func() { _ = root.Close() }()
	if err := root.MkdirAll(filepath.Dir(rel), 0o755); err != nil {
		return fmt.Errorf("mkdir %s: %w", filepath.Dir(p.path), err)
	}
	file, err := root.OpenFile(rel, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		return fmt.Errorf("write %s: %w", p.path, err)
	}
	_, writeErr := file.WriteString(body)
	if err := errors.Join(writeErr, file.Close()); err != nil {
		return fmt.Errorf("write %s: %w", p.path, err)
	}
	return nil
}

// localPathOver is where the local spec that changes base goes: the
// same place under the local folder as base has under its own layer, so
// a rule in a subfolder keeps its directory and a skill kept as a folder
// stays one, for a pack as for the project. flat is the path for a spec
// whose layer has no folder here, such as a built-in.
func localPathOver(layers []spec.Layer, kind, flat string, base spec.Entry) string {
	local, err := sourceDirForKind(&config.Config{Sources: defaultLayerSources()}, kind)
	if err != nil {
		return flat
	}
	name := base.Layer
	if name == "" {
		name = layerNameProject
	}
	for _, layer := range layers {
		if layer.Name != name {
			continue
		}
		dir, err := sourceDirForKind(&config.Config{Sources: layer.Sources}, kind)
		if err != nil || dir == "" {
			continue
		}
		if !filepath.IsAbs(dir) {
			dir = filepath.Join(layer.Root, dir)
		}
		if rel, err := filepath.Rel(dir, base.Path); err == nil && filepath.IsLocal(rel) {
			return filepath.Join(defaultProjectUser, local, rel)
		}
	}
	if filepath.Base(base.Path) == "SKILL.md" {
		return filepath.Join(strings.TrimSuffix(flat, filepath.Ext(flat)), "SKILL.md")
	}
	return flat
}

// newSpecPathIn is the file for kind and name under root, laid out as
// sources. It returns "" when sources has no folder for the kind.
func newSpecPathIn(root string, sources config.Sources, kind, name string) (string, error) {
	rel, err := newSpecPath(&config.Config{Sources: sources}, kind, name)
	if err != nil {
		return "", err
	}
	if filepath.Dir(rel) == "." {
		return "", nil
	}
	return filepath.Join(root, rel), nil
}

// userScopeKinds lists the kinds sync --scope user loads, in the order
// new names them.
func userScopeKinds() []string {
	var kinds []string
	for _, kind := range newSpecKinds {
		if path, err := newSpecPathIn("", userSources, kind, "x"); err == nil && path != "" {
			kinds = append(kinds, kind)
		}
	}
	return kinds
}

// newOverrideTemplate is a local spec that changes a shared one: the
// name, and room for the fields to change.
func newOverrideTemplate(path, name string) string {
	const hint = "# Local override: write only the fields you change. The shared spec keeps the rest."
	if filepath.Ext(path) == ".md" {
		return fmt.Sprintf("---\n%s\nname: %s\n---\n", hint, name)
	}
	return fmt.Sprintf("%s\nname: %s\n", hint, name)
}

// localIgnoreWarning says when Git would commit one of the personal
// paths, or returns "" when each is ignored or dir is not in a
// repository. It checks only the paths given.
func localIgnoreWarning(dir string, paths ...string) string {
	if _, err := gitquery.Toplevel(dir); err != nil {
		return ""
	}
	var open []string
	for _, path := range paths {
		if !gitquery.Ignored(dir, path) {
			open = append(open, path)
		}
	}
	if len(open) == 0 {
		return ""
	}
	names := strings.Join(open, " and ")
	return fmt.Sprintf("Git would commit %s. Add %s to .gitignore, or run `git rm -r --cached %s` if Git already tracks it", names, names, strings.Join(open, " "))
}

// personalPaths lists the personal files the project at dir holds: its
// local specs folder and its local config.
func personalPaths(dir string) []string {
	var found []string
	for path, shown := range map[string]string{defaultProjectUser: defaultProjectUser + "/", config.LocalOverrideFileName: config.LocalOverrideFileName} {
		if _, err := os.Stat(filepath.Join(dir, path)); err == nil {
			found = append(found, shown)
		}
	}
	slices.Sort(found)
	return found
}
