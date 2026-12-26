package importer

import (
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"go.yaml.in/yaml/v3"

	"github.com/chemaclass/agnostic-ai/internal/adapters"
	"github.com/chemaclass/agnostic-ai/internal/adapters/codebuddy"
	"github.com/chemaclass/agnostic-ai/internal/adapters/header"
	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/preview"
	"github.com/chemaclass/agnostic-ai/internal/projectfs"
	"github.com/chemaclass/agnostic-ai/internal/spec"
	"github.com/chemaclass/agnostic-ai/internal/textedit"
)

// codebuddySharedSkillsDir is the project skill folder CodeBuddy 2.192.0
// and later read after their own.
const codebuddySharedSkillsDir = ".agents/skills"

func (im Importer) ImportFromCodebuddy(root string, cfg *config.Config) error {
	src := cfg.Sources
	if err := im.mkdirAllSources(root, src.Rules, src.Agents, src.Skills, src.Commands, src.Hooks, src.Settings, src.MCPs); err != nil {
		return err
	}
	out := cfg.Outputs["codebuddy"]
	dir := out.Dir
	if dir == "" {
		dir = ".codebuddy"
	}
	rules := out.RulesDir
	if rules == "" {
		rules = filepath.Join(dir, "rules")
	}
	main := out.File
	if main == "" {
		main = "CODEBUDDY.md"
	}
	if err := im.importCodebuddyInstructions(root, main, dir, out.File != "", src); err != nil {
		return err
	}
	if _, err := im.importRulesDirectoryWith(root, rules, src, rulesDirImportOpts{NativeTarget: "codebuddy", NativeKeys: []string{"enabled", "alwaysApply", "paths"}}); err != nil {
		return err
	}
	agents := out.AgentsDir
	if agents == "" {
		agents = filepath.Join(dir, "agents")
	}
	if _, err := im.importFlatMarkdownFilesAt(filepath.Join(root, agents), im.importSourcePath(root, src.Agents), codebuddyReconciledFields, func(data []byte, dst string) ([]byte, error) {
		return im.importCodebuddyMarkdown(data, dst, spec.KindAgent)
	}); err != nil {
		return err
	}
	skills := out.SkillsDir
	if skills == "" {
		skills = filepath.Join(dir, "skills")
	}
	seenSkills := map[string]bool{}
	skillOpts := skillFolderImportOpts{SkipNames: seenSkills, Fields: &codebuddyMarkdownFields, TransformSkill: func(data []byte) ([]byte, error) { return im.importCodebuddyMarkdown(data, "", spec.KindSkill) }}
	for _, folder := range []string{skills, codebuddySharedSkillsDir} {
		if _, err := im.importSkillFoldersWith(root, filepath.Join(root, folder), im.importSourcePath(root, src.Skills), skillOpts); err != nil {
			return err
		}
		// In the shared folder, a skill sync wrote for another tool
		// already has its spec, with the targets this copy lacks. A fresh
		// clone has no record of the write, so the spec decides too.
		skillOpts.SkipSkill = func(path string, data []byte) bool {
			if !header.Has(string(data)) {
				return false
			}
			dir := im.importSourcePath(root, src.Skills)
			spec := skillImportPath(dir, filepath.Base(filepath.Dir(path)), im.flatSkillPaths(dir, ""))
			return projectfs.FileExists(spec) || im.unchangedSinceSync(path, string(data))
		}
	}
	commands := out.CommandsDir
	if commands == "" {
		commands = filepath.Join(dir, "commands")
	}
	if _, err := im.importNamespacedMarkdownCommands(filepath.Join(root, commands), im.importSourcePath(root, src.Commands), "codebuddy", codebuddyReconciledFields, im.importCodebuddyCommand); err != nil {
		return err
	}
	settings := out.ConfFile
	if settings == "" {
		settings = filepath.Join(dir, "settings.json")
	}
	if err := im.importCodebuddySettings(root, settings, src); err != nil {
		return err
	}
	if err := im.captureHookScripts(root, "codebuddy"); err != nil {
		return err
	}
	mcp := out.RootMCPFile
	if mcp == "" {
		mcp = ".mcp.json"
		if !projectfs.FileExists(filepath.Join(root, mcp)) {
			mcp = "mcp.json"
		}
	}
	servers, err := im.ReadCodebuddyMCPMap(filepath.Join(root, mcp))
	if err != nil {
		return err
	}
	normalizeCodebuddyMCP(servers)
	if _, err := im.writeMCPYAMLs("codebuddy", servers, im.importSourcePath(root, src.MCPs)); err != nil {
		return err
	}
	return nil
}
func (im Importer) importCodebuddyInstructions(root, main, dir string, explicit bool, src config.Sources) error {
	alternate := filepath.Join(dir, "CODEBUDDY.md")
	if !explicit && projectfs.FileExists(filepath.Join(root, main)) && projectfs.FileExists(filepath.Join(root, alternate)) {
		return fmt.Errorf("codebuddy: both %s and %s exist; select the intended source with outputs.codebuddy.file before importing", main, alternate)
	}
	hidden := false
	if !explicit && !projectfs.FileExists(filepath.Join(root, main)) && projectfs.FileExists(filepath.Join(root, alternate)) {
		main = alternate
		hidden = true
	}
	nested, err := im.findHierarchicalMainFiles(root, "CODEBUDDY.md", src)
	if err != nil {
		return err
	}
	files := []hierarchicalFile{{path: filepath.Join(root, main)}}
	for _, f := range nested {
		if f.globs != "" && filepath.Clean(f.path) != filepath.Clean(filepath.Join(root, main)) {
			files = append(files, f)
		}
	}
	type document struct {
		file hierarchicalFile
		raw  string
		meta map[string]any
		body string
	}
	var docs []document
	for _, f := range files {
		data, err := im.readEntryFile(root, f.path)
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			return fmt.Errorf("read %s: %w", f.path, err)
		}
		raw := header.Strip(string(data))
		parsed, err := spec.ParseMarkdownBytes(spec.KindRule, []byte(raw))
		if err != nil {
			return fmt.Errorf("parse %s: %w", f.path, err)
		}
		meta, body := parsed.Meta, parsed.Body
		for _, key := range []string{"enabled", "alwaysApply"} {
			if value, set := meta[key]; set {
				if _, ok := value.(bool); !ok {
					return fmt.Errorf("%s: codebuddy: %s must be a boolean", f.path, key)
				}
			}
		}
		docs = append(docs, document{file: f, raw: raw, meta: meta, body: body})
	}
	names := wholeFileRuleNames(root, files)
	used := map[string]int{}
	for _, doc := range docs {
		f := doc.file
		controlled := false
		for _, key := range []string{"enabled", "alwaysApply", "paths"} {
			if _, set := doc.meta[key]; set {
				controlled = true
			}
		}
		if controlled || hidden && f.globs == "" {
			placement := "CODEBUDDY.md"
			if hidden && f.globs == "" {
				placement = ".codebuddy/CODEBUDDY.md"
			}
			if err := im.importCodebuddyNativeInstruction(im.importSourcePath(root, src.Rules), f, doc.meta, doc.body, placement, used); err != nil {
				return err
			}
			continue
		}
		if f.globs == "" {
			if _, err := im.mirrorBody(root, main, adapters.StripGeneratedAppendices(doc.body)); err != nil {
				return err
			}
		}
		data := []byte(doc.raw)
		text, ok := hierarchicalRulesText(f, string(data))
		if !ok {
			continue
		}
		if name, desc, body, ok := singleGeneratedRule(text); ok {
			if err := im.writeScopedRuleWithDescription(im.importSourcePath(root, src.Rules), dedupSlug(used, name), f.globs, desc, body); err != nil {
				return err
			}
			continue
		}
		sections := hierarchicalRuleSections(string(data), text)
		if len(sections) == 0 {
			if err := im.writeScopedRule(im.importSourcePath(root, src.Rules), dedupSlug(used, names[f.globs]), f.globs, strings.TrimSpace(text)); err != nil {
				return err
			}
			continue
		}
		for _, s := range sections {
			if err := im.writeSectionRule(im.importSourcePath(root, src.Rules), dedupSlug(used, sectionRuleName(names, f.globs, s.slug)), f.globs, s); err != nil {
				return err
			}
		}
	}
	return nil
}

