package cli

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/chemaclass/agnostic-ai/internal/adapters"
	"github.com/chemaclass/agnostic-ai/internal/adapters/goose"
	"github.com/chemaclass/agnostic-ai/internal/adapters/header"
	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/preview"
	"github.com/chemaclass/agnostic-ai/internal/projectfs"
	"github.com/chemaclass/agnostic-ai/internal/spec"
)

const (
	// gooseMainFile is the entry point Goose reads at the project root,
	// and the file `sync` inlines rule bodies into by default.
	gooseMainFile = "AGENTS.md"
	// gooseHintsFile is Goose's older concatenated hints document. It is
	// opt-in on the emit side (`outputs.goose.rules-file`), so it is read
	// only when AGENTS.md carried no rules.
	gooseHintsFile = ".goosehints"
	// gooseAgentsDir is Goose's project-agent path: "Project agents are
	// available when goose is working in that project: `<project>/
	// .agents/agents/`" (documentation/docs/guides/context-engineering/
	// custom-agents.md). OpenHands reads the same tree.
	gooseAgentsDir = ".agents/agents"
	// gooseSkillsDir is the cross-tool skills tree Goose calls "the
	// recommended standard", shared byte-for-byte with codex, amp, zed,
	// and crush.
	gooseSkillsDir = ".agents/skills"
	// goosePluginsDir holds Open Plugins packages: "Project plugin |
	// `<project>/.agents/plugins/<plugin-name>/`" (plugins.md). Each
	// package may carry a `skills/` directory, a `hooks/hooks.json`, or
	// both.
	goosePluginsDir = ".agents/plugins"
	// gooseReviewFile preserves import of review guidance from before Goose 1.60.
	gooseReviewFile = ".agents/REVIEW.md"
	// rootReviewSpecName is the filename a root review file imports to,
	// from goose or cursor. The spec itself is target-neutral, so it is
	// not named after a tool: every review-capable target emits it on
	// the next sync.
	rootReviewSpecName = "review"
)

// importFromGoose reads an existing Block Goose project and writes specs
// into the configured source directories, including legacy review guidance:
//
//   - `AGENTS.md` carries rule bodies inlined in a sentinel-marked
//     `## Rules` block (Goose has no per-rule directory); each
//     `### <name>` child becomes a rule. The same file mirrors to
//     `.agnostic-ai/AGNOSTIC_AI.md`. A project that opted into
//     `.goosehints` instead falls back to that document, read the same
//     way, when AGENTS.md held no rules.
//   - `.agents/agents/*.md` reconstructs project agents byte-for-byte
//     minus the provenance header, so `description` and `model`
//     round-trip untouched.
//   - `.agents/skills/<name>/SKILL.md` folders reconstruct skills, with
//     bundled sibling assets copied byte-for-byte.
//   - `.agents/plugins/<name>/` packages contribute both components a
//     plugin may carry: `skills/<name>/SKILL.md` folders and
//     `hooks/hooks.json` matcher groups. See importGoosePlugins.
//   - `outputs.goose.mcp-file` opts into reading a plugin's stdio MCP servers.
//   - Legacy `.agents/REVIEW.md` reconstructs one portable review spec.
//
// Only root rules and legacy review guidance are read back. Scoped files
// remain available for manual reuse.
func importFromGoose(root string, src config.Sources, access projectfs.Access) error {
	im := importer{files: access}
	if err := im.mkdirAllSources(root, src.Rules, src.Agents, src.Skills, src.Hooks, src.Reviews, src.MCPs); err != nil {
		return err
	}
	rules, err := importGooseRules(root, importSourcePath(root, src.Rules), access)
	if err != nil {
		return err
	}
	agents, err := im.importFlatMarkdownFiles(filepath.Join(root, gooseAgentsDir), importSourcePath(root, src.Agents), gooseAgentFields)
	if err != nil {
		return err
	}
	skills, err := im.importSkillFolders(root, filepath.Join(root, gooseSkillsDir), importSourcePath(root, src.Skills))
	if err != nil {
		return err
	}
	pluginSkills, hooks, err := im.importGoosePlugins(root, src)
	if err != nil {
		return err
	}
	mcps, err := importGooseMCP(root, src, access)
	if err != nil {
		return err
	}
	reviews, err := im.importGooseReview(root, importSourcePath(root, src.Reviews))
	if err != nil {
		return err
	}
	if _, err := mirrorMainFileWithAccess(root, gooseMainFile, access); err != nil {
		return err
	}
	printImportSummary(importKindCounts{spec.KindRule: rules, spec.KindAgent: agents, spec.KindSkill: skills + pluginSkills, spec.KindHook: hooks, spec.KindReview: reviews, spec.KindMCP: mcps}, "")
	return nil
}

