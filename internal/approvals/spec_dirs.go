package approvals

import (
	"cmp"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"go.yaml.in/yaml/v3"

	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/spec"
)

// RuleProjectConfig names the ask when a project config file, whose
// sources.* settings may move spec folders, does not read.
const RuleProjectConfig = "project-config"

// specSourceKeys are the sources.* settings whose specs sync turns into
// agents, hooks, MCP servers or tool settings that run without a prompt.
var specSourceKeys = []string{"agents", "hooks", "mcps", "settings"}

// defaultSpecDirs are the spec folders, under a project config's own
// folder, whose specs sync turns into agents, hooks, servers or settings.
var defaultSpecDirs = []string{"agents", "hooks", "mcps", "settings", "overlays", "scripts", "packs"}

// SpecSources returns the absolute folders that the project config
// files in dir, base and local alike, keep agent, hook, MCP or settings
// specs in: the default folders under dir/.agnostic-ai when any config
// file is there, and each folder sources.* moves them to. It is the
// SpecSources a hook passes in a Policy. A file that exists but does not
// parse, a source that is not text, or one that names dir itself or a
// folder above it is an error, so the gate asks.
func SpecSources(dir string) ([]string, error) {
	var dirs []string
	for _, name := range []string{config.ConfigFileName, config.LegacyConfigFileName, config.LocalOverrideFileName} {
		path := filepath.Join(dir, name)
		found, err := specSources(path)
		if err != nil {
			return nil, err
		}
		if found != nil && len(dirs) == 0 {
			for _, sub := range defaultSpecDirs {
				dirs = append(dirs, filepath.Join(dir, config.SourceBaseDir, sub), filepath.Join(dir, config.SourceBaseDir, "local", sub))
			}
		}
		for _, source := range found {
			if !filepath.IsAbs(source) {
				source = filepath.Join(dir, source)
			}
			source = filepath.Clean(source)
			if under(dir, source) {
				return nil, fmt.Errorf("%s: a spec source names %s or a folder above it", path, dir)
			}
			dirs = append(dirs, source)
		}
	}
	return dirs, nil
}

// specSources returns the sources.* folders path names. found is nil
// when path does not exist and empty, not nil, when it names none.
func specSources(path string) ([]string, error) {
	sources, err := readSources(path)
	if sources == nil || err != nil {
		return nil, err
	}
	out := []string{}
	for _, key := range specSourceKeys {
		text, err := sourcePath(path, sources, key)
		if err != nil {
			return nil, err
		}
		if text != "" {
			out = append(out, text)
		}
	}
	return out, nil
}

// readSources returns the sources block of the config file at path:
// nil when the file does not exist, empty when it sets none.
func readSources(path string) (map[string]any, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", path, err)
	}
	var file struct {
		Sources map[string]any `yaml:"sources"`
	}
	if err := yaml.Unmarshal(data, &file); err != nil {
		return nil, fmt.Errorf("parse %s: %w", path, err)
	}
	if file.Sources == nil {
		return map[string]any{}, nil
	}
	return file.Sources, nil
}

func sourcePath(path string, sources map[string]any, key string) (string, error) {
	value, set := sources[key]
	if !set || value == nil {
		return "", nil
	}
	text, ok := value.(string)
	if !ok {
		return "", fmt.Errorf("%s: sources.%s is not a path", path, key)
	}
	return text, nil
}

// ProjectProtected reads the protected blocks of the settings specs
// that sync in root loads, merged as sync merges them: each pack folder
// in packs, then the folder sources.settings names or
// .agnostic-ai/settings, then .agnostic-ai/local/settings. A root
// without a project config has none. A config or spec that does not
// read is an error, so the gate asks.
func ProjectProtected(root string, packs []string) ([]spec.ProtectGroup, error) {
	settings, found, err := settingsSource(root)
	if !found || err != nil {
		return nil, err
	}
	var layers []spec.Layer
	// Each layer reads links under the rule sync loads it by, so a spec
	// sync refuses is an error here as well.
	for _, pack := range packs {
		layers = append(layers, spec.Layer{Name: "pack", Root: pack, Sources: config.Sources{Settings: "settings"}, ReadRoot: pack})
	}
	layers = append(layers,
		spec.Layer{Name: "project", Root: root, Sources: config.Sources{Settings: settings}, ReadRoot: root, LinkedSources: true},
		spec.Layer{Name: "local", Root: filepath.Join(root, config.SourceBaseDir, "local"), Sources: config.Sources{Settings: "settings"}, Extends: true, ReadRoot: root, LinkedSources: true},
	)
	bundle, err := spec.LoadLayered(layers)
	if err != nil {
		return nil, err
	}
	return spec.ProtectedPaths(bundle.Settings)
}

// settingsSource is sources.settings of the config in root, with the
// local file merged over the base file as config.Load merges them: a
// local key replaces the base one, an empty local sources mapping
// replaces them all, and an empty value means the default folder.
// found is false when root holds no base config.
func settingsSource(root string) (string, bool, error) {
	base := filepath.Join(root, config.ConfigFileName)
	sources, found, err := readSourcesNode(base)
	if !found && err == nil {
		base = filepath.Join(root, config.LegacyConfigFileName)
		sources, found, err = readSourcesNode(base)
	}
	if !found || err != nil {
		return "", found, err
	}
	merged, ok := sources.(map[string]any)
	if !ok && sources != nil {
		return "", true, fmt.Errorf("%s: sources is not a mapping", base)
	}
	path := base
	local := filepath.Join(root, config.LocalOverrideFileName)
	localSources, localFound, err := readSourcesNode(local)
	if err != nil {
		return "", true, err
	}
	if localFound && localSources != nil {
		override, ok := localSources.(map[string]any)
		if !ok {
			return "", true, fmt.Errorf("%s: sources is not a mapping", local)
		}
		if len(override) == 0 {
			merged = override
		}
		if _, set := override["settings"]; set {
			merged, path = override, local
		}
	}
	text, err := sourcePath(path, merged, "settings")
	if err != nil {
		return "", true, err
	}
	return cmp.Or(text, config.SourceBaseDir+"/settings"), true, nil
}

// readSourcesNode returns the sources value of the config file at path,
// as written. found is false when the file does not exist; a file
// without sources is found with a nil value.
func readSourcesNode(path string) (any, bool, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, fmt.Errorf("read %s: %w", path, err)
	}
	var file map[string]any
	if err := yaml.Unmarshal(data, &file); err != nil {
		return nil, false, fmt.Errorf("parse %s: %w", path, err)
	}
	return file["sources"], true, nil
}
