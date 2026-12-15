package importer

import (
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"path/filepath"
	"slices"
	"strings"

	"go.yaml.in/yaml/v3"

	"github.com/chemaclass/agnostic-ai/internal/adapters/header"
	"github.com/chemaclass/agnostic-ai/internal/adapters/qwen"
	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/spec"
	"github.com/chemaclass/agnostic-ai/internal/textedit"
)

const qwenMainFile = "QWEN.md"
const qwenSettingsFile = ".qwen/settings.json"
const QwenRulesDir = ".qwen/rules"

func (im Importer) ImportFromQwen(root string, src config.Sources) error {
	if err := im.mkdirAllSources(root, src.Rules, src.Agents, src.Skills, src.Commands, src.MCPs, src.Hooks, src.Settings); err != nil {
		return err
	}
	seen := map[string]importedRuleContent{}
	rules, err := im.importHierarchicalInstructionRulesSeen(root, im.importSourcePath(root, src.Rules), src, qwenMainFile, seen)
	if err != nil {
		return err
	}
	pathRules, err := im.importRulesDirectoryWith(root, QwenRulesDir, src, rulesDirImportOpts{NormalizeMeta: normalizeQwenRuleMeta, FlatOnly: true, Seen: seen})
	if err != nil {
		return err
	}
	rules += pathRules.rules
	if err := im.noteQwenRuleFiles(root); err != nil {
		return err
	}
	agents, err := im.importFlatMarkdownFilesAt(filepath.Join(root, ".qwen/agents"), im.importSourcePath(root, src.Agents), reconciledAllSpecFields, func(data []byte, dst string) ([]byte, error) {
		native, _ := textedit.SplitMdcFrontmatter([]byte(header.Strip(string(data))))
		if err := guardQwenValues(dst, native, false); err != nil {
			return nil, err
		}
		data, err := im.importScopedTargetKeys(data, dst, "qwen")
		if err != nil {
			return nil, err
		}
		data, err = importNativeAgentTools(data, "qwen", "tools")
		if err != nil {
			return nil, err
		}
		data, err = scopeQwenAgentFields(data)
		if err != nil {
			return nil, err
		}
		return importQwenReadonly(data)
	})
	if err != nil {
		return err
	}
	skills := 0
	seenSkills := map[string]bool{}
	for _, skillsDir := range []string{".qwen/skills", ".agents/skills"} {
		native := skillsDir == ".qwen/skills"
		var fields *specFields
		if native {
			fields = &allSpecFields
		}
		folderSkills, err := im.importSkillFoldersWith(root, filepath.Join(root, skillsDir), im.importSourcePath(root, src.Skills), skillFolderImportOpts{SkipNames: seenSkills, ReserveSourceNames: native, TransformSkill: scopeQwenSkillFields, Fields: fields})
		if err != nil {
			return err
		}
		skills += folderSkills
	}
	commands, err := im.importQwenCommands(root, im.importSourcePath(root, src.Commands))
	if err != nil {
		return err
	}
	mcps, hooks, settings, err := im.importQwenSettings(root, src)
	if err != nil {
		return err
	}
	if err := im.captureHookScripts(root, "qwen"); err != nil {
		return err
	}
	ignores, err := im.importIgnoreFile(root, "qwen", src)
	if err != nil {
		return err
	}
	if _, err := im.MirrorMainFile(root, qwenMainFile); err != nil {
		return err
	}
	im.printImportSummary(importKindCounts{spec.KindRule: rules, spec.KindAgent: agents, spec.KindSkill: skills, spec.KindCommand: commands, spec.KindMCP: mcps, spec.KindHook: hooks, spec.KindSettings: settings, spec.KindIgnore: ignores}, "")
	return nil
}

// normalizeQwenRuleMeta reads Qwen's `paths:` as portable globs. Qwen scans
// .qwen/rules/ recursively, but there a subfolder only groups files while an
// imported subfolder would become a directory scope, so import reads the top
// level only.
func normalizeQwenRuleMeta(meta map[string]any) {
	if paths, ok := meta["paths"]; ok {
		delete(meta, "paths")
		meta["globs"] = paths
	}
}