func importGooseMCP(root string, src config.Sources, access projectfs.Access) (int, error) {
	im := importer{files: access}
	path, plugin, err := goose.ProjectMCPPath(importHookConfig)
	if err != nil || path == "" || src.MCPs == "" {
		return 0, err
	}
	if !gooseEnabled(im.gooseSettingsLayers(root), filepath.Base(plugin)) {
		importRunOutput().Keptf("skipping MCP servers from disabled Goose plugin %s\n", plugin)
		return 0, nil
	}
	manifest, err := goose.MCPExcludingManifestWithAccess(root, plugin, access)
	if err != nil {
		return 0, err
	}
	if manifest != "" {
		importRunOutput().Keptf("skipping Goose MCP servers in %s because %s sets exclusive paths that omit it\n", path, manifest)
		return 0, nil
	}
	path = filepath.Join(root, path)
	data, err := access.ReadLinkedFile(path, root)
	if errors.Is(err, fs.ErrNotExist) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	var doc struct {
		Servers map[string]any `json:"mcpServers"`
	}
	if err := json.Unmarshal(data, &doc); err != nil {
		return 0, fmt.Errorf("parse %s: %w", path, err)
	}
	for _, name := range slices.Sorted(maps.Keys(doc.Servers)) {
		server, _ := doc.Servers[name].(map[string]any)
		command, _ := server["command"].(string)
		if strings.TrimSpace(command) == "" {
			return 0, fmt.Errorf("%s: Goose MCP server %q requires a command", path, name)
		}
		if err := validateGooseMCPFields(server); err != nil {
			return 0, fmt.Errorf("%s: Goose MCP server %q: %w", path, name, err)
		}
	}
	skip, err := skipAppliedPackMCPs(path, "mcpServers", data)
	if err != nil {
		return 0, err
	}
	maps.DeleteFunc(doc.Servers, func(name string, _ any) bool { return skip[name] })
	return im.writeMCPYAMLs("goose", doc.Servers, importSourcePath(root, src.MCPs))
}

var goosePluginRootPath = regexp.MustCompile(`^\$\$\{PLUGIN_ROOT\}/[A-Za-z0-9._/-]*$`)

func gooseMCPPathValue(key, value string) bool {
	return goosePluginRootPath.MatchString(value) && !preview.CredentialKey(key) && !preview.CredentialDetected(value)
}

func validateGooseMCPFields(server map[string]any) error {
	if raw, present := server["args"]; present {
		args, ok := raw.([]any)
		if !ok || slices.ContainsFunc(args, func(arg any) bool {
			_, ok := arg.(string)
			return !ok
		}) {
			return errors.New("args must be a list of strings")
		}
	}
	if raw, present := server["env"]; present {
		env, ok := raw.(map[string]any)
		if !ok {
			return errors.New("env must be an object with string values")
		}
		for _, value := range env {
			if _, ok := value.(string); !ok {
				return errors.New("env must be an object with string values")
			}
		}
	}
	if cwd := server["cwd"]; cwd != nil {
		if _, ok := cwd.(string); !ok {
			return errors.New("cwd must be a string")
		}
	}
	return nil
}