// importCodebuddyNativeInstruction writes the rule for an instruction file
// that CodeBuddy activates natively: its activation keys go under
// x-codebuddy, with placement naming the file sync writes back.
func (im Importer) importCodebuddyNativeInstruction(rulesDir string, f hierarchicalFile, source map[string]any, body, placement string, used map[string]int) error {
	scope, err := spec.NormalizeScope(strings.TrimSuffix(f.globs, "/**"))
	if err != nil {
		return fmt.Errorf("%s: codebuddy: instruction scope: %w", f.path, err)
	}
	name := "codebuddy-instructions"
	if scope != "" {
		name = "codebuddy-" + slugify(scope) + "-instructions"
	}
	name = dedupSlug(used, name)
	native := map[string]any{"instruction-file": placement}
	for _, key := range []string{"enabled", "alwaysApply", "paths", "description"} {
		if value, set := source[key]; set {
			native[key] = value
		}
	}
	meta := map[string]any{"name": name, "target": "codebuddy", "x-codebuddy": native}
	if scope != "" {
		meta["scope"] = scope
	}
	raw, err := writeFrontmatter(meta, body)
	if err != nil {
		return fmt.Errorf("%s: %w", f.path, err)
	}
	dst := filepath.Join(rulesDir, name+".md")
	if err := im.importWriteSpecMarkdown(dst, raw, 0644, allSpecFields); err != nil {
		return fmt.Errorf("write %s: %w", dst, err)
	}
	return nil
}
func (im Importer) importCodebuddyCommand(data []byte, dst, name string) ([]byte, error) {
	out, err := im.importCodebuddyMarkdown(data, dst, spec.KindCommand)
	if err != nil {
		return nil, err
	}
	if name != strings.TrimSuffix(filepath.Base(dst), ".md") {
		out = withSpecName(out, name)
	}
	return out, nil
}

