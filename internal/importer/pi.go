package importer

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/chemaclass/agnostic-ai/internal/adapters"
	"github.com/chemaclass/agnostic-ai/internal/adapters/header"
	"github.com/chemaclass/agnostic-ai/internal/adapters/pi"
	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/jsonvalue"
	"github.com/chemaclass/agnostic-ai/internal/spec"
)

const piOverrideInstructions = "AGENTS.override.md"

func (im Importer) ImportFromPi(root string, cfg *config.Config) error {
	src := cfg.Sources
	native := map[string]string{}
	for _, artifact := range adapters.NativeArtifactsFor("pi", cfg) {
		native[artifact.Label] = config.ResolveSourcePath(root, strings.TrimSuffix(artifact.Location, "/"))
	}
	if err := im.mkdirAllSources(root, src.Rules, src.Skills, src.Commands, src.MCPs, src.Settings); err != nil {
		return err
	}
	overridePath := filepath.Join(root, piOverrideInstructions)
	override, err := im.readProjectEntryFile(root, overridePath)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("read %s: %w", overridePath, err)
	}
	hasOverride := err == nil
	files, err := im.findHierarchicalMainFiles(root, "AGENTS.md", src, piOverrideInstructions)
	if err != nil {
		return err
	}
	overrides := map[string]bool{"": hasOverride}
	for _, f := range files {
		if f.globs == "" || filepath.Base(f.path) != piOverrideInstructions {
			continue
		}
		if err := checkImportEntryReadWithAccess(root, f.path, im.Files); err != nil {
			return err
		}
		if _, err := os.Stat(f.path); err != nil {
			if errors.Is(err, fs.ErrNotExist) {
				continue
			}
			return fmt.Errorf("stat %s: %w", f.path, err)
		}
		overrides[f.globs] = true
	}
	files = slices.DeleteFunc(files, func(f hierarchicalFile) bool {
		if overrides[f.globs] {
			return filepath.Base(f.path) == "AGENTS.md"
		}
		return filepath.Base(f.path) == piOverrideInstructions
	})
	rules, err := im.importCodexRulesFrom(root, im.importSourcePath(root, src.Rules), files, src, ImportCodexOpts{})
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
	servers, orders, _, err := ReadPiMCPMap(native["MCP servers"])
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
	if err := im.importPiRootInstructions(root, hasOverride, override); err != nil {
		return err
	}
	im.printImportSummary(importKindCounts{spec.KindRule: rules, spec.KindSkill: skills, spec.KindCommand: commands, spec.KindMCP: mcps, spec.KindSettings: settings}, "")
	return nil
}

func (im Importer) importPiRootInstructions(root string, hasOverride bool, override []byte) error {
	if !hasOverride {
		_, err := im.MirrorMainFile(root, "AGENTS.md")
		return err
	}
	sess := adapters.NewSession(adapters.DiscardNotes)
	sess.SetProjectFileAccess(im.Files)
	current, err := sess.ReadInstructionsFile(root, AgnosticMainFile)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("read %s: %w", AgnosticMainFile, err)
	}
	body := header.Strip(adapters.StripGeneratedAppendices(string(override)))
	portable := header.Strip(string(current))
	if !IsEntryPointSeed(portable) {
		if im.uncapturedEntryBody(root, "AGENTS.md", portable, body) != "" {
			im.output().Summaryf("  ! %s was not captured. Merge its instructions into %s by hand.\n", piOverrideInstructions, AgnosticMainFile)
		}
		return nil
	}
	_, err = im.mirrorBody(root, piOverrideInstructions, body, "AGENTS.md")
	return err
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

func PiMCPMap(path string, data []byte, keys ...string) (map[string]any, error) {
	if len(strings.TrimSpace(string(data))) == 0 {
		return map[string]any{}, nil
	}
	data, _ = adapters.StripJSONC(data)
	if !strings.HasPrefix(strings.TrimSpace(string(data)), "{") {
		return nil, fmt.Errorf("parse %s: expected an MCP document object", path)
	}
	for _, key := range keys {
		object := adapters.NewOrderedJSON()
		if err := json.Unmarshal(data, object); err != nil {
			return nil, fmt.Errorf("parse %s: %w", path, err)
		}
		raw, ok := object.Get(key)
		if !ok {
			return map[string]any{}, nil
		}
		data = raw
	}
	object := adapters.NewOrderedJSON()
	if err := json.Unmarshal(data, object); err != nil {
		return nil, fmt.Errorf("parse %s: %w", path, err)
	}
	servers := map[string]any{}
	for _, name := range object.Keys() {
		raw, _ := object.Get(name)
		var server map[string]any
		if err := json.Unmarshal(raw, &server); err != nil {
			return nil, fmt.Errorf("parse %s MCP %s: %w", path, name, err)
		}
		if server == nil {
			return nil, fmt.Errorf("parse %s MCP %s: expected a server object", path, name)
		}
		fields := adapters.NewOrderedJSON()
		if err := json.Unmarshal(raw, fields); err != nil {
			return nil, fmt.Errorf("parse %s MCP %s: %w", path, name, err)
		}
		if exposure, exists := fields.Get("toolExposure"); exists {
			tools, ok := server["toolExposure"].(map[string]any)
			if !ok || !pi.ValidToolExposure(tools) {
				return nil, fmt.Errorf("parse %s MCP %s: invalid toolExposure object", path, name)
			}
			ordered := adapters.NewOrderedJSON()
			if err := json.Unmarshal(exposure, ordered); err != nil {
				return nil, fmt.Errorf("parse %s MCP %s toolExposure: %w", path, name, err)
			}
			server["toolExposure"] = ordered
		}
		servers[name] = server
	}
	return servers, nil
}

func ReadPiMCPMap(path string) (map[string]any, McpSpecOrderHints, map[string]any, error) {
	data, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return nil, nil, nil, nil
	}
	if err != nil {
		return nil, nil, nil, fmt.Errorf("read %s: %w", path, err)
	}
	ordered, err := PiMCPMap(path, data, "mcpServers")
	if err != nil {
		return nil, nil, nil, err
	}
	orders := McpSpecOrderHints{}
	for name, raw := range ordered {
		server, _ := raw.(map[string]any)
		if tools, ok := server["toolExposure"].(*adapters.OrderedJSON); ok {
			orders[name] = tools.Keys()
		}
	}
	plain, _ := jsonvalue.JSONRoundTrip(ordered).(map[string]any)
	return plain, orders, ordered, nil
}

func (im Importer) importPiSettings(path, dst string) (int, error) {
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