// importGooseRules reads rule bodies from `AGENTS.md`, falling back to
// `.goosehints` when that file carried none. Both are read by the same
// H2 slicer: the root hints document is a merged document with the same
// `## Rules` / `### <name>` shape, and a hand-authored one with no
// headings still imports as a single rule.
//
// The fallback is one-way rather than additive on purpose. With the
// `outputs.goose.rules-file` opt-in set, sync writes the same rule
// bodies to both files, so reading both would import every rule twice
// and report a doubled count.
func importGooseRules(root, dstDir string, access projectfs.Access) (int, error) {
	// With the `outputs.goose.rules-file` opt-in set, sync writes the
	// rule bodies to `.goosehints` and leaves AGENTS.md a pointer body
	// with no sentinel, which imports nothing and falls through (#894).
	rules, err := sliceEntryPointRulesWithAccess(root, gooseMainFile, dstDir, access)
	if err != nil || rules > 0 {
		return rules, err
	}
	return sliceMainFileByH2WithAccess(root, gooseHintsFile, dstDir, access)
}

// importGoosePlugins walks `.agents/plugins/` and imports each package's
// components: skill folders under `<plugin>/skills/` and hook groups
// from `<plugin>/hooks/hooks.json`. Returns the skill and hook counts.
// A missing plugins directory imports nothing.
//
// Every enabled plugin is read, not just the `agnostic-ai` one this
// tool writes. A hand-installed package is exactly the configuration a
// migrating project wants picked up, and `outputs.goose.hooks-file` can
// point the emit side at any plugin root already. A plugin listed in
// `disabledPlugins` is skipped, because Goose loads neither its skills
// nor its hooks and importing them would switch them on.
func (im importer) importGoosePlugins(root string, src config.Sources) (skills, hooks int, err error) {
	dir := filepath.Join(root, filepath.FromSlash(goosePluginsDir))
	entries, err := os.ReadDir(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return 0, 0, nil
	}
	if err != nil {
		return 0, 0, fmt.Errorf("read %s: %w", dir, err)
	}
	layers := im.gooseSettingsLayers(root)
	for _, e := range entries {
		if !e.IsDir() || isPackagesDir(e.Name()) {
			continue
		}
		if !gooseEnabled(layers, e.Name()) {
			importRunOutput().Keptf("skipping disabled Goose plugin %s\n", e.Name())
			continue
		}
		plugin := filepath.Join(dir, e.Name())
		n, err := im.importSkillFolders(root, filepath.Join(plugin, "skills"), importSourcePath(root, src.Skills))
		if err != nil {
			return skills, hooks, err
		}
		skills += n
		warnRoot := gooseSyncPluginRoot()
		if filepath.Clean(plugin) == filepath.Clean(filepath.Join(root, filepath.FromSlash(warnRoot))) {
			warnRoot = ""
		}
		n, err = im.importGooseHooks(filepath.Join(plugin, "hooks", "hooks.json"), importSourcePath(root, src.Hooks), warnRoot)
		if err != nil {
			return skills, hooks, err
		}
		hooks += n
	}
	return skills, hooks, nil
}

// gooseHookEntry is one command inside a matcher group. Goose adds
// `on_failure` to the shared `{type, command, timeout}` object, its
// PreToolUse failure policy.
type gooseHookEntry struct {
	groupedHookEntry
	OnFailure string `json:"on_failure"`
}

// gooseHookGroup mirrors one `{matcher, hooks: [...]}` object inside
// `hooks.<EventName>`.
type gooseHookGroup struct {
	Matcher string           `json:"matcher"`
	Hooks   []gooseHookEntry `json:"hooks"`
}