// noteQwenRuleFiles names the rule files import leaves to the user: one in
// a subfolder, which import skips, and one without `paths:`, which sync
// moves into QWEN.md while never owning the original file.
func (im Importer) noteQwenRuleFiles(root string) error {
	dir := filepath.Join(root, QwenRulesDir)
	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err == nil && d.IsDir() && isPackagesDir(d.Name()) {
			return filepath.SkipDir
		}
		if err != nil || d.IsDir() || !strings.HasSuffix(d.Name(), ".md") {
			return err
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		if filepath.Dir(path) != dir {
			im.output().Keptf("note: %s is in a subfolder, so import skipped it; move it into %s/ and import again\n", rel, QwenRulesDir)
			return nil
		}
		data, err := im.readRegular(path)
		if err != nil {
			return fmt.Errorf("read %s: %w", path, err)
		}
		if meta, _ := textedit.SplitMdcFrontmatter([]byte(header.Strip(string(data)))); meta["paths"] == nil {
			im.output().Keptf("note: %s has no paths, so sync puts it in %s; delete the file so Qwen does not load it twice\n", rel, qwenMainFile)
		}
		return nil
	})
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	return err
}

// importQwenReadonly reads the write-tool blocklist sync writes for
// `readonly: true` back as that key. It runs after the scoped move, so
// any other blocklist stays under x-qwen and so does a native `readonly`.
func importQwenReadonly(data []byte) ([]byte, error) {
	mapping, rest, ok := textedit.FrontmatterNode(data)
	if !ok || textedit.MappingValue(mapping, "readonly") != nil {
		return data, nil
	}
	native := textedit.MappingValue(mapping, "x-qwen")
	blocklist := textedit.MappingValue(native, "disallowedTools")
	if blocklist == nil {
		return data, nil
	}
	var tools []string
	want := qwen.ReadonlyDisallowedTools()
	if blocklist.Decode(&tools) != nil || len(tools) != len(want) {
		return data, nil
	}
	for _, tool := range want {
		if !slices.Contains(tools, tool) {
			return data, nil
		}
	}
	textedit.RemoveMappingKey(native, "disallowedTools")
	if len(native.Content) == 0 {
		textedit.RemoveMappingKey(mapping, "x-qwen")
	}
	textedit.SetMappingValue(mapping, "readonly", true)
	return encodeFrontmatter(mapping, rest, "qwen")
}

func scopeQwenAgentFields(data []byte) ([]byte, error) {
	return scopeQwenFields(data, "name", "description", "model", "color", "maxTurns", "background", "can")
}
func scopeQwenSkillFields(data []byte) ([]byte, error) {
	native, _ := textedit.SplitMdcFrontmatter([]byte(header.Strip(string(data))))
	if err := guardQwenValues("qwen skill frontmatter", native, false); err != nil {
		return nil, err
	}
	return scopeQwenFields(data, "name", "description", "license", "paths", "disable-model-invocation", "user-invocable")
}
func scopeQwenFields(data []byte, keep ...string) ([]byte, error) {
	mapping, rest, ok := textedit.FrontmatterNode(data)
	if !ok {
		return data, nil
	}
	var keys []string
	for i := 0; i+1 < len(mapping.Content); i += 2 {
		keys = append(keys, mapping.Content[i].Value)
	}
	for _, key := range keys {
		if key == "x-qwen" || slices.Contains(keep, key) {
			continue
		}
		value := textedit.MappingValue(mapping, key)
		if value == nil {
			continue
		}
		setMappingKey(xTargetMapping(mapping, "x-qwen"), key, value)
		for i := 0; i+1 < len(mapping.Content); i += 2 {
			if mapping.Content[i].Value == key {
				mapping.Content = append(mapping.Content[:i], mapping.Content[i+2:]...)
				break
			}
		}
	}
	return encodeFrontmatter(mapping, rest, "qwen")
}
func (im Importer) importQwenSettings(root string, src config.Sources) (int, int, int, error) {
	path := filepath.Join(root, qwenSettingsFile)
	native, found, err := readNativeJSONWithImporter[map[string]any](im, path, true)
	if err != nil || !found {
		return 0, 0, 0, err
	}
	retained := maps.Clone(native)
	delete(retained, "mcpServers")
	if err := guardQwenValues(path, retained, true); err != nil {
		return 0, 0, 0, err
	}
	mcps := 0
	if servers, ok := native["mcpServers"].(map[string]any); ok {
		for _, raw := range servers {
			if server, ok := raw.(map[string]any); ok {
				normalizeGeminiTransport(server)
				scopeQwenMCP(server)
			}
		}
		mcps, err = im.writeMCPYAMLs("qwen", servers, im.importSourcePath(root, src.MCPs))
		if err != nil {
			return mcps, 0, 0, err
		}
	}
	delete(native, "mcpServers")
	hooks, err := im.importQwenHooks(root, src, native)
	if err != nil {
		return mcps, hooks, 0, err
	}
	settings, err := im.writeQwenSettings(root, src, path, native)
	if err != nil {
		return mcps, hooks, 0, err
	}
	return mcps, hooks, settings, nil
}

