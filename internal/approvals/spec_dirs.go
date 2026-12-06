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
		layers = append(layers, spec.Layer{Name: "pack", Root: pack, Sources: config.Sources{Settings: "settings"}, ReadRoot: pack, RepoRoot: root})
	}
	layers = append(layers,
		spec.Layer{Name: "project", Root: root, Sources: config.Sources{Settings: settings}, ReadRoot: root, LinkedSources: true, RepoRoot: root},
		spec.Layer{Name: "local", Root: filepath.Join(root, config.SourceBaseDir, "local"), Sources: config.Sources{Settings: "settings"}, Extends: true, ReadRoot: root, LinkedSources: true, RepoRoot: root},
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
