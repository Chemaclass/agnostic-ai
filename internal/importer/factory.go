package importer

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"strings"

	"go.yaml.in/yaml/v3"

	"github.com/chemaclass/agnostic-ai/internal/adapters/factory"
	"github.com/chemaclass/agnostic-ai/internal/adapters/header"
	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/jsonvalue"
	"github.com/chemaclass/agnostic-ai/internal/permrule"
	"github.com/chemaclass/agnostic-ai/internal/projectfs"
	"github.com/chemaclass/agnostic-ai/internal/spec"
	"github.com/chemaclass/agnostic-ai/internal/textedit"
)

const (
	factoryMainFile    = "AGENTS.md"
	factoryDroidsDir   = ".factory/droids"
	factoryCommandsDir = ".factory/commands"
	FactoryMCPFile     = ".factory/mcp.json"
	FactoryMCPKey      = "mcpServers"
	factoryHooksFile   = ".factory/hooks.json"
	// factoryLegacyHooksFile "still loads" when the current file is
	// absent (docs.factory.com/harness/hooks).
	factoryLegacyHooksFile = ".factory/hooks/hooks.json"
	factorySettingsFile    = ".factory/settings.json"
	factorySettingsSpec    = "factory"
	factoryNativeMetaKey   = "x-factory"
)

// factorySkillDirs lists sync's root skill path first, then Factory's
// own project path, "<repo>/.factory/skills/<skill-name>/SKILL.md"
// (docs.factory.com/harness/skills), which scoped skills also use.
var factorySkillDirs = []string{".agents/skills", ".factory/skills"}

// factoryDroidPortableKeys are the droid frontmatter keys that map onto
// spec fields. Every other key lands under x-factory, which the adapter
// passes through verbatim.
var factoryDroidPortableKeys = map[string]bool{
	"name": true, "description": true, "model": true, "tools": true, "mcpServers": true,
}

// factoryCommandList maps Factory's three command lists back to the
// portable permission lists. The adapter sends `ask` to
// commandDenylist, which prompts, and `deny` to commandBlocklist, which
// has no approval path.
var factoryCommandList = []struct{ native, portable string }{
	{"commandAllowlist", "allow"},
	{"commandDenylist", "ask"},
	{"commandBlocklist", "deny"},
}

// ImportFromFactory reads an existing Factory Droid CLI project and
// writes specs into the configured source directories, reversing the
// factory emit:
//
//   - `AGENTS.md` carries rules inlined in a sentinel-marked block and
//     mirrors to `.agnostic-ai/AGNOSTIC_AI.md`.
//   - `.factory/droids/*.md` becomes agents, with `Execute`, `Create`,
//     and `FetchUrl` renamed back to `Bash`, `Write`, and `WebFetch`.
//   - `.agents/skills/` and `.factory/skills/` folders become skills;
//     a `<scope>/.factory/skills/` folder keeps its scope.
//   - `.factory/skills/review-guidelines/SKILL.md` becomes review guidance.
//   - `.factory/commands/*.md` becomes commands.
//   - `.factory/mcp.json` becomes MCP specs.
//   - `.factory/hooks.json`, or the legacy `.factory/hooks/hooks.json`,
//     becomes hook specs.
//   - `.factory/settings.json` `model` and command lists become one
//     settings spec.
func (im Importer) ImportFromFactory(root string, src config.Sources) error {
	if err := im.mkdirAllSources(root, src.Rules, src.Agents, src.Skills, src.Commands, src.Hooks, src.MCPs, src.Settings); err != nil {
		return err
	}
	rules, err := im.sliceEntryPointRules(root, factoryMainFile, im.importSourcePath(root, src.Rules))
	if err != nil {
		return err
	}
	agents, err := im.importFactoryDroids(filepath.Join(root, factoryDroidsDir), im.importSourcePath(root, src.Agents))
	if err != nil {
		return err
	}
	skillsDir := im.importSourcePath(root, src.Skills)
	reviews, skip, err := im.importFactoryReview(root, src)
	if err != nil {
		return err
	}
	skills, err := im.importScopedSkillFoldersTransformed(root, factorySkillDirs, skillsDir, nil, nil, nil, skip...)
	if err != nil {
		return err
	}
	commands, err := im.importFlatMarkdownFiles(filepath.Join(root, factoryCommandsDir), im.importSourcePath(root, src.Commands), factoryCommandFields)
	if err != nil {
		return err
	}
	mcps, err := im.importJSONMCPMap("factory", filepath.Join(root, FactoryMCPFile), FactoryMCPKey, im.importSourcePath(root, src.MCPs))
	if err != nil {
		return err
	}
	hooks, hooksDisabled, err := im.importFactoryHooks(root, im.importSourcePath(root, src.Hooks))
	if err != nil {
		return err
	}
	settingsDir := im.importSourcePath(root, src.Settings)
	settings, err := im.importFactorySettings(filepath.Join(root, factorySettingsFile), settingsDir)
	if err != nil {
		return err
	}
	if hooksDisabled != nil {
		doc := map[string]any{factoryNativeMetaKey: map[string]any{factory.HooksDisabledKey: *hooksDisabled}}
		count, err := im.writeSettingsSpecWith(settingsDir, "factory-hooks", nil, doc)
		if err != nil {
			return err
		}
		settings += count
	}
	if _, err := im.MirrorMainFile(root, factoryMainFile); err != nil {
		return err
	}
	im.printImportSummary(importKindCounts{spec.KindRule: rules, spec.KindAgent: agents, spec.KindSkill: skills, spec.KindCommand: commands, spec.KindMCP: mcps, spec.KindHook: hooks, spec.KindSettings: settings, spec.KindReview: reviews}, "")
	return nil
}