// importQwenHooks writes one hook spec per native hook group and drops
// those groups from native, so the settings spec keeps the rest,
// including the hooks.enabled, disabled and notifications keys.
func (im Importer) importQwenHooks(root string, src config.Sources, native map[string]any) (int, error) {
	hooks := 0
	if byEvent, ok := native["hooks"].(map[string]any); ok {
		used := map[string]bool{}
		for _, event := range sortedHookEventsMap(byEvent) {
			if slices.Contains(qwen.HooksConfigFields, event) {
				continue
			}
			groups, _ := byEvent[event].([]any)
			for _, raw := range groups {
				group, ok := raw.(map[string]any)
				if !ok {
					continue
				}
				matcher, _ := group["matcher"].(string)
				handlers, _ := group["hooks"].([]any)
				var commands []string
				for _, raw := range handlers {
					if handler, ok := raw.(map[string]any); ok {
						DropHookTargetEnv(handler, "qwen")
						if command, _ := handler["command"].(string); command != "" {
							commands = append(commands, command)
						}
					}
				}
				if len(handlers) == 0 {
					continue
				}
				name := HookSpecName(event, matcher, commands)
				base := name
				for suffix := 2; used[name]; suffix++ {
					name = fmt.Sprintf("%s-%d", base, suffix)
				}
				used[name] = true
				extra := maps.Clone(group)
				delete(extra, "matcher")
				doc := map[string]any{"name": name, "event": event, "target": "qwen", "x-qwen": extra}
				if matcher != "" {
					doc["matcher"] = matcher
				}
				if err := im.WriteHookSpecFile(im.importSourcePath(root, src.Hooks), name, doc); err != nil {
					return hooks, err
				}
				hooks++
			}
		}
	}
	if hooksObject, ok := native["hooks"].(map[string]any); ok {
		for event, value := range hooksObject {
			if _, list := value.([]any); list && !slices.Contains(qwen.HooksConfigFields, event) {
				delete(hooksObject, event)
			}
		}
		if len(hooksObject) == 0 {
			delete(native, "hooks")
		}
	}
	return hooks, nil
}

