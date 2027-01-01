// Package opencode emits configs for the OpenCode (SST) CLI.
//
// The root `AGENTS.md` entry-point is written centrally by `sync` as a
// slim pointer to the source specs, with every rule body inlined under
// a sentinel-marked block (one body shared with codex, amp, warp, and
// the other AGENTS.md consumers, so the write dedupes). That path is
// the one named in OpenCode's Rules reference, which documents an
// upward walk from the current directory for `AGENTS.md` and
// `CLAUDE.md`, and the vendor's own source file
// `packages/core/src/instruction-context.ts` on branch `dev` walks with
// `fs.up({ targets: ["AGENTS.md"] })`. Until #623 the entry point sat at
// `.opencode/AGENTS.md`, which no vendor doc or code path names, so
// rules reached OpenCode only when another AGENTS.md target happened
// to be enabled too. A managed leftover there is swept on sync.
//
// When `outputs.opencode.rules-file` is set, this adapter instead
// writes the legacy concatenated layout at that path so users on older
// workflows keep their behavior.
//
// Agents emit natively as subagent definitions at
// `.opencode/agents/<name>.md` (frontmatter `description`, `mode`,
// `model`, `temperature`, `permission`; V2 files move `temperature`
// under `request.body`). Skills emit natively as one
// folder per skill at `.opencode/skills/<name>/SKILL.md` with bundled
// assets; `outputs.opencode.emit-skills-as-commands: true` additionally
// writes the command form. Command specs emit at
// `.opencode/commands/<name>.md`.
// Settings specs merge their last non-empty `model` into the project
// `opencode.json` file without replacing unrelated native keys. With
// `memory.personal: repo`, that file also allows the personal memory
// store under `permission.external_directory`, since OpenCode V1 asks
// before a tool touches a path outside the project. V2 allows external
// directories by default; an explicit native permissions rule can ask.
// Restricted agents replay its legacy permission map and ordered native
// V2 permissions array before applying their tool list.
//
// Hooks emit V1 plugin functions by default. A hook selects native V2
// tool callbacks with x-opencode.plugin-api: v2. Plugin code cannot be
// imported back into specs.
//
// Sync enforces the portable skill name format before writing OpenCode output.
package opencode

import (
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/chemaclass/agnostic-ai/internal/adapters/internal/emit"
	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/filealias"
	"github.com/chemaclass/agnostic-ai/internal/projectfs"
	"github.com/chemaclass/agnostic-ai/internal/spec"
)

const (
	target              = "opencode"
	defaultAgentsDir    = ".opencode/agents"
	defaultSkillsDir    = ".opencode/skills"
	defaultCommandsDir  = ".opencode/commands"
	defaultMCPFile      = "opencode.json"
	skillFilenamePrefix = "skill-"
	opencodeSchemaURL   = "https://opencode.ai/config.json"
	// legacyEntryPointFile is the pre-#623 entry-point default. OpenCode
	// walks up for files named exactly `AGENTS.md` and never opens a
	// `.opencode/` copy, so sync moved the write to the root file and
	// sweeps a managed leftover here (same treatment codex gives its
	// v0.26..v0.42 `.codex/skills/` tree).
	legacyEntryPointFile = ".opencode/AGENTS.md"
)

// ProjectConfigFiles lists project files in the order OpenCode merges them.
func ProjectConfigFiles() []string {
	return []string{defaultMCPFile, "opencode.jsonc", ".opencode/opencode.json", ".opencode/opencode.jsonc"}
}

func warnLaterConfigs(sess *emit.Session, path string) {
	if sess.IsCapturing() || sess.IsUnmanaged(path) {
		return
	}
	files := ProjectConfigFiles()
	output := filepath.ToSlash(config.ProjectPathKey(".", path))
	index := slices.Index(files, output)
	if index < 0 {
		return
	}
	for _, later := range files[index+1:] {
		if projectfs.RegularFileInsideWithAccess(".", later, sess.ProjectFileAccess()) && filealias.ResolvedPath(later) != filealias.ResolvedPath(path) {
			sess.Notes().Warnf("! opencode: %s takes precedence over %s for shared settings. Remove duplicate settings from %s to use the synced values.\n", later, output, later)
		}
	}
}

// commandFrontmatterKeys names the only frontmatter keys OpenCode reads
// from a custom command file. Anything else in the spec is dropped so
// internal-only fields (globs, tools, ...) do not leak.
var commandFrontmatterKeys = []string{"description", "agent", "model", "subtask", "subagent"}

