package approvals

import (
	"cmp"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"gopkg.in/yaml.v3"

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
// that sync in root loads: the folder sources.settings names, or
// .agnostic-ai/settings, and the local .agnostic-ai/local/settings. A
// root without a project config has none. A config or spec that does
// not read is an error, so the gate asks.
func ProjectProtected(root string) ([]spec.ProtectGroup, error) {
	base := filepath.Join(root, config.ConfigFileName)
	sources, err := readSources(base)
	if sources == nil && err == nil {
		base = filepath.Join(root, config.LegacyConfigFileName)
		sources, err = readSources(base)
	}
	if sources == nil || err != nil {
		return nil, err
	}
	settings, err := sourcePath(base, sources, "settings")
	if err != nil {
		return nil, err
	}
	local := filepath.Join(root, config.LocalOverrideFileName)
	localSources, err := readSources(local)
	if err != nil {
		return nil, err
	}
	localSettings, err := sourcePath(local, localSources, "settings")
	if err != nil {
		return nil, err
	}
	settings = cmp.Or(localSettings, settings, config.SourceBaseDir+"/settings")
	layers := []spec.Layer{
		{Name: "project", Root: root, Sources: config.Sources{Settings: settings}},
		{Name: "local", Root: filepath.Join(root, config.SourceBaseDir, "local"), Sources: config.Sources{Settings: "settings"}},
	}
	var groups []spec.ProtectGroup
	for _, layer := range layers {
		bundle, err := spec.LoadLayered([]spec.Layer{layer})
		if err != nil {
			return nil, err
		}
		found, err := spec.ProtectedPaths(bundle.Settings)
		if err != nil {
			return nil, err
		}
		groups = append(groups, found...)
	}
	return groups, nil
}
