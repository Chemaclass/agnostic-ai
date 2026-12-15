package importer

import (
	"encoding/json"
	"fmt"
	"path/filepath"

	"github.com/chemaclass/agnostic-ai/internal/adapters"
	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/jsonvalue"
	"github.com/chemaclass/agnostic-ai/internal/preview"
	"github.com/chemaclass/agnostic-ai/internal/spec"
)

// ImportFromAugment restores the Augment surfaces sync can own safely:
// the agents, the workspace indexing exclusions, the committed tool
// permission policy, project MCP servers and hooks, and model and effort.
func (im Importer) ImportFromAugment(root string, src config.Sources) error {
	snapshot, err := im.readAugmentImport(root)
	if err != nil {
		return err
	}
	var native map[string]any
	if snapshot != nil {
		native, err = im.augmentMCPAndHooks(root, src, snapshot)
		if err != nil {
			return err
		}
	}
	if err := im.mkdirAllSources(root, src.Settings, src.Agents); err != nil {
		return err
	}
	agents, err := im.importAugmentAgents(root, src)
	if err != nil {
		return err
	}
	ignores, err := im.importIgnoreFile(root, "augment", src)
	if err != nil {
		return err
	}
	settings := 0
	if snapshot != nil {
		settings, err = im.importAugmentPermissions(snapshot.path, im.importSourcePath(root, src.Settings), snapshot.permissions)
		if err != nil {
			return err
		}
	}
	if native != nil {
		if err := im.writeSettingsSpec(im.importSourcePath(root, src.Settings), augmentNativeSettingsFile, native); err != nil {
			return err
		}
		settings++
	}
	im.printImportSummary(importKindCounts{spec.KindAgent: agents, spec.KindIgnore: ignores, spec.KindSettings: settings}, "other Augment configuration is not imported")
	return nil
}

type augmentImportSnapshot struct {
	path        string
	native      map[string]any
	ordered     adapters.OrderedJSON
	permissions augmentImportPermissions
}

func (im Importer) readAugmentImport(root string) (*augmentImportSnapshot, error) {
	path := filepath.ToSlash(filepath.Join(root, ".augment", "settings.json"))
	data, found, err := im.ReadNativeJSONBytes(path, true)
	if err != nil || !found {
		return nil, err
	}
	snapshot := augmentImportSnapshot{path: path}
	for _, dst := range []any{&snapshot.native, &snapshot.ordered, &snapshot.permissions} {
		if err := json.Unmarshal(data, dst); err != nil {
			return nil, fmt.Errorf("parse %s: %w", path, err)
		}
	}
	return &snapshot, nil
}

func (im Importer) augmentMCPAndHooks(root string, src config.Sources, snapshot *augmentImportSnapshot) (map[string]any, error) {
	values, err := im.augmentNativeImportValues(root, src, snapshot)
	if err != nil {
		return nil, err
	}
	custom, _ := values["x-augment"].(map[string]any)
	for _, key := range []string{"mcpServers", "hooks"} {
		if augmentNativeCredential(key, custom[key]) {
			return nil, fmt.Errorf("import %s: %s holds a literal credential; use a reference before importing", snapshot.path, key)
		}
	}
	return values, nil
}

func augmentNativeCredential(key string, value any) bool {
	switch value := value.(type) {
	case string:
		return credentialSettingValue(key, value) || key == "command" && preview.CommandCredentialDetected(value)
	case map[string]any:
		if command, ok := value["command"].(string); ok {
			args := jsonvalue.StringSlice(value["args"])
			if len(args) > 0 && preview.CommandCredentialDetected(adapters.ExecFormCommand(command, args)) {
				return true
			}
		}
		for field, item := range value {
			if augmentNativeCredential(field, item) {
				return true
			}
		}
	case []any:
		for _, item := range value {
			if augmentNativeCredential(key, item) {
				return true
			}
		}
	}
	return false
}