var caps = emit.Capabilities{
	ClaudeSyntax: emit.ClaudeSyntaxSupport{
		Commands: []spec.ClaudeSyntax{spec.ClaudeShell, spec.ClaudeArguments, spec.ClaudePositional},
	},
	CommandFields: emit.CommandFieldCoverage{Dropped: []string{"allowed-tools", "argument-hint"}},
	Target:        target,
	Supports:      []spec.Kind{spec.KindAgent, spec.KindSkill, spec.KindRule, spec.KindMCP, spec.KindCommand, spec.KindSettings, spec.KindHook},
	AgentFields:   []string{"maxTurns"},
	// OpenCode names a model as provider/model, so a bare Claude name never loads.
	ForeignClaudeModels: emit.ClaudeModelNames,
	Scope:               emit.ScopeCapabilities{Document: "AGENTS.md"},
}

func capabilities(cfg *config.Config) emit.Capabilities {
	coverage := caps
	coverage.SkillFields.Markdown = (Adapter{}).SkillMarkdown
	if emit.EmitSkillsAsCommands(cfg, target) {
		coverage.SkillFields.AdditionalFields = func(skill spec.Entry) map[string]any {
			fields, _ := commandMeta(skill)
			return fields
		}
	}
	return coverage
}

// The portable skill name format also applies to Zed.
var skillNameRule = emit.NameRule{
	Pattern: regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`),
	MaxLen:  64,
	Rule:    "contain 1-64 lowercase letters or digits with single hyphen separators",
}

// Adapter emits OpenCode configs.
type Adapter struct{}

// New returns an OpenCode adapter.
func New() *Adapter { return &Adapter{} }

// Name returns the target identifier.
func (Adapter) Name() string { return target }

func (Adapter) DefaultEntryPointPath() string { return "AGENTS.md" }

func (Adapter) Capabilities() []spec.Kind { return caps.Supports }

func (Adapter) ClaudeSyntaxSupport() emit.ClaudeSyntaxSupport { return caps.ClaudeSyntax }

func (Adapter) WritesRulesFile() bool { return true }

func (Adapter) InlinesRulesIntoEntryPoint() bool { return true }

var specVariablePaths = emit.VariablePaths{
	SkillsDir:   defaultSkillsDir,
	AgentsDir:   defaultAgentsDir,
	CommandsDir: defaultCommandsDir,
	MCPFile:     defaultMCPFile,
}

func (Adapter) MCPTransports() emit.MCPTransports {
	return emit.MCPTransports{NoWebSocket: true, OffSwitchOnly: true}
}

func (Adapter) SpecVariablePaths() *emit.VariablePaths { return &specVariablePaths }

func (Adapter) CommandFieldCoverage() emit.CommandFieldCoverage { return caps.CommandFields }

func (Adapter) ScopeCapabilities() emit.ScopeCapabilities { return caps.Scope }

func (Adapter) RendersSpecFile(e spec.Entry, cfg *config.Config, _ string) bool {
	if e.Kind != spec.KindSettings {
		return true
	}
	settings := emit.WithoutForeignClaudeModels(capabilities(cfg), spec.Bundle{Settings: []spec.Entry{e}}).Settings
	permissions, _ := buildPermissions(settings, emit.DiscardNotes)
	return emit.DiscardNotes.SettingsModel(settings, target) != "" || len(permissions) > 0 || len(emit.SettingsCustomKeys(settings, target, permissionKey)) > 0
}

// ForeignClaudeModels lists the Claude model names the agent `model` key cannot load.
func (Adapter) ForeignClaudeModels() []string { return caps.ForeignClaudeModels }

// RefuseSpecs rejects a skill name OpenCode does not load.
func (Adapter) RefuseSpecs(b spec.Bundle, _ *config.Config) error {
	return emit.ValidateNames(b.Skills, target, "skill", skillNameRule)
}

// Emit writes one native agent definition per agent, one native skill
// folder per skill (plus the command form when opted in), one command
// file per command spec, one plugin module per hook spec,
// `opencode.json` for MCP servers, and—when opted in via
// outputs.opencode.rules-file—a legacy concatenated rules document. The root `AGENTS.md` entry-point is written by `sync`, not
// here; this Emit only sweeps the stale `.opencode/AGENTS.md` a
// pre-#623 sync left behind.
func (Adapter) Emit(sess *emit.Session, b spec.Bundle, cfg *config.Config, dryRun bool) error {
	coverage := capabilities(cfg)
	if err := emit.ReportUnsupported(coverage, b, cfg.OnUnsupported, sess); err != nil {
		return err
	}
	if err := validateMCPOwners(b.MCPs, b.Settings); err != nil {
		return err
	}
	if err := reportPermissionWidening(b.Settings, cfg.OnUnsupported, sess.Notes()); err != nil {
		return err
	}
	b = emit.WithoutForeignClaudeModels(coverage, b)
	if err := (Adapter{}).RefuseSpecs(b, cfg); err != nil {
		return err
	}
	hooks, err := prepareHooks(b.Hooks)
	if err != nil {
		return err
	}
	if err := sweepLegacyEntryPoint(sess, cfg, dryRun); err != nil {
		return err
	}

	path := emit.OutputMCPFile(cfg, target, defaultMCPFile)
	directories, err := memoryDirectoryRules(sess, cfg, path, dryRun)
	if err != nil {
		return err
	}
	handoff, handoffKept, err := sess.HandoffAccess(cfg, path, configKinds, target, "permission.external_directory", handoffGrantFormat, dryRun)
	if err != nil {
		return err
	}
	if handoff != "" {
		directories = append(directories, handoff+handoffGrantGlob)
	}
	kept := make([]string, len(handoffKept))
	for i, dir := range handoffKept {
		kept[i] = dir + handoffGrantGlob
	}
	commandsDir := emit.OutputCommandsDir(cfg, target, defaultCommandsDir)
	if err := emitCommands(sess, b.Commands, commandsDir, dryRun); err != nil {
		return err
	}
	if err := hooks.emit(sess, emit.OutputHooksDir(cfg, target, defaultPluginsDir), dryRun); err != nil {
		return err
	}
	skillsDir := emit.OutputSkillsDir(cfg, target, defaultSkillsDir)
	if err := sess.WriteScopedSkillFoldersWith(b.Skills, skillsDir, dryRun, (Adapter{}).SkillMarkdown); err != nil {
		return err
	}
	if emit.EmitSkillsAsCommands(cfg, target) {
		if err := emitSkillCommands(sess, b.Skills, commandsDir, skillsDir, dryRun); err != nil {
			return err
		}
	}
	if err := sess.EmitLegacyRulesFile(b, cfg, target, emit.MergedOpts{Title: "AGENTS.md"}, dryRun); err != nil {
		return err
	}
	memory, err := sess.MemoryIndexPaths(cfg, path, configKinds, target)
	if err != nil {
		return err
	}
	sess.WatchPlannedFile(path)
	if err := emitProjectConfig(sess, b.MCPs, b.Settings, memory, directories, kept, path, dryRun); err != nil {
		return err
	}
	if len(b.Agents) == 0 {
		return nil
	}
	// Agents go last: a restricted agent repeats the project permission
	// as opencode.json now holds it, hand-written keys included.
	project, err := readProjectPermission(sess, path, dryRun)
	if err != nil {
		return err
	}
	unread := slices.DeleteFunc(ProjectConfigFiles(), func(file string) bool {
		return file == filepath.ToSlash(filepath.Clean(path))
	})
	project.executeBlockers = executeBlockers(unread)
	for _, server := range b.MCPs {
		project.servers = append(project.servers, server.Name)
	}
	return emitAgents(sess, b.Agents, emit.OutputAgentsDir(cfg, target, defaultAgentsDir), project, dryRun)
}

// sweepLegacyEntryPoint removes the agnostic-ai-managed entry-point a
// pre-#623 sync left at `.opencode/AGENTS.md`, now that the write moved
// to the root `AGENTS.md` OpenCode actually walks up for. Files without
// the provenance header are hand-authored and stay. The sweep is
// skipped when the user pointed the entry-point
// (`outputs.opencode.file`) or the legacy concatenated rules document
// (`outputs.opencode.rules-file`) back at that path, since then it is a
// live write rather than a leftover.
func sweepLegacyEntryPoint(sess *emit.Session, cfg *config.Config, dryRun bool) error {
	if emit.EntryPointPath(cfg, target) == legacyEntryPointFile {
		return nil
	}
	if emit.OutputRulesFile(cfg, target, "") == legacyEntryPointFile {
		return nil
	}
	return sess.RemoveGenerated(legacyEntryPointFile, dryRun)
}

// Native V2 MCP settings claim servers individually inside mcp.servers.
func emitProjectConfig(sess *emit.Session, mcps, settings []spec.Entry, memory, directories, kept []string, path string, dryRun bool) error {
	permissions, dropped := buildPermissions(settings, sess.Notes())
	sess.Notes().FieldNoOp(target, spec.KindSettings, "permissions", dropped, permissionUnmappableReason)
	// An `x-opencode` block on a settings spec carries the keys this
	// adapter does not model into the same write, and is reason enough
	// to write the file on its own. `permission` is excluded:
	// buildPermissions already merges that one tool by tool and spec
	// by spec, so a native tool key wins over a translated rule for
	// the same tool while a sibling spec's rules for other tools stay.
	// The general key-by-key merge cannot express that (#949, #966).
	// The block is read twice, once to decide whether the file is
	// written at all and once to merge it in.
	custom := emit.SettingsCustomKeys(settings, target, permissionKey)
	if len(mcps) == 0 && len(permissions) == 0 && len(custom) == 0 && len(memory) == 0 && len(directories) == 0 && sess.Notes().SettingsModel(settings, target) == "" {
		return nil
	}
	warnLaterConfigs(sess, path)
	keys := map[string]any{"$schema": opencodeSchemaURL}
	if len(mcps) > 0 {
		keys["mcp"] = buildMCPMap(mcps)
	}
	if model := sess.Notes().SettingsModel(settings, target); model != "" {
		keys["model"] = model
	}
	if len(permissions) > 0 {
		keys[permissionKey] = permissions
	}
	sess.Notes().MergeSettingsCustomKeys(keys, settings, target, permissionKey)
	if len(memory) > 0 {
		// The merge replaces the whole array, so the user's entries and
		// any x-opencode instructions ride along, and sync claims only
		// the indexes it adds. Ownership wraps last, after that merge.
		list := sess.WithoutStalePersonalIndexes(path, sess.ExistingStrings(path, "instructions", dryRun), memory)
		if custom, ok := keys["instructions"].([]any); ok {
			for _, v := range custom {
				if s, ok := v.(string); ok && !slices.Contains(list, s) {
					list = append(list, s)
				}
			}
		}
		added := sess.StillClaimedItems(path, []string{"instructions"}, memory)
		for _, index := range memory {
			if !slices.Contains(list, index) {
				list = append(list, index)
				if !slices.Contains(added, index) {
					added = append(added, index)
				}
			}
		}
		keys["instructions"] = emit.ClaimedJSONItems(list, added)
	}
	nested, err := mergeExternalDirectories(sess, keys, settings, path, directories, kept, dryRun)
	if err != nil {
		return err
	}
	nativeMCP, err := mergeNativeMCP(sess, keys, path, dryRun)
	if err != nil {
		return err
	}
	if nativeMCP {
		nestedKeys := []string{"mcp"}
		if nested {
			nestedKeys = append(nestedKeys, permissionKey)
		}
		return sess.MergeJSONFileNested(path, keys, nestedKeys, dryRun)
	}
	emit.MergeEntriesOf(keys, "mcp")
	if nested {
		return sess.MergeJSONFileNested(path, keys, []string{permissionKey}, dryRun)
	}
	return sess.MergeJSONFile(path, keys, dryRun)
}

// buildMCPMap maps spec MCP entries to OpenCode's `mcp` schema:
//
//	stdio:  {type: "local",  command: ["cmd", "arg1", ...], environment: {...}}
//	http:   {type: "remote", url: "...", headers: {...}}
//
// A spec's `disabled: true` maps to OpenCode's own `enabled: false` key
// (#555): docs.opencode.ai/docs/mcp-servers documents "You can also disable
// a server by setting `enabled` to `false`" for both local and remote
// servers. OpenCode's own default (enabled) needs no explicit key, so
// an enabled server gets no `enabled` key at all, matching the codex
// and kilo adapters' identical convention for their own `enabled`
// fields.
func buildMCPMap(mcps []spec.Entry) map[string]any {
	return emit.MCPServersBy(mcps, buildMCPEntry)
}

// buildMCPEntry renders one `mcp.<name>` entry from this fixed field
// set: type, command plus cwd (stdio) or url/headers (remote),
// environment, enabled, and timeout. Any other documented field beyond
// that set (`oauth` on a "Pre-registered" remote entry,
// docs.opencode.ai/docs/mcp-servers/) or any
// field OpenCode adds next reaches the entry through `x-opencode`
// (emit.MergeCustomTargetMeta) instead of staying unreachable: commands
// and agents already get that passthrough (commandFile, agent.go), so
// the MCP builder matches rather than being the one exception (#588).
func buildMCPEntry(e spec.Entry) map[string]any {
	transport, _ := e.Meta["type"].(string)
	if transport == "" {
		transport = "stdio"
	}
	entry := map[string]any{}
	switch transport {
	case "stdio":
		entry["type"] = "local"
		entry["command"] = combineCommand(e.Meta)
		// Local-server option table only: "cwd | String | Working
		// directory for the MCP server process. Relative paths resolve
		// from the workspace." The remote table has no such row. The
		// field name is identical on both sides, so no rename (#641).
		if cwd, _ := e.Meta["cwd"].(string); cwd != "" {
			entry["cwd"] = cwd
		}
	case "http", "sse", "remote":
		entry["type"] = "remote"
		if url, _ := e.Meta["url"].(string); url != "" {
			entry["url"] = url
		}
		if h := emit.StringMap(e.Meta["headers"]); len(h) > 0 {
			entry["headers"] = h
		}
	}
	if env := emit.StringMap(e.Meta["env"]); len(env) > 0 {
		entry["environment"] = env
	}
	if disabled, _ := e.Meta["disabled"].(bool); disabled {
		entry["enabled"] = false
	} else if native, _ := e.Meta["x-"+target].(map[string]any); native["enabled"] == true {
		entry["enabled"] = true
	}
	// OpenCode uses milliseconds for local and remote MCP request timeouts.
	if timeout, ok := emit.IntField(e.Meta, "timeout"); ok {
		entry["timeout"] = timeout
	}
	var keys []string
	emit.MergeCustomTargetMeta(entry, &keys, e.Meta, target, mcpBuiltKeys...)
	return entry
}

// combineCommand turns OpenCode's expected `command: [cmd, arg1, ...]`
// shape from agnostic-ai's separate `command` + `args` fields.
func combineCommand(meta map[string]any) []string {
	cmd, _ := meta["command"].(string)
	parts := []string{}
	if cmd != "" {
		parts = append(parts, cmd)
	}
	parts = append(parts, emit.StringSlice(meta["args"])...)
	return parts
}

// emitCommands writes one command markdown file per command spec under
// `.opencode/commands/`. Commands are the native slash-prompt surface,
// so they emit with their bare name (no `skill-` prefix).
func emitCommands(sess *emit.Session, commands []spec.Entry, dir string, dryRun bool) error {
	for _, c := range commands {
		path := filepath.Join(dir, c.Name+".md")
		body := emit.WithHeader(commandFile(c), emit.FormatMarkdown)
		if err := sess.WriteEntryFile(path, body, dryRun, c); err != nil {
			return err
		}
	}
	return nil
}

// emitSkillCommands writes the opt-in command form of every skill. The
// command file sits away from the skill's bundled assets, so relative
// links to them point into the native skill folder Emit always writes.
func emitSkillCommands(sess *emit.Session, skills []spec.Entry, dir, skillsDir string, dryRun bool) error {
	for _, s := range skills {
		path := filepath.Join(dir, skillFilenamePrefix+s.Name+".md")
		scoped, err := emit.ScopedSkillsDir(s.Scope, skillsDir)
		if err != nil {
			return err
		}
		s.Body = emit.RelinkBundledAssets(s, s.Body, dir, filepath.Join(scoped, s.Name))
		body := emit.WithHeader(commandFile(s), emit.FormatMarkdown)
		if err := sess.WriteEntryFile(path, body, dryRun, s); err != nil {
			return err
		}
	}
	return nil
}

func commandMeta(e spec.Entry) (map[string]any, []string) {
	meta := emit.ResolveMeta(e.Meta, target)
	front := emit.PickKeys(meta, commandFrontmatterKeys)
	keys := append([]string{}, commandFrontmatterKeys...)
	emit.MergeCustomTargetMeta(front, &keys, e.Meta, target, commandFrontmatterKeys...)
	return front, keys
}

func commandFile(e spec.Entry) string {
	front, keys := commandMeta(e)
	var sb strings.Builder
	sb.WriteString(emit.FrontmatterOrdered(front, keys))
	sb.WriteString("\n")
	sb.WriteString(e.Body)
	return sb.String()
}

// mcpBuiltKeys are the server keys the MCP builder writes itself, so an
// `x-opencode` value never overrides them.
var mcpBuiltKeys = []string{
	"type", "command", "cwd", "url", "headers", "environment", "enabled", "timeout",
}

// MCPLaunchView reports the `url` and `args` values the MCP builder
// copies from `x-<target>` as written.
func (Adapter) MCPLaunchView() emit.MCPLaunchView {
	return emit.MCPLaunchView{Passthrough: emit.LaunchPassthrough(mcpBuiltKeys...)}
}

// AgentCoverage names the agent fields this target writes.
func (Adapter) AgentCoverage() emit.Capabilities { return caps }

// url, args: https://opencode.ai/docs/config#variables
func (Adapter) MCPEnvRefForms() emit.MCPEnvRefForms {
	return emit.MCPEnvRefForms{
		Env:     spec.EnvRefBraceEnv,
		Headers: spec.EnvRefBraceEnv,
		URL:     spec.EnvRefBraceEnv,
		Args:    spec.EnvRefBraceEnv,
	}
}