// writeQwenSettings writes what is left of the native settings as the
// qwen settings spec, promoting the model and its effort to shared
// fields. path names the native file in errors.
func (im Importer) writeQwenSettings(root string, src config.Sources, path string, native map[string]any) (int, error) {
	settings := 0
	if len(native) > 0 {
		doc := map[string]any{"x-qwen": native}
		if model, ok := native["model"].(map[string]any); ok {
			plan, level, err := im.planSettingsEffort("qwen", model["reasoningEffort"], im.importSourcePath(root, src.Settings), "qwen.yaml")
			if err != nil {
				return 0, err
			}
			switch plan {
			case effortPromote:
				doc["effort"] = level
				delete(model, "reasoningEffort")
			case effortGiven:
				delete(model, "reasoningEffort")
			}
			if name, _ := model["name"].(string); name != "" {
				doc["model"] = targetModel("qwen", name)
				delete(model, "name")
			}
			if len(model) == 0 {
				delete(native, "model")
			}
		}
		data, err := yaml.Marshal(doc)
		if err != nil {
			return 0, fmt.Errorf("marshal settings from %s: %w", path, err)
		}
		out := filepath.Join(im.importSourcePath(root, src.Settings), "qwen.yaml")
		if err := im.ImportWriteFile(out, data, 0644); err != nil {
			return 0, fmt.Errorf("write %s: %w", out, err)
		}
		settings = 1
	}
	return settings, nil
}

func sortedHookEventsMap(events map[string]any) []string {
	values := make(map[string][]any, len(events))
	for key := range events {
		values[key] = nil
	}
	return sortedHookEvents(values)
}

func scopeQwenMCP(server map[string]any) {
	known := []string{"type", "url", "command", "args", "cwd", "env", "headers", "timeout", "trust", "description", "includeTools", "excludeTools"}
	native := map[string]any{}
	for key, value := range server {
		if !slices.Contains(known, key) && key != "x-qwen" {
			native[key] = value
			delete(server, key)
		}
	}
	if len(native) > 0 {
		server["x-qwen"] = native
	}
}

func (im Importer) importQwenCommands(root, dstDir string) (int, error) {
	src := filepath.Join(root, ".qwen/commands")
	count := 0
	used := map[string]int{}
	err := filepath.WalkDir(src, func(path string, entry fs.DirEntry, walkErr error) error {
		if errors.Is(walkErr, fs.ErrNotExist) && path == src {
			return nil
		}
		if walkErr != nil {
			return fmt.Errorf("read %s: %w", path, walkErr)
		}
		if entry.IsDir() {
			if isPackagesDir(entry.Name()) {
				return filepath.SkipDir
			}
			return nil
		}
		ext := filepath.Ext(path)
		if ext != ".md" && ext != ".toml" {
			return nil
		}
		data, err := im.readRegular(path)
		if err != nil {
			return fmt.Errorf("read %s: %w", path, err)
		}
		rel, err := filepath.Rel(src, path)
		if err != nil {
			return fmt.Errorf("resolve command %s: %w", path, err)
		}
		name := strings.ReplaceAll(strings.TrimSuffix(filepath.ToSlash(rel), ext), "/", ":")
		var doc map[string]any
		var body string
		if ext == ".toml" {
			description, extra, prompt := parseGeminiCommandTOML(string(data))
			doc = map[string]any{"description": description}
			body = prompt
			if len(extra) > 0 {
				doc["x-qwen"] = extra
			}
		} else {
			parsed, err := spec.ParseMarkdownBytes(spec.KindCommand, []byte(header.Strip(string(data))))
			if err != nil {
				return fmt.Errorf("parse %s: %w", path, err)
			}
			doc = parsed.Meta
			body = parsed.Body
		}
		if doc == nil {
			doc = map[string]any{}
		}
		doc["name"] = name
		front, err := yaml.Marshal(doc)
		if err != nil {
			return fmt.Errorf("render command %s: %w", path, err)
		}
		imported, err := scopeQwenFields([]byte("---\n"+string(front)+"---\n\n"+strings.TrimSpace(body)+"\n"), "name", "description")
		if err != nil {
			return err
		}
		out := filepath.Join(dstDir, dedupSlug(used, strings.ReplaceAll(name, ":", "-"))+".md")
		if err := im.importWriteSpecMarkdown(out, imported, 0644, allSpecFields); err != nil {
			return fmt.Errorf("write %s: %w", out, err)
		}
		importReadingNative(path)
		count++
		return nil
	})
	return count, err
}