func (im Importer) importFactoryReview(root string, src config.Sources) (int, []string, error) {
	access := im.Files
	cfg := im.SourceScope().Config
	rel := factory.ReviewPath(cfg)
	path := filepath.Join(root, filepath.FromSlash(rel))
	skillsDir := im.importSourcePath(root, src.Skills)
	if rel == factory.ReviewFile && cfg != nil && filepath.Clean(cfg.Outputs["factory"].SkillsDir) == filepath.Dir(filepath.Dir(filepath.FromSlash(factory.ReviewFile))) {
		if projectfs.FileExists(skillImportPath(skillsDir, factory.ReviewSkillName, im.flatSkillPaths(skillsDir, ""))) {
			return 0, nil, nil
		}
	}
	var files []string
	if filepath.Base(path) == "SKILL.md" {
		files = []string{filepath.Dir(path)}
	}
	if src.Reviews == "" {
		return 0, files, nil
	}
	data, err := access.ReadLinkedFile(path, root)
	if errors.Is(err, fs.ErrNotExist) {
		return 0, files, nil
	}
	if err != nil {
		return 0, nil, fmt.Errorf("read %s: %w", path, err)
	}
	stamped := header.Has(string(data))
	_, _, body, err := spec.SplitFrontmatter([]byte(header.Strip(string(data))))
	if err != nil {
		return 0, nil, fmt.Errorf("parse %s: %w", path, err)
	}
	if strings.TrimSpace(body) == "" {
		return 0, files, nil
	}
	reviewsDir := im.importSourcePath(root, src.Reviews)
	name := factory.ReviewSkillName
	if stamped {
		body, name, err = unsourcedFactoryReview(root, reviewsDir, body, access)
		if err != nil || body == "" {
			return 0, files, err
		}
	}
	wrote, err := im.writeReviewSpec(reviewsDir, name, "", body)
	if !wrote {
		return 0, files, err
	}
	return 1, files, err
}

func unsourcedFactoryReview(root, reviewsDir, body string, access projectfs.Access) (string, string, error) {
	bundle, err := spec.LoadBundleWithAccess(root, &config.Config{Sources: config.Sources{Reviews: reviewsDir}}, access)
	if err != nil {
		return "", "", err
	}
	var guidance []string
	for _, review := range bundle.For("factory").Reviews {
		if text := strings.TrimSpace(review.BodyFor("factory")); review.EffectiveScope() == "" && text != "" {
			guidance = append(guidance, text)
		}
	}
	body = strings.TrimSpace(body)
	if body == strings.Join(guidance, "\n\n") {
		return "", "", nil
	}
	// The native file joins review bodies with blank lines.
	body = "\n\n" + body + "\n\n"
	for _, text := range guidance {
		body = strings.Replace(body, "\n\n"+text+"\n\n", "\n\n", 1)
	}
	name := factory.ReviewSkillName
	for suffix := 2; projectfs.FileExists(filepath.Join(reviewsDir, name+".md")); suffix++ {
		name = fmt.Sprintf("%s-%d", factory.ReviewSkillName, suffix)
	}
	return strings.TrimSpace(body), name, nil
}

