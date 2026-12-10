package cli

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"unicode"

	"github.com/BurntSushi/toml"
	"go.yaml.in/yaml/v3"

	"github.com/chemaclass/agnostic-ai/internal/adapters/grok"
	"github.com/chemaclass/agnostic-ai/internal/adapters/header"
	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/spec"
	"github.com/chemaclass/agnostic-ai/internal/textedit"
)

func (im importer) importFromGrok(root string, src config.Sources, cfg *config.Config) error {
	if err := im.mkdirAllSources(root, src.Rules, src.Agents, src.Skills, src.Commands, src.Hooks, src.MCPs, src.Settings); err != nil {
		return err
	}
	paths := grok.OutputPaths(cfg)
	for _, kind := range []struct {
		native, dst string
		fields      specFields
		agents      bool
	}{
		{paths["RULES_DIR"], src.Rules, allSpecFields, false}, {paths["AGENTS_DIR"], src.Agents, allSpecFields, true}, {paths["COMMANDS_DIR"], src.Commands, allSpecFields, false}} {
		dirs, err := im.findScopedSkillDirs(root, kind.native)
		if err != nil {
			return err
		}
		for _, dir := range dirs {
			if err := im.importMkdirAll(filepath.Join(im.importSourcePath(root, kind.dst), dir.scope)); err != nil {
				return err
			}
			if _, err := im.importFlatMarkdownFilesWith(dir.path, filepath.Join(im.importSourcePath(root, kind.dst), dir.scope), kind.fields, func(data []byte) ([]byte, error) {
				if kind.agents {
					return importGrokAgentMetadata(data)
				}
				return []byte(header.Strip(string(data))), nil
			}); err != nil {
				return err
			}
		}
	}
	if _, err := im.importScopedSkillFoldersTransformed(root, []string{paths["SKILLS_DIR"]}, im.importSourcePath(root, src.Skills), &allSpecFields, importGrokSkillName, nil); err != nil {
		return err
	}
	configPath := filepath.Join(root, paths["MCP_FILE"])
	nativeConfig, err := im.readGrokConfigDocument(configPath)
	if err != nil {
		return err
	}
	servers, _ := nativeConfig["mcp_servers"].(map[string]any)
	for _, note := range droppedGrokMCPDescriptionNotes(servers) {
		im.output().Keptf("note: %s\n", note)
	}
	if _, err := im.writeMCPYAMLs("grok", grokMCPDocs(servers), im.importSourcePath(root, src.MCPs)); err != nil {
		return err
	}
	if path := cfg.Outputs["grok"].ConfFile; path != "" && path != paths["MCP_FILE"] {
		configPath = filepath.Join(root, path)
		separate, err := im.readGrokConfigDocument(configPath)
		if err != nil {
			return err
		}
		nativeConfig = separate
	}
	settings := map[string]any{}
	permissions, _ := nativeConfig["permission"].(map[string]any)
	custom := map[string]any{}
	if rules, present := permissions["rules"]; present {
		custom["permission"] = map[string]any{"rules": rules}
		delete(permissions, "rules")
	}
	if len(permissions) > 0 {
		settings["permissions"] = permissions
	}
	if plugins, present := nativeConfig["plugins"]; present {
		custom["plugins"] = plugins
	}
	if len(custom) > 0 {
		settings["x-grok"] = custom
	}
	if len(settings) > 0 {
		raw, err := yaml.Marshal(settings)
		if err != nil {
			return fmt.Errorf("%s: encode Grok settings: %w", configPath, err)
		}
		if err := im.importWriteFile(filepath.Join(im.importSourcePath(root, src.Settings), "grok.yaml"), raw, 0644); err != nil {
			return err
		}
	}
	hooksDir := ".grok/hooks"
	if out := cfg.Outputs["grok"]; out.HooksDir != "" {
		hooksDir = out.HooksDir
	} else if out.Dir != "" {
		hooksDir = filepath.Join(out.Dir, "hooks")
	}
	scriptsDir := ".grok/hook-scripts"
	if out := cfg.Outputs["grok"]; out.Dir != "" {
		scriptsDir = filepath.Join(out.Dir, "hook-scripts")
	}
	if err := im.captureGrokHookScripts(filepath.Join(root, scriptsDir), filepath.Join(root, agnosticScriptsDir, "grok")); err != nil {
		return err
	}
	files, err := filepath.Glob(filepath.Join(root, hooksDir, "*.json"))
	if err != nil {
		return fmt.Errorf("%s: %w", hooksDir, err)
	}
	for _, path := range files {
		if err := im.importGrokHookFile(path, im.importSourcePath(root, src.Hooks), scriptsDir); err != nil {
			return err
		}
	}
	return nil
}