func (im Importer) importCodebuddyMarkdown(data []byte, dst string, kind spec.Kind) ([]byte, error) {
	data = []byte(header.Strip(string(data)))
	native, _ := textedit.SplitMdcFrontmatter(data)
	if err := guardCodebuddyValues(dst, native, true); err != nil {
		return nil, err
	}
	if dst != "" {
		var err error
		data, err = im.importScopedTargetKeys(data, dst, "codebuddy")
		if err != nil {
			return nil, err
		}
	}
	meta, body := textedit.SplitMdcFrontmatter(data)
	if name, _ := meta["name"].(string); name != "" && kind == spec.KindAgent {
		if name != slugify(name) || strings.ContainsAny(name, "0123456789_") {
			return nil, fmt.Errorf("codebuddy: invalid native agent name %q", name)
		}
	}
	portable := []string{"name", "description"}
	switch kind {
	case spec.KindAgent:
		portable = append(portable, "model", "effort", "maxTurns", "background", "memory", "tools")
	case spec.KindSkill:
		portable = append(portable, "allowed-tools", "disable-model-invocation", "model")
	case spec.KindCommand:
		portable = append(portable, "argument-hint", "model", "allowed-tools", "disable-model-invocation")
	}
	custom, _ := meta["x-codebuddy"].(map[string]any)
	if custom == nil {
		custom = map[string]any{}
	}
	for _, key := range []string{"model", "allowed-tools"} {
		if value, set := meta[key]; set {
			if _, scoped := custom[key]; !scoped {
				custom[key] = value
				delete(meta, key)
			}
		}
	}
	for key, value := range meta {
		if key != "x-codebuddy" && !slices.Contains(portable, key) {
			custom[key] = value
			delete(meta, key)
		}
	}
	if len(custom) > 0 {
		meta["x-codebuddy"] = custom
	}
	if kind == spec.KindAgent {
		if tools, ok := meta["tools"].(string); ok {
			meta["tools"] = spec.SplitToolList(tools)
		}
	}
	raw, err := writeFrontmatter(meta, body)
	if err != nil {
		return nil, err
	}
	if kind == spec.KindAgent {
		return importNativeAgentTools(raw, "codebuddy", "tools")
	}
	return raw, nil
}
func (im Importer) importCodebuddySettings(root, path string, src config.Sources) error {
	native, found, err := readNativeJSONWithLabel[map[string]any](im, filepath.Join(root, path), path, true)
	if err != nil || !found {
		return err
	}
	for _, key := range codebuddyMapKeys(native) {
		if key == "env" || key == "apiKeyHelper" || key == "awsAuthRefresh" || key == "awsCredentialExport" || preview.CredentialKey(key) {
			delete(native, key)
			im.output().Summaryf("  ! %s: %s stays in the native file; environment and credential settings are not imported\n", path, key)
		}
	}
	if err := guardCodebuddyValues(path, native, false); err != nil {
		return err
	}
	doc := map[string]any{}
	if model, _ := native["model"].(string); model != "" {
		doc["model"] = map[string]any{"codebuddy": model}
		delete(native, "model")
	}
	settingsDir := im.importSourcePath(root, src.Settings)
	plan, level, err := im.planSettingsEffort("codebuddy", native["reasoningEffort"], settingsDir, "codebuddy.yaml")
	if err != nil {
		return err
	}
	switch plan {
	case effortPromote:
		maps.Copy(doc, settingsEffortSpec(plan, "codebuddy", "reasoningEffort", level))
		delete(native, "reasoningEffort")
	case effortGiven:
		delete(native, "reasoningEffort")
	case effortStays:
		// The leftover native keys become x-codebuddy, so a value the other
		// specs already resolve to is dropped instead of pinned there.
		if level != "" {
			others, err := im.otherSettingsSpecsFor("codebuddy", settingsDir, filepath.Join(settingsDir, "codebuddy.yaml"))
			if err != nil {
				return err
			}
			if adapters.SettingsEffort(others, "codebuddy") == level {
				delete(native, "reasoningEffort")
			}
		}
	}
	// Native permission patterns stay scoped to CodeBuddy.
	if err := im.importCodebuddyHooks(root, src, native); err != nil {
		return err
	}
	if len(native) > 0 {
		doc["x-codebuddy"] = native
	}
	if len(doc) == 0 {
		return nil
	}
	raw, err := yaml.Marshal(doc)
	if err != nil {
		return fmt.Errorf("marshal %s: %w", path, err)
	}
	dst := filepath.Join(settingsDir, "codebuddy.yaml")
	if err := im.ImportWriteFile(dst, raw, 0644); err != nil {
		return fmt.Errorf("write %s: %w", dst, err)
	}
	return nil
}

