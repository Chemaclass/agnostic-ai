package cli

import (
	"maps"
	"strings"

	"github.com/chemaclass/agnostic-ai/internal/adapters"

	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/spec"
)

func (im importer) importFromPi(root string, cfg *config.Config) error {
	src := cfg.Sources
	native := map[string]string{}
	for _, artifact := range adapters.NativeArtifactsFor("pi", cfg) {
		native[artifact.Label] = config.ResolveSourcePath(root, strings.TrimSuffix(artifact.Location, "/"))
	}
	if err := im.mkdirAllSources(root, src.Rules, src.Skills, src.Commands, src.MCPs, src.Settings); err != nil {
		return err
	}
	rules, err := im.importCodexRules(root, im.importSourcePath(root, src.Rules), src, importCodexOpts{})
	if err != nil {
		return err
	}
	skills, err := im.importSkillFoldersWith(root, native["Skills"], im.importSourcePath(root, src.Skills), skillFolderImportOpts{Fields: &piSkillFields})
	if err != nil {
		return err
	}
	commands, err := im.importFlatMarkdownFiles(native["Commands"], im.importSourcePath(root, src.Commands), factoryCommandFields)
	if err != nil {
		return err
	}
	servers, orders, _, err := readPiMCPMap(native["MCP servers"])
	if err != nil {
		return err
	}
	for _, raw := range servers {
		if server, ok := raw.(map[string]any); ok {
			normalizePiMCPEntry(server)
		}
	}
	mcps, err := im.writeMCPYAMLs("pi", servers, im.importSourcePath(root, src.MCPs), orders)
	if err != nil {
		return err
	}
	settings, err := im.importPiSettings(native["Settings"], im.importSourcePath(root, src.Settings))
	if err != nil {
		return err
	}
	if _, err := im.mirrorMainFile(root, "AGENTS.md"); err != nil {
		return err
	}
	im.printImportSummary(importKindCounts{spec.KindRule: rules, spec.KindSkill: skills, spec.KindCommand: commands, spec.KindMCP: mcps, spec.KindSettings: settings}, "")
	return nil
}

var piSkillFields = fieldsOf("name", "description", "license", "compatibility", "metadata", "allowed-tools", "disable-model-invocation")

func normalizePiMCPEntry(server map[string]any) {
	secondsTimeoutToMilliseconds(server)
	if enabled, ok := server["enabled"].(bool); ok {
		server["disabled"] = !enabled
	}
	delete(server, "enabled")
	native := map[string]any{}
	for _, key := range []string{"exposure", "toolExposure", "oauth", "auth", "protocol"} {
		if value, ok := server[key]; ok {
			native[key] = value
			delete(server, key)
		}
	}
	if server["type"] == "streamable-http" {
		native["type"] = "streamable-http"
		server["type"] = "http"
	}
	if _, command := server["command"]; !command {
		if _, remote := server["url"]; !remote {
			if disabled, ok := server["disabled"].(bool); ok {
				native["enabled"] = !disabled
				delete(server, "disabled")
			}
		}
	}
	if len(native) > 0 {
		server["x-pi"] = native
	}
	if _, command := server["command"]; !command {
		if _, remote := server["url"]; !remote {
			server["targets"] = []any{"pi"}
		}
	}
}

func (im importer) importPiSettings(path, dst string) (int, error) {
	native, found, err := readNativeJSONWithImporter[map[string]any](im, path, true)
	if err != nil || !found {
		return 0, err
	}
	doc := map[string]any{}
	if model, ok := native["defaultModel"].(string); ok && model != "" {
		doc["model"] = targetModel("pi", model)
	}
	plan, level, err := im.planSettingsEffort("pi", native["defaultThinkingLevel"], dst, "pi.yaml")
	if err != nil {
		return 0, err
	}
	maps.Copy(doc, settingsEffortSpec(plan, "pi", "defaultThinkingLevel", level))
	if provider, ok := native["defaultProvider"]; ok {
		custom, _ := doc["x-pi"].(map[string]any)
		if custom == nil {
			custom = map[string]any{}
		}
		custom["defaultProvider"] = provider
		doc["x-pi"] = custom
	}
	if len(doc) == 0 {
		return 0, nil
	}
	if err := im.writeSettingsSpec(dst, "pi.yaml", doc); err != nil {
		return 0, err
	}
	return 1, nil
}