// importFactoryDroids writes one agent spec per `.factory/droids/*.md`.
func (im Importer) importFactoryDroids(srcDir, dstDir string) (int, error) {
	entries, err := os.ReadDir(srcDir)
	if errors.Is(err, fs.ErrNotExist) {
		return 0, nil
	}
	if err != nil {
		return 0, fmt.Errorf("read %s: %w", srcDir, err)
	}
	count := 0
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".md") {
			continue
		}
		src := filepath.Join(srcDir, e.Name())
		data, err := im.readRegular(src)
		if err != nil {
			return count, fmt.Errorf("read %s: %w", src, err)
		}
		meta, body := textedit.SplitMdcFrontmatter([]byte(header.Strip(string(data))))
		out, err := writeFrontmatter(factoryDroidSpecMeta(meta), body)
		if err != nil {
			return count, fmt.Errorf("render %s: %w", src, err)
		}
		dst := filepath.Join(dstDir, e.Name())
		if err := im.importWriteSpecMarkdown(dst, out, 0o644, factoryAgentFields); err != nil {
			return count, fmt.Errorf("write %s: %w", dst, err)
		}
		count++
	}
	return count, nil
}

// Native tool lists stay intact when any entry has no exact neutral form.
func factoryDroidSpecMeta(meta map[string]any) map[string]any {
	out := map[string]any{}
	native := map[string]any{}
	for k, v := range meta {
		switch {
		case k == "reasoningEffort":
			out["effort"] = v
		case k == "tools":
			if portable, ok := portableFactoryTools(v); ok {
				out["can"] = portable
			} else {
				native["tools"] = v
			}
		case factoryDroidPortableKeys[k]:
			out[k] = v
		default:
			native[k] = v
		}
	}
	if len(native) > 0 {
		out[factoryNativeMetaKey] = native
	}
	return out
}

func portableFactoryTools(value any) ([]string, bool) {
	return importNativeAgentCan(value, "factory")
}

// factoryHookEntry is a grouped hook entry plus Factory's per-entry
// `onFailure` and `preserveRiskLevel`. Both are `any` so a value of
// another type is skipped instead of failing the whole file.
type factoryHookEntry struct {
	groupedHookEntry
	OnFailure         any `json:"onFailure"`
	PreserveRiskLevel any `json:"preserveRiskLevel"`
}

// factoryHookGroup is a matcher group plus Factory's group-level
// `commandRegex` filter, which the spec keeps under `x-factory`.
type factoryHookGroup struct {
	Matcher      string             `json:"matcher"`
	CommandRegex any                `json:"commandRegex"`
	Hooks        []factoryHookEntry `json:"hooks"`
}

// factoryEntrySettings are the per-entry keys that split a group into
// specs, since every command in one spec shares them.
type factoryEntrySettings struct {
	onFailure    string
	preserveRisk bool
	timeout      int
}

// importFactoryHooks reads `.factory/hooks.json`, falling back to the
// legacy `.factory/hooks/hooks.json`, and writes one hook spec per
// consecutive run of commands with the same entry settings. Reading
// one file keeps a project that carries both from importing every hook
// twice. `onFailure: "block"` becomes the portable `failClosed: true`;
// another `onFailure` value and `preserveRiskLevel` stay under
// `x-factory`, which sync writes back.
func (im Importer) importFactoryHooks(root, dstDir string) (int, *bool, error) {
	src := filepath.Join(root, factoryHooksFile)
	if _, err := os.Stat(src); errors.Is(err, fs.ErrNotExist) {
		src = filepath.Join(root, factoryLegacyHooksFile)
	}
	byEvent, disabled, err := readFactoryHookDocument(im, src)
	if err != nil {
		return 0, nil, err
	}
	count := 0
	for _, event := range sortedHookEvents(byEvent) {
		for groupIndex, g := range byEvent[event] {
			regex, _ := g.CommandRegex.(string)
			type hookRun struct {
				settings factoryEntrySettings
				entries  []groupedHookEntry
			}
			var runs []hookRun
			for _, h := range g.Hooks {
				k := factoryEntrySettings{timeout: h.Timeout}
				k.onFailure, _ = h.OnFailure.(string)
				k.preserveRisk, _ = h.PreserveRiskLevel.(bool)
				if len(runs) == 0 || runs[len(runs)-1].settings != k {
					runs = append(runs, hookRun{settings: k})
				}
				last := &runs[len(runs)-1]
				last.entries = append(last.entries, h.groupedHookEntry)
			}
			for runIndex, run := range runs {
				extra, salt := factoryHookExtra(regex, run.settings)
				prefix := fmt.Sprintf("factory-%09d-%09d-", groupIndex, runIndex)
				n, err := im.writeGroupedHookSpecWithPrefix(dstDir, "factory", event, g.Matcher, prefix, salt, run.entries, extra)
				if err != nil {
					return count, nil, err
				}
				count += n
			}
		}
	}
	return count, disabled, nil
}