// importCodebuddyHooks writes a hook spec for each native hook group the
// shared hook fields can express, and leaves the other events in native.
func (im Importer) importCodebuddyHooks(root string, src config.Sources, native map[string]any) error {
	hooks, ok := native["hooks"].(map[string]any)
	if !ok {
		return nil
	}
	remaining := map[string]any{}
	for _, event := range codebuddyMapKeys(hooks) {
		groups, ok := hooks[event].([]any)
		if !ok || !codebuddySimpleHookGroups(event, groups) {
			remaining[event] = hooks[event]
			continue
		}
		for i, raw := range groups {
			name, hook := codebuddyHookSpec(event, i, raw)
			if err := im.WriteHookSpecFile(im.importSourcePath(root, src.Hooks), name, hook); err != nil {
				return err
			}
		}
	}
	if len(remaining) > 0 {
		native["hooks"] = remaining
	} else {
		delete(native, "hooks")
	}
	return nil
}

// codebuddyHookSpec builds the hook spec for the i-th native group of
// event, and its name.
func codebuddyHookSpec(event string, i int, raw any) (string, map[string]any) {
	group, _ := raw.(map[string]any)
	handlers, _ := group["hooks"].([]any)
	var commands []any
	decision := false
	for _, raw := range handlers {
		handler, _ := raw.(map[string]any)
		command, _ := handler["command"].(string)
		if options, inner, ok := adapters.UnwrapPortableHook(command); ok {
			command = inner
			decision = decision || slices.Contains(options, "--decision")
		}
		commands = append(commands, command)
	}
	name := fmt.Sprintf("codebuddy-%s-%d", slugify(event), i+1)
	hook := map[string]any{"name": name, "targets": []string{"codebuddy"}, "event": event, "command": commands}
	if len(commands) == 1 {
		hook["command"] = commands[0]
	}
	if first, _ := handlers[0].(map[string]any); first["type"] == "prompt" {
		delete(hook, "command")
		hook["type"], hook["prompt"] = "prompt", first["prompt"]
		if first["continueOnBlock"] == true {
			hook["continueOnBlock"] = true
		}
	}
	if decision {
		hook["decision"] = "stdout"
	}
	if matcher, ok := group["matcher"]; ok {
		hook["matcher"] = matcher
	}
	if len(handlers) > 0 {
		first, _ := handlers[0].(map[string]any)
		if timeout, ok := first["timeout"]; ok {
			hook["timeout"] = timeout
		}
	}
	return name, hook
}
func codebuddyMapKeys(m map[string]any) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	slices.Sort(out)
	return out
}
func normalizeCodebuddyMCP(servers map[string]any) {
	for _, raw := range servers {
		if server, ok := raw.(map[string]any); ok {
			custom := map[string]any{}
			for key, value := range server {
				if !slices.Contains([]string{"command", "args", "env", "url", "headers", "type"}, key) {
					custom[key] = value
					delete(server, key)
				}
			}
			if len(custom) > 0 {
				server["x-codebuddy"] = custom
			}
		}
	}
}