// importGooseHooks reads one plugin's `hooks/hooks.json` and writes one
// yaml per matcher group into dstDir. No-op when the file or its `hooks`
// key is absent.
//
// `timeout` and `on_failure` are per-command in the file and per-spec
// here, so a group splits into one spec per distinct pair, in first-seen
// order. The emit side merges same-event-same-matcher specs back into
// one group, so the split survives a second round-trip. A command that
// uses `$PLUGIN_ROOT` or `${PLUGIN_ROOT}` warns when it is written
// anywhere but the plugin that sync emits to (warnRoot is empty then):
// the emitted plugin has no `scripts/`.
func (im importer) importGooseHooks(src, dstDir, warnRoot string) (int, error) {
	doc, found, err := readNativeJSONWithImporter[struct {
		Hooks map[string][]gooseHookGroup `json:"hooks"`
	}](im, src, false)
	if err != nil || !found {
		return 0, err
	}
	count := 0
	for _, event := range sortedHookEvents(doc.Hooks) {
		for _, g := range doc.Hooks[event] {
			type settings struct {
				timeout   int
				onFailure string
			}
			var order []settings
			bySettings := map[settings][]groupedHookEntry{}
			for _, h := range g.Hooks {
				if warnRoot != "" && usesPluginRoot(h.Command) && writtenGooseCommand(event, g.Matcher, h) {
					importRunOutput().Keptf("Goose hook %q uses PLUGIN_ROOT: copy the plugin's scripts into %s or the command cannot run\n", h.Command, warnRoot)
				}
				k := settings{h.Timeout, h.OnFailure}
				if _, seen := bySettings[k]; !seen {
					order = append(order, k)
				}
				bySettings[k] = append(bySettings[k], h.groupedHookEntry)
			}
			for _, k := range order {
				salt := ""
				if k != (settings{}) {
					salt = fmt.Sprintf("timeout=%d on_failure=%s", k.timeout, k.onFailure)
				}
				var extra map[string]any
				if k.onFailure != "" {
					extra = map[string]any{"x-goose": map[string]any{"on_failure": k.onFailure}}
				}
				n, err := im.writeGroupedHookSpecSalted(dstDir, "goose", event, g.Matcher, salt, bySettings[k], extra)
				if err != nil {
					return count, err
				}
				count += n
			}
		}
	}
	return count, nil
}

// importGooseReview reads the legacy root `.agents/REVIEW.md` and writes one
// review spec into dstDir. Legacy files hold a plain body with no frontmatter,
// so the spec carries only a name.
// No-op when the file is absent or holds nothing but the provenance
// header.
func (im importer) importGooseReview(root, dstDir string) (int, error) {
	src := filepath.Join(root, filepath.FromSlash(gooseReviewFile))
	data, err := im.readRegular(src)
	if errors.Is(err, fs.ErrNotExist) {
		return 0, nil
	}
	if err != nil {
		return 0, fmt.Errorf("read %s: %w", src, err)
	}
	body := strings.TrimSpace(header.Strip(string(data)))
	if body == "" {
		return 0, nil
	}
	out := filepath.Join(dstDir, rootReviewSpecName+".md")
	if err := im.writeRule(out, rootReviewSpecName, body); err != nil {
		return 0, err
	}
	return 1, nil
}

// usesPluginRoot reports whether a command refers to the plugin
// directory through either spelling Goose expands.
func usesPluginRoot(command string) bool {
	return strings.Contains(command, "${PLUGIN_ROOT}") || strings.Contains(command, "$PLUGIN_ROOT")
}

// Keep warnings limited to commands the grouped writer will import.
func writtenGooseCommand(event, matcher string, h gooseHookEntry) bool {
	if h.Type != "" && h.Type != "command" {
		return false
	}
	command := adapters.StripHookTargetExport(h.Command, "goose")
	return command != "" && !importLocal.dropsHookCommand("goose", event, matcher, command)
}

// gooseSyncPluginRoot is the root-relative plugin directory sync writes
// to, which follows `outputs.goose.hooks-file`.
func gooseSyncPluginRoot() string {
	cfg := importHookConfig
	if cfg == nil {
		cfg = &config.Config{}
	}
	return goose.PluginRoot(cfg)
}