func readFactoryHookDocument(im Importer, path string) (map[string][]factoryHookGroup, *bool, error) {
	top, found, err := readNativeJSONWithImporter[map[string]json.RawMessage](im, path, true)
	if err != nil || !found {
		return nil, nil, err
	}
	var disabled *bool
	if raw, ok := top[factory.HooksDisabledKey]; ok {
		if err := json.Unmarshal(raw, &disabled); err != nil {
			return nil, nil, fmt.Errorf("parse %s: %s: %w", path, factory.HooksDisabledKey, err)
		}
		delete(top, factory.HooksDisabledKey)
	}
	events := map[string][]factoryHookGroup{}
	if raw, ok := top["hooks"]; ok && bytes.HasPrefix(bytes.TrimSpace(raw), []byte("{")) {
		if err := json.Unmarshal(raw, &events); err != nil {
			return nil, nil, fmt.Errorf("parse %s: %w", path, err)
		}
		return events, disabled, nil
	}
	for event, raw := range top {
		var groups []factoryHookGroup
		if err := json.Unmarshal(raw, &groups); err != nil {
			return nil, nil, fmt.Errorf("parse %s: %s: %w", path, event, err)
		}
		events[event] = groups
	}
	return events, disabled, nil
}

// factoryHookExtra is the spec's Factory-only keys for one group's
// commandRegex and entry settings, and the salt that keeps its name
// apart from a spec split from the same group. Default settings add no salt.
func factoryHookExtra(regex string, k factoryEntrySettings) (map[string]any, string) {
	native := map[string]any{}
	extra := map[string]any{}
	var salt []string
	if regex != "" {
		native["commandRegex"] = regex
		salt = append(salt, "commandRegex="+regex)
	}
	switch k.onFailure {
	case "":
	case "block":
		extra["failClosed"] = true
	default:
		native["onFailure"] = k.onFailure
	}
	if k.preserveRisk {
		native["preserveRiskLevel"] = true
	}
	if k != (factoryEntrySettings{}) {
		salt = append(salt, fmt.Sprintf("onFailure=%s preserveRiskLevel=%t timeout=%d", k.onFailure, k.preserveRisk, k.timeout))
	}
	if len(native) > 0 {
		extra[factoryNativeMetaKey] = native
	}
	if len(extra) == 0 {
		extra = nil
	}
	return extra, strings.Join(salt, " ")
}

// importFactorySettings reads `model`, `reasoningEffort`, and the three
// command lists from `.factory/settings.json` into one settings spec. Other keys stay in
// the file, which sync merges into rather than replaces.
func (im Importer) importFactorySettings(src, dstDir string) (int, error) {
	native, found, err := readNativeJSONWithImporter[map[string]any](im, src, true)
	if err != nil || !found {
		return 0, err
	}
	doc := map[string]any{}
	if model, _ := native["model"].(string); model != "" {
		doc["model"] = targetModel("factory", model)
	}
	permissions := map[string][]string{}
	for _, list := range factoryCommandList {
		for _, pattern := range jsonvalue.StringSlice(native[list.native]) {
			permissions[list.portable] = permrule.AppendUnique(permissions[list.portable], importNeutralPermissionRule(portableFactoryCommand(pattern)))
		}
	}
	if len(permissions) > 0 {
		doc["permissions"] = permissions
	}
	plan, level, err := im.planSettingsEffort("factory", native["reasoningEffort"], dstDir, factorySettingsSpec+".yaml")
	if err != nil {
		return 0, err
	}
	maps.Copy(doc, settingsEffortSpec(plan, "factory", "reasoningEffort", level))
	if len(doc) == 0 {
		return 0, nil
	}
	raw, err := yaml.Marshal(doc)
	if err != nil {
		return 0, fmt.Errorf("marshal settings from %s: %w", src, err)
	}
	dst := filepath.Join(dstDir, factorySettingsSpec+".yaml")
	if err := im.ImportWriteFile(dst, raw, 0o644); err != nil {
		return 0, fmt.Errorf("write %s: %w", dst, err)
	}
	return 1, nil
}

// portableFactoryCommand turns a shell-command pattern into a Bash
// rule. The adapter writes a portable prefix rule `Bash(x:*)` as
// `x *`, so a trailing ` *` reads back as the prefix form.
func portableFactoryCommand(pattern string) string {
	if prefix, ok := strings.CutSuffix(pattern, " *"); ok && prefix != "" {
		return "Bash(" + prefix + ":*)"
	}
	return "Bash(" + pattern + ")"
}

func NormalizeFactoryMCPEntry(server map[string]any) {
	tools, present := server["enabledTools"]
	if !present {
		return
	}
	native, ok := server[factoryNativeMetaKey].(map[string]any)
	if !ok {
		native = map[string]any{}
	}
	native["enabledTools"] = tools
	server[factoryNativeMetaKey] = native
	delete(server, "enabledTools")
}