func codebuddySimpleHookGroups(event string, groups []any) bool {
	if !slices.Contains(codebuddy.HookEvents(), event) {
		return false
	}
	for _, raw := range groups {
		group, ok := raw.(map[string]any)
		if !ok {
			return false
		}
		for key := range group {
			if key != "hooks" && key != "matcher" {
				return false
			}
		}
		handlers, ok := group["hooks"].([]any)
		if !ok || len(handlers) == 0 {
			return false
		}
		if codebuddyPromptHandler(event, handlers) {
			continue
		}
		var timeout any
		for i, raw := range handlers {
			h, ok := raw.(map[string]any)
			if !ok || h["type"] != "command" {
				return false
			}
			command, _ := h["command"].(string)
			if command == "" {
				return false
			}
			for key := range h {
				if key != "type" && key != "command" && key != "timeout" {
					return false
				}
			}
			if i == 0 {
				timeout = h["timeout"]
			} else if timeout != h["timeout"] {
				return false
			}
		}
	}
	return true
}

// A group imports as a prompt spec only when its one handler uses the fields CodeBuddy documents.
func codebuddyPromptHandler(event string, handlers []any) bool {
	if len(handlers) != 1 || !slices.Contains(codebuddy.PromptHookEvents(), event) {
		return false
	}
	h, ok := handlers[0].(map[string]any)
	if !ok || h["type"] != "prompt" {
		return false
	}
	if prompt, _ := h["prompt"].(string); prompt == "" {
		return false
	}
	if v, ok := h["continueOnBlock"]; ok {
		if _, isBool := v.(bool); !isBool {
			return false
		}
	}
	for key := range h {
		if !slices.Contains([]string{"type", "prompt", "timeout", "continueOnBlock"}, key) {
			return false
		}
	}
	return true
}

var codebuddyReconciledFields = specFields{all: true, omitted: map[string]bool{"model": true, "allowed-tools": true}, preserve: preserveCodebuddySharedFields, scopedReconciled: true}

var codebuddyMarkdownFields = specFields{all: true, omitted: map[string]bool{"model": true, "allowed-tools": true}, preserve: preserveCodebuddySharedFields}

func preserveCodebuddySharedFields(existing, imported *yaml.Node) {
	for _, key := range []string{"model", "allowed-tools"} {
		if textedit.MappingValue(existing, key) == nil || textedit.MappingValue(imported, key) != nil {
			continue
		}
		custom := xTargetMapping(imported, "x-codebuddy")
		if textedit.MappingValue(custom, key) == nil {
			setMappingKey(custom, key, &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!null", Value: "null"})
		}
	}
}