func importGrokSkillName(data []byte) ([]byte, error) {
	document := strings.TrimLeftFunc(string(data), unicode.IsSpace)
	mapping, rest, ok := textedit.FrontmatterNode([]byte(document))
	if !ok {
		if strings.HasPrefix(document, "---") {
			return nil, errors.New("invalid Grok skill frontmatter")
		}
		return data, nil
	}
	var meta map[string]any
	if err := mapping.Decode(&meta); err != nil {
		return nil, errors.New("invalid Grok skill frontmatter")
	}
	if err := validateGrokMetadataKeys(meta); err != nil {
		return nil, err
	}
	if err := validateRetainedCredentials(map[string]any{"inline": meta}); err != nil {
		return nil, err
	}
	if name := textedit.MappingValue(mapping, "name"); name != nil {
		setMappingKey(xTargetMapping(mapping, "x-grok"), "name", name)
		textedit.RemoveMappingKey(mapping, "name")
	}
	return encodeFrontmatter(mapping, rest, "grok")
}
func (im importer) readGrokConfigDocument(path string) (map[string]any, error) {
	data, err := im.readRegular(path)
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return parseGrokConfig(path, data)
}

// parseGrokConfig parses data, the Grok settings file at path.
func parseGrokConfig(path string, data []byte) (map[string]any, error) {
	var doc map[string]any
	if _, err := toml.Decode(string(data), &doc); err != nil {
		return nil, fmt.Errorf("parse %s: invalid Grok settings", path)
	}
	return doc, nil
}
func readGrokConfig(path string) (map[string]any, error) {
	return importer{}.readGrokConfig(path)
}

func (im importer) readGrokConfig(path string) (map[string]any, error) {
	doc, err := im.readGrokConfigDocument(path)
	if err != nil {
		return nil, err
	}
	servers, _ := doc["mcp_servers"].(map[string]any)
	return servers, nil
}
func grokMCPDocs(servers map[string]any) map[string]any {
	out := map[string]any{}
	for name, raw := range servers {
		native, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		entry := maps.Clone(native)
		if helper, ok := entry["headers_helper"]; ok {
			entry["x-grok"] = map[string]any{"headers_helper": helper}
			delete(entry, "headers_helper")
		}
		delete(entry, "description")
		if _, explicit := entry["type"]; !explicit {
			if url, ok := entry["url"].(string); ok && strings.HasSuffix(url, "/sse") {
				entry["type"] = "sse"
			}
		}
		if enabled, ok := entry["enabled"].(bool); ok {
			entry["disabled"] = !enabled
			delete(entry, "enabled")
		}
		out[name] = entry
	}
	return out
}
func droppedGrokMCPDescriptionNotes(servers map[string]any) []string {
	var notes []string
	for _, name := range sortedMapKeys(servers) {
		server, _ := servers[name].(map[string]any)
		if _, exists := server["description"]; exists {
			notes = append(notes, fmt.Sprintf("grok mcp %s: description has no effect on Grok, so import left it out", name))
		}
	}
	return notes
}

func importGrokHookFile(path, dst string, scriptDirs ...string) error {
	return importer{}.importGrokHookFile(path, dst, scriptDirs...)
}

func (im importer) importGrokHookFile(path, dst string, scriptDirs ...string) error {
	name := strings.TrimSuffix(filepath.Base(path), ".json")
	if err := spec.ValidateName(spec.KindHook, name); err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	data, err := im.readRegular(path)
	if err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	var doc map[string]any
	if err := json.Unmarshal(data, &doc); err != nil {
		return fmt.Errorf("parse %s: %w", path, err)
	}
	probe, err := im.grokHookEnvironment(path)
	if err != nil {
		return err
	}
	if err := validateGrokHookCredentials(probe); err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	hooks, ok := doc["hooks"].(map[string]any)
	if !ok || len(hooks) == 0 {
		return nil
	}
	if len(scriptDirs) > 0 {
		for _, raw := range hooks {
			groups, _ := raw.([]any)
			for _, rawGroup := range groups {
				group, _ := rawGroup.(map[string]any)
				handlers, _ := group["hooks"].([]any)
				for _, rawHandler := range handlers {
					handler, _ := rawHandler.(map[string]any)
					if command, ok := handler["command"].(string); ok {
						handler["command"] = strings.ReplaceAll(command, filepath.ToSlash(scriptDirs[0])+"/", agnosticScriptsDir+"/")
					}
				}
			}
		}
	}
	events := slices.Sorted(maps.Keys(hooks))
	meta := map[string]any{"name": name, "event": events[0], "target": "grok", "x-grok": map[string]any{"hooks": hooks}}
	if _, err := grok.HookFile(spec.Entry{Kind: spec.KindHook, Name: name, Meta: meta}); err != nil {
		return err
	}
	if err := im.importMkdirAll(dst); err != nil {
		return fmt.Errorf("%s: %w", dst, err)
	}
	if err := im.writeHookSpecFile(dst, name, meta); err != nil {
		return err
	}
	return nil
}
