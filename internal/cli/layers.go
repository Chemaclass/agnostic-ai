package cli

import (
	"io"
	"os"
	"path/filepath"
	"slices"

	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/projectfs"
	"github.com/chemaclass/agnostic-ai/internal/spec"
)

const (
	layerNameProject     = "project"
	layerNameProjectUser = spec.LocalLayerName
	// layerNameUser and layerNameUserLocal are the layers of the user
	// home and of its local/ folder.
	layerNameUser      = "user"
	layerNameUserLocal = "user-local"

	// defaultProjectUser sits inside the source dir, the same shape as the
	// user `~/.agnostic-ai/local/`.
	defaultProjectUser = config.SourceBaseDir + "/local"
)

// defaultLayerSources is the fixed source layout used by the local
// layer. The project layer keeps its configurable
// `cfg.Sources` paths.
func defaultLayerSources() config.Sources {
	return config.Sources{
		Agents:       "agents",
		Skills:       "skills",
		Rules:        "rules",
		Hooks:        "hooks",
		MCPs:         "mcps",
		Commands:     "commands",
		Settings:     "settings",
		Reviews:      "reviews",
		Environments: "environments",
		Ignore:       "ignore",
	}
}

// resolveLayers returns the ordered list of layers to load, low- to
// high-precedence. Optional layers are skipped when their root does
// not exist.
func resolveLayers(projectRoot string, cfg *config.Config) ([]spec.Layer, error) {
	return resolveLayersWithBuiltins(projectRoot, cfg, nil, os.Stderr)
}

// warnings takes what the layers report as they resolve, such as a packs
// lock that does not parse.
func resolveLayersWithBuiltins(projectRoot string, cfg *config.Config, resolver *builtinLayerResolver, warnings io.Writer) ([]spec.Layer, error) {
	// Only sync --scope user writes the approvals hooks, into user-level files:
	// a committed project file must not hand them to a teammate.
	names := slices.DeleteFunc(slices.Clone(cfg.Builtins), func(name string) bool { return name == config.ApprovalsBuiltin })
	layers, err := resolver.resolve(names, projectRoot)
	if err != nil {
		return nil, err
	}
	layers = append(layers, resolvePacksLayers(projectRoot, warnings)...)
	layers = append(layers, resolveProjectLayer(projectRoot, cfg))
	if l, ok := resolveProjectUserLayer(projectRoot, warnings); ok {
		layers = append(layers, l)
	}
	return layers, nil
}

// resolveProjectLayer returns the always-present project layer using
// the configurable source paths from cfg.
func resolveProjectLayer(projectRoot string, cfg *config.Config) spec.Layer {
	return spec.Layer{
		Name:          layerNameProject,
		Root:          projectRoot,
		Sources:       cfg.Sources,
		IncludeRoot:   projectRoot,
		ReadRoot:      projectRoot,
		LinkedSources: true,
		RepoRoot:      projectRoot,
	}
}

// resolveProjectUserLayer returns the local layer when
// `<projectRoot>/.agnostic-ai/local` exists.
func resolveProjectUserLayer(projectRoot string, warnings io.Writer) (spec.Layer, bool) {
	layer := projectUserLayer(projectRoot)
	if !projectfs.DirExistsWarning(layer.Root, warnings) {
		return spec.Layer{}, false
	}
	return layer, true
}

// projectUserLayer reads links under the project layer's rule: a file
// Git tracks can sit in the ignored folder, so a cloned repository can
// hold a personal spec that links to the user's own files.
func projectUserLayer(projectRoot string) spec.Layer {
	return spec.Layer{
		Name:          layerNameProjectUser,
		Root:          filepath.Join(projectRoot, defaultProjectUser),
		Sources:       defaultLayerSources(),
		Extends:       true,
		IncludeRoot:   projectRoot,
		ReadRoot:      projectRoot,
		LinkedSources: true,
		RepoRoot:      projectRoot,
	}
}
