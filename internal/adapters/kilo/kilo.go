// Package kilo emits configs for Kilo Code.
//
// Rules emit as one Markdown file per rule spec under `.kilo/rules/`
// (override via outputs.kilo.rules-dir), each one also listed as its
// own entry in `kilo.jsonc`'s `instructions` array (raw doc
// packages/kilo-docs/pages/customize/custom-rules.md: "Each entry
// points to a file path or glob pattern"). This adapter lists explicit
// per-file paths rather than a `.kilo/rules/*.md` directory glob: a
// rule's scope nests its file under `.kilo/rules/<scope>/`, and the
// vendor doc's own glob example is a single, non-recursive `*.md`, so
// a lone glob entry would silently miss anything scoped. Kilo Code's
// own precedence order is agent prompt > project `instructions` >
// AGENTS.md > global (agents-md.md). AGENTS.md "cannot be individually
// disabled: it is always loaded if present" (agents-md.md), and `sync`
// inlines every unscoped rule body there (see inlineRulesTargets in
// internal/adapters/internal/emit/rules_appendix.go). A rule file for
// the same rule would load it twice, so sync gives a rule whose text
// matches that block no file here and no `instructions` entry (#1224).
// `.kilocode/rules/` (the pre-rename Kilo Code branding) is a separate,
// genuinely legacy tree Kilo Code still reads automatically for
// backward compatibility; this adapter intentionally never emits it,
// and it is distinct from the current `.kilo/rules/` mechanism above
// (target-audit 2026-08-01, #535).
//
// Agents emit as one Markdown file per agent spec at
// `.kilo/agents/<name>.md` (override via outputs.kilo.agents-dir).
// Kilo Code takes the agent's name from the filename, not from
// frontmatter, so `name:` is never written. Frontmatter otherwise
// carries `description` (falls back to the spec name) plus `color`,
// `mode`, and `model` when the spec sets them. All three read from the
// plain top-level field: `color` is the same generic top-level key
// augment (augment.go:224) and qoder also promote, written through
// without per-target validation; the three targets document different
// value spaces (`color` support by target, docs/site/content/docs/spec-format/agents.md), and
// `mode` shares OpenCode's `primary`/`subagent`/`all` vocabulary under
// the identical name. Kilo Code's full agent Configuration Options table
// also documents `disable`, `hidden`, `steps`, `temperature`, and `top_p`
// (target-audit 2026-08-08, #562). `steps` is the portable `maxTurns`
// ("Maximum agentic iterations before forcing a text-only response"),
// and `x-kilo.steps` wins over it. The other four have no confirmed
// counterpart on another registered target, and `temperature`/`top_p`
// are provider-scaled tuning knobs besides, so they stay reachable only
// through `x-kilo` (e.g. `x-kilo: {temperature: 0.1}`) rather than a
// generic top-level key. Every other arbitrary `x-kilo`
// key passes through the same way. `tools` is never written under that
// spelling, or under `x-kilo`: Kilo Code's full agent option table has
// no `tools` field, so the key itself would be a silent no-op.
//
// The list behind it does reach Kilo Code now. Its real access control
// is a per-tool `permission` map (`allow` / `ask` / `deny`), and both
// halves of the translation are published: the permission table on
// kilo.ai/docs/getting-started/settings/auto-approving-actions and the
// tool-group table on kilo.ai/docs/automate/tools. A `tools` allowlist
// becomes `permission: {"*": deny, <tool>: allow, ...}`, the shape
// kilo.ai/docs/customize/agent-permissions documents outright: "Top
// level permission keys follow the same rule", with the example
// `permission: {"*": ask, bash: allow}`. The catch-all comes first
// because "the last matching rule wins". A name with no row in Kilo's
// table drops and folds into one coverage note per sync; if no name
// translates at all, no map is written, since a bare `{"*": deny}`
// would lock the agent out of everything nobody asked to restrict.
// `x-kilo: {permission: {...}}` still wins outright for an author who
// already knows Kilo's spelling (target-audit 2026-09-19, #890). The
// premise recorded here before that audit, that no vendor-confirmed
// mapping existed, had expired; see permission.go.
//
// Skills emit into the shared `.agents/skills/<name>/SKILL.md` tree
// (override via outputs.kilo.skills-dir): Kilo Code documents its own
// `.kilo/skills/` path, but also lists `.agents/skills/` as a
// compatibility directory "loaded by default" (target-audit
// 2026-08-01), and that is the same tree codex, amp, zed, crush,
// openhands, windsurf, and augment already write byte-identically, so
// pointing here dedupes instead of adding a second on-disk copy.
//
// Kilo Code scans three project skill trees without configuration:
// `.kilo/skills/`, `.agents/skills/`, and `.claude/skills/`. The third
// carries a condition on the VS Code tab, "`.claude/skills/` - Claude
// Code compatibility, loaded when Claude Code Compatibility is
// enabled", while the CLI tab still lists it unconditionally. Nothing
// here depends on it: this adapter writes `.agents/skills/`, which is
// unconditional on both tabs. An outputs.kilo.skills-dir pointing
// anywhere else is listed in `kilo.jsonc`'s `skills.paths`, which
// "accepts absolute paths, `~/` home-relative paths, or paths relative
// to the project root"
// (packages/kilo-docs/pages/customize/skills.md). Without that
// entry the folders were written where nothing reads them (target-audit
// 2026-09-18, #861). Entries a user put there themselves are carried
// over, and `skills.urls` is left alone.
//
// Commands emit as one Markdown file per command spec at
// `.kilo/commands/<name>.md` (override via outputs.kilo.commands-dir),
// the new Kilo Code extension's slash-command path: "Workflows are
// Markdown files stored as slash commands in `.kilo/commands/`"
// (packages/kilo-docs/pages/customize/workflows.md, mirrored on GitHub
// since kilo.ai's rendered docs defeat fetching). Kilo Code takes the
// command name from the filename, so `name` is never written.
// Frontmatter carries `description`, `agent`, `model`, `variant`, and
// `subtask`, near-identical to OpenCode's own command frontmatter
// (internal/adapters/opencode); `variant` (a reasoning-effort override)
// is the one extra key this vendor documents. Arbitrary `x-kilo` keys
// pass through the same way commands.go's OpenCode counterpart does
// (#630). One name is off limits: Kilo keeps `goal` for its session
// goals, ignores a command file by that name with a configuration
// warning, and offers it as /goal:command (code-with-ai/agents/goals).
// A command spec called `goal` still emits, so the spec is never lost
// in silence, and surfaces a coverage note naming the rename (#736).
//
// Hooks emit as one plugin module per hook spec at
// `.kilo/plugin/<name>.ts` (override via outputs.kilo.hooks-dir), the
// project plugin directory Kilo Code auto-registers at startup:
// "Project: `.kilo/plugin/` or legacy `.kilocode/plugin/`" and "Every
// `.ts` or `.js` file in those directories is auto-registered at
// startup" (kilo.ai/docs/automate/extending/plugins, raw
// packages/kilo-docs/pages/automate/extending/plugins.md, read
// 2026-09-23, #1105). This adapter writes only the current
// `.kilo/plugin/` path, not the legacy `.kilocode/plugin/` one, the
// same choice already made for rules and skills above. Kilo's own
// reference page states its plugin behavior "is identical to OpenCode",
// and PreToolUse/PostToolUse map onto the same `tool.execute.before`/
// `tool.execute.after` keys internal/adapters/opencode/hooks.go already
// carries for `.opencode/plugins/`, with every other documented event
// riding the single `event` bus hook. The local-file module shape
// differs from OpenCode's exported function: "Plugins must
// default-export a module descriptor. `id` is required for local-file
// plugins", `export default { id: "<name>", server }`. Reading these
// modules back is out of scope, the same as OpenCode's plugin
// directory: recovering a spec would mean parsing TypeScript.
//
// MCP servers merge into the project `kilo.jsonc` (override via
// outputs.kilo.mcp-file) under an `mcp` map, the key current Kilo Code
// reads (`mcpServers` is the deprecated MCP-spec 2025-03-26 form).
// Stdio entries combine `command` + `args` into one `command` array
// and set `"type": "local"`; HTTP / SSE / remote entries render as
// `{"type": "remote", "url": ..., "headers": {...}}`. `environment`
// (not `env`) carries a stdio server's environment variables, and `cwd`
// its working directory. A spec's
// `disabled: true` writes `"enabled": false`, the key Kilo Code's own
// documented MCP example carries; `disabled` itself is never written,
// and an enabled server (the common case) gets no explicit key at all.
// kilo.jsonc also holds user-managed keys (models, providers, ...);
// the merge only touches `mcp` and `instructions` and skips whichever
// of the two has nothing to contribute, so those survive a sync. This
// adapter writes plain JSON: JSONC is a superset of JSON, so every
// JSONC parser accepts the output, and agnostic-ai never needs to emit
// comments of its own.
//
// It does need to read them. The vendor documents JSONC on this exact
// file ("Disable a rule temporarily: Comment out the line in kilo.jsonc
// (JSONC supports // comments)", kilo.ai/docs/customize/custom-rules),
// and the page's own worked example carries both a comment and two
// trailing commas. `encoding/json` rejects both, so emit.MergeJSONFile
// strips JSONC before parsing. Keys survive; comments do not, since the
// document is re-rendered from parsed values, and the sync that drops
// them says so (target-audit 2026-09-11, #725).
//
// Kilo deep-merges .kilo/kilo.jsonc over root kilo.jsonc and joins
// the instructions lists, removing duplicates. Sync writes the root file.
//
// Ignore specs emit project-root .kilocodeignore (outputs.kilo.ignore-file
// overrides the path). Kilo migrates that compatibility input into read/edit
// permission denials; this adapter does not translate patterns itself.
// Settings specs merge their last non-empty model into top-level `model` in
// `kilo.jsonc`, alongside the instructions and MCP keys.
//
// The portable `allow`, `deny`, and `ask` lists merge into the same
// file's `permission` key, the map the vendor names outright:
// "Permissions are configured under the `permission` key in
// `kilo.jsonc`". Each rule becomes one glob pattern under one tool
// key, since Kilo matches "against the tool's arguments (command
// strings, file paths, etc.)": `Bash(git:*)` becomes
// `bash: {"git *": "allow"}`, `Read(docs/*)` becomes
// `read: {"docs/*": "allow"}`, and a bare `Bash` becomes
// `bash: {"*": "allow"}`. Each tool's patterns go allow, then ask, then
// deny, each group alphabetical with `*` first, the order Kilo asks for: "Put
// broad fallbacks first and exceptions after them", since "the last
// matching rule wins". One rule repeated across two lists resolves to
// the stricter action. Anything with no key in Kilo's table drops with
// a coverage note, and `x-kilo.permission` on a settings spec wins
// outright for the tool keys it names (target-audit 2026-09-19, #890).
// See permission.go.
//
// MCP entries preserve positive whole timeouts in milliseconds and remote
// oauth:false, with x-kilo overrides. import kilo reads the ignore file, the
// portable default model, and the `permission` map.
package kilo

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/chemaclass/agnostic-ai/internal/adapters/internal/emit"
	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/spec"
)

const (
	target           = "kilo"
	defaultRulesDir  = ".kilo/rules"
	defaultAgentsDir = ".kilo/agents"
	defaultMCPFile   = "kilo.jsonc"
	// defaultSkillsDir is the shared cross-tool skills tree Kilo Code
	// scans by default (alongside its own .kilo/skills/); codex, amp,
	// zed, crush, openhands, windsurf, and augment already write here,
	// so identical skill folders dedupe under sync.shared-skills.
	defaultSkillsDir = ".agents/skills"
	// defaultCommandsDir is the new Kilo Code extension's slash-command
	// path: "Workflows are Markdown files stored as slash commands in
	// `.kilo/commands/`" (packages/kilo-docs/pages/customize/
	// workflows.md). "Project commands" in the vendor's own wording.
	defaultCommandsDir = ".kilo/commands"
)

const defaultIgnoreFile = ".kilocodeignore"

// scannedSkillTrees are the only project directories Kilo Code loads
// skills from without configuration: its own `.kilo/skills/`, the
// shared `.agents/skills/` ("Open agent standard, loaded by default"),
// and `.claude/skills/`. A skills dir outside all three reaches Kilo
// Code only through `skills.paths` in kilo.jsonc (#861).
var scannedSkillTrees = map[string]bool{
	".kilo/skills":   true,
	".agents/skills": true,
	".claude/skills": true,
}

// skillTrees are the project folders Kilo Code scans before the
// user-level ones, subfolders included
// (packages/opencode/src/skill/index.ts, v7.11.3).
var skillTrees = []string{".agents/skills", ".claude/skills", ".kilo/skill", ".kilo/skills", ".kilocode/skill", ".kilocode/skills"}

// ProjectSkillsWin reports whether a project skill replaces a user-level
// one of the same name. Kilo Code scans `skills.paths` after the
// user-level folders, but a file it already found in skillTrees keeps its
// place, and the entry counts only in the kilo.jsonc sync writes.
func ProjectSkillsWin(cfg *config.Config) bool {
	conf := filepath.ToSlash(config.ProjectPathKey(".", emit.OutputMCPFile(cfg, target, defaultMCPFile)))
	if conf != defaultMCPFile && conf != ".kilo/"+defaultMCPFile || config.MatchUnmanaged(cfg.Sync.Unmanaged, conf) {
		return false
	}
	dir := filepath.ToSlash(config.ProjectPathKey(".", emit.OutputSkillsDir(cfg, target, defaultSkillsDir)))
	return !slices.ContainsFunc(skillTrees, func(tree string) bool {
		return dir == tree || strings.HasPrefix(dir, tree+"/")
	})
}

var caps = emit.Capabilities{
	CommandFields:        emit.CommandFieldCoverage{Dropped: []string{"allowed-tools", "argument-hint"}},
	Target:               target,
	Supports:             []spec.Kind{spec.KindRule, spec.KindAgent, spec.KindMCP, spec.KindSkill, spec.KindCommand, spec.KindIgnore, spec.KindSettings, spec.KindHook},
	AgentFields:          []string{"maxTurns"},
	AgentFieldNativeKeys: map[string]string{"effort": "variant"},
	AgentFieldReasons:    map[string]string{"effort": "set x-kilo.variant to a variant supported by the agent model"},
	// Kilo names a model as provider/model, so a bare Claude name never loads.
	ForeignClaudeModels: emit.ClaudeModelNames,
	Scope:               emit.ScopeCapabilities{Document: "AGENTS.md"},
}

// Adapter emits Kilo Code configs.
type Adapter struct{}

// New returns a Kilo adapter.
func New() *Adapter { return &Adapter{} }

// Name returns the target identifier.
func (Adapter) Name() string { return target }

func (Adapter) DefaultEntryPointPath() string { return "AGENTS.md" }

func (Adapter) Capabilities() []spec.Kind { return caps.Supports }

func (Adapter) InlinesRulesIntoEntryPoint() bool { return true }

func (Adapter) LoadsEntryPointRules(*config.Config) bool { return true }

var specVariablePaths = emit.VariablePaths{SkillsDir: defaultSkillsDir,
	AgentsDir: defaultAgentsDir,
	RulesDir:  defaultRulesDir,
	MCPFile:   defaultMCPFile}

func (Adapter) SpecVariablePaths() *emit.VariablePaths { return &specVariablePaths }

func (Adapter) CommandFieldCoverage() emit.CommandFieldCoverage { return caps.CommandFields }

func (Adapter) ScopeCapabilities() emit.ScopeCapabilities { return caps.Scope }

func (Adapter) RendersSpecFile(e spec.Entry, _ *config.Config, _ string) bool {
	if e.Kind != spec.KindSettings {
		return true
	}
	settings := emit.WithoutForeignClaudeModels(caps, spec.Bundle{Settings: []spec.Entry{e}}).Settings
	permissions, _ := settingsPermission(settings, emit.DiscardNotes)
	return emit.DiscardNotes.SettingsModel(settings, target) != "" || len(permissions) > 0 || len(emit.SettingsCustomKeys(settings, target, permissionKey)) > 0
}

func (Adapter) MCPTransports() emit.MCPTransports {
	return emit.MCPTransports{NoWebSocket: true, NativeType: true}
}

// ForeignClaudeModels lists the Claude model names the agent `model` key cannot load.
func (Adapter) ForeignClaudeModels() []string { return caps.ForeignClaudeModels }

// Emit writes one Markdown file per rule under `.kilo/rules/`, one
// agent Markdown file per agent spec under `.kilo/agents/`, one shared
// `.agents/skills/<name>/SKILL.md` folder per skill, one command
// Markdown file per command spec under `.kilo/commands/`, one plugin
// module per hook spec under `.kilo/plugin/`, plus a merged
// `kilo.jsonc` carrying the `instructions` array (one entry per rule
// file), the `mcp` map, a `skills.paths` entry when the skills dir is
// outside the trees Kilo Code scans by itself, and a portable default
// `model`. The project-root AGENTS.md (still read, but lower priority
// than `instructions`; see the package doc) is written by `sync`, not
// here.
func (Adapter) Emit(sess *emit.Session, b spec.Bundle, cfg *config.Config, dryRun bool) error {
	if err := emit.ReportUnsupported(caps, b, cfg.OnUnsupported, sess); err != nil {
		return err
	}
	b = emit.WithoutForeignClaudeModels(caps, b)
	if err := sess.WriteIgnoreFile(b.Ignores, target, emit.OutputIgnoreFile(cfg, target, defaultIgnoreFile), dryRun); err != nil {
		return err
	}
	rulesDir := emit.OutputRulesDir(cfg, target, defaultRulesDir)
	if err := sess.RulesDirectory(b, emit.RulesDirOpts{
		Dir:        rulesDir,
		SkipAgents: true,
		SkipSkills: true,
	}, dryRun); err != nil {
		return err
	}
	skillsDir := emit.OutputSkillsDir(cfg, target, defaultSkillsDir)
	if err := sess.WriteSkillFolders(b.Skills, target, skillsDir, dryRun); err != nil {
		return err
	}
	commandsDir := emit.OutputCommandsDir(cfg, target, defaultCommandsDir)
	if err := emitCommands(sess, b.Commands, commandsDir, dryRun); err != nil {
		return err
	}
	hooksDir := emit.OutputHooksDir(cfg, target, defaultPluginsDir)
	if err := emitHooks(sess, b.Hooks, hooksDir, dryRun); err != nil {
		return err
	}
	path := emit.OutputMCPFile(cfg, target, defaultMCPFile)
	memory, err := sess.MemoryIndexPaths(cfg, path, nil, target)
	if err != nil {
		return err
	}
	memory = withoutOutOfRootIndexes(memory, sess.Notes())
	sess.WatchPlannedFile(path)
	if err := emitKiloJSONC(sess, b, rulesDir, skillsDir, memory, path, dryRun); err != nil {
		return err
	}
	// Agents go last: Kilo checks an agent's rules after the project's,
	// so each agent is built against the permission kilo.jsonc now
	// holds, hand-written keys included.
	dir := emit.OutputAgentsDir(cfg, target, defaultAgentsDir)
	return emitAgents(sess, b.Agents, dir, projectPermission(sess, path, dryRun), mcpServerNames(b.MCPs), dryRun)
}

// localConfigFile is the project config Kilo merges over the root
// kilo.jsonc. Sync never writes it, but a hand-written one still sets
// rules agents must keep.
var localConfigFile = filepath.Join(".kilo", "kilo.jsonc")

// projectPermission returns the project permission rules in the order
// Kilo evaluates them: kilo.jsonc as this sync leaves it (the content
// the session planned for it, or the file on disk when it left the file
// alone), with a hand-written .kilo/kilo.jsonc merged over it the way
// Kilo merges project config (remeda mergeDeep in
// packages/opencode/src/kilocode/config/config.ts). A dry run plans from
// an empty file, so there the planned keys go over the copy on disk, as
// the real merge would put them. The user's global
// ~/.config/kilo/kilo.jsonc is not read.
func projectPermission(sess *emit.Session, path string, dryRun bool) []flatRule {
	var merged json.RawMessage
	if data, err := os.ReadFile(path); err == nil {
		merged, _ = permissionValue(data)
	}
	if content, planned := sess.PlannedFile(path); planned {
		if raw, parsed := permissionValue([]byte(content)); parsed {
			if dryRun {
				raw = withKeys(merged, raw)
			}
			merged = raw
		}
	}
	if data, err := os.ReadFile(localConfigFile); err == nil {
		if raw, parsed := permissionValue(data); parsed {
			merged = mergeDeep(merged, raw)
		}
	}
	return permissionRules(merged)
}

// mcpServerNames lists the configured MCP servers.
func mcpServerNames(mcps []spec.Entry) []string {
	names := make([]string, 0, len(mcps))
	for _, mcp := range mcps {
		names = append(names, mcp.Name)
	}
	return names
}

// EmitAgents writes one `<dir>/<name>.md` per agent spec. A spec's
// `tools` allowlist becomes Kilo's own `permission` frontmatter (see
// agentMarkdown); only the names outside Kilo's vocabulary drop, and
// the whole batch surfaces one coverage note for those instead of a
// silent loss.
func (Adapter) EmitAgents(sess *emit.Session, agents []spec.Entry, dir string, dryRun bool) error {
	return emitAgents(sess, agents, dir, nil, nil, dryRun)
}

// emitAgents is EmitAgents with the project permission rules each
// restricted agent keeps and the configured MCP servers; both may be nil.
func emitAgents(sess *emit.Session, agents []spec.Entry, dir string, project []flatRule, servers []string, dryRun bool) error {
	var unmapped []spec.Entry
	for _, a := range agents {
		path := filepath.Join(dir, a.Name+".md")
		md, hadUnmapped := agentMarkdown(a, project, servers, sess.NotesForPath(path))
		if hadUnmapped {
			unmapped = append(unmapped, a)
		}
		body := emit.WithHeader(md, emit.FormatMarkdown)
		if err := sess.WriteEntryFile(path, body, dryRun, a); err != nil {
			return err
		}
	}
	sess.ReportEntryNotes(unmapped, func(agents []spec.Entry) {
		sess.Notes().NoteAgentToolsNoOp(target, agents, agentToolsUntranslatedReason)
	})
	return nil
}

// agentMarkdown renders a single agent definition: `description`
// (falls back to the spec name) plus `color`, `mode`, and `model` when
// set, then the `permission` map a `tools` allowlist translates into,
// followed by arbitrary x-kilo passthrough and the spec body as the
// agent's system prompt. Kilo Code takes the agent name from the
// filename, so `name` is never written; `tools` is never written under
// that spelling either, since Kilo Code's agent option table has no
// such key. Both stay excluded from the x-kilo passthrough too, so an
// escape-hatch attempt cannot reintroduce a confirmed no-op key.
// `color` and `mode` are also excluded from the x-kilo passthrough
// below: ResolveMeta already flattens any `x-kilo.color` /
// `x-kilo.mode` onto `resolved` before this function runs, so the
// top-level loop above already carries an override through, and
// re-merging the same key from raw `e.Meta` would only be redundant,
// not additive.
//
// An `x-kilo.permission` wins outright: it reaches the frontmatter
// through the passthrough and the translated map is not built at all,
// so the two never fight over one key.
//
// unmapped reports whether the spec named at least one tool Kilo Code
// has no permission key for, so the caller can fold those into one
// coverage note per sync instead of losing them silently.
func agentMarkdown(e spec.Entry, project []flatRule, servers []string, notes *emit.Notes) (body string, unmapped bool) {
	resolved := emit.ResolveMeta(e.Meta, target)
	desc, _ := resolved["description"].(string)
	if desc == "" {
		desc = e.Name
	}
	meta := map[string]any{
		"description": desc,
	}
	keys := []string{"description"}
	for _, k := range []string{"color", "mode", "model"} {
		if v, _ := resolved[k].(string); v != "" {
			meta[k] = v
			keys = append(keys, k)
		}
	}
	if !hasNativePermission(e) {
		var permission map[string]any
		permission, unmapped = agentPermission(emit.ToolNames(resolved["tools"]), project, servers)
		if len(permission) > 0 {
			meta[permissionKey] = permission
			keys = append(keys, permissionKey)
		}
	}
	if steps, ok := (emit.AgentLimit{Portable: emit.AgentMaxTurns, Native: "steps"}).ValueInto(notes, e, target); ok {
		meta["steps"] = steps
		keys = append(keys, "steps")
	}
	emit.MergeCustomTargetMeta(meta, &keys, e.Meta, target, "description", "color", "mode", "model", "name", "tools", "steps", "maxTurns")
	front := emit.FrontmatterOrdered(meta, keys)
	trimmed := strings.TrimSpace(e.Body)
	if trimmed == "" {
		return front + "\n", unmapped
	}
	return front + "\n" + trimmed + "\n", unmapped
}

// hasNativePermission reports whether the spec already carries an
// `x-kilo.permission` object. That object wins outright over the
// translated form, so the translation is skipped entirely rather than
// written and then overwritten by the passthrough.
func hasNativePermission(e spec.Entry) bool {
	custom, _ := emit.CustomTargetMeta(e.Meta, target)
	if custom == nil {
		return false
	}
	_, ok := custom[permissionKey]
	return ok
}

// emitKiloJSONC merges the `instructions`, `mcp`, `skills`, and `model`
// keys into kilo.jsonc in a single read-modify-write. Routes through
// emit.MergeJSONFile so any pre-existing user-managed keys (providers,
// themes, ...) survive the sync, in JSONC form as well as plain JSON
// (see the package doc). `skills` merges one level deep so a user's own
// `skills.urls` survives alongside the managed `skills.paths`. Each key
// is set only when its source contributes, and no file is written when
// every source is empty.
func emitKiloJSONC(sess *emit.Session, b spec.Bundle, rulesDir, skillsDir string, memory []string, path string, dryRun bool) error {
	keys := map[string]any{}
	carriedInstructions, memoryOnly, memoryCleaned := false, false, false
	var addedMemory []string
	existing := sess.ExistingStrings(path, "instructions", dryRun)
	if instructions := ruleInstructions(b.Rules, rulesDir); len(instructions) > 0 {
		keys["instructions"] = append(instructions, memory...)
	} else if kept, stale := withoutInlinedRules(existing, sess.InlinedRules(), rulesDir); stale && len(memory) == 0 {
		keys["instructions"] = kept
		carriedInstructions = true
	} else if len(memory) > 0 {
		// The rules reach Kilo through AGENTS.md, so the user's entries
		// ride along and sync claims only the indexes it adds.
		list := sess.WithoutStalePersonalIndexes(path, kept, memory)
		addedMemory = sess.StillClaimedItems(path, []string{"instructions"}, memory)
		for _, index := range memory {
			if !slices.Contains(list, index) {
				list = append(list, index)
				if !slices.Contains(addedMemory, index) {
					addedMemory = append(addedMemory, index)
				}
			}
		}
		keys["instructions"] = list
		memoryOnly, memoryCleaned = true, stale
	}
	if servers := buildMCPMap(b.MCPs, sess.Notes()); len(servers) > 0 {
		keys["mcp"] = servers
	}
	paths, addedPaths := skillsPaths(sess, b.Skills, skillsDir, path, dryRun)
	if len(paths) > 0 {
		keys["skills"] = map[string]any{"paths": paths}
	}
	if model := sess.Notes().SettingsModel(b.Settings, target); model != "" {
		keys["model"] = model
	}
	permission, dropped := settingsPermission(b.Settings, sess.Notes())
	sess.Notes().FieldNoOp(target, spec.KindSettings, "permissions", dropped, permissionUntranslatedReason)
	if len(permission) > 0 {
		keys[permissionKey] = permission
	}
	// An `x-kilo` block on a settings spec carries the Kilo-only keys
	// this adapter does not model, `sandbox` among them, into the same
	// write. `permission` is excluded: settingsPermission already
	// merges that one tool by tool and spec by spec, so a native tool
	// key wins over a translated rule for the same tool while a
	// sibling spec's rules for other tools stay. The general
	// key-by-key merge cannot express that (#949, #966).
	sess.Notes().MergeSettingsCustomKeys(keys, b.Settings, target, permissionKey)
	if len(keys) == 0 {
		return nil
	}
	// Ownership wraps the merged values, so x-kilo lists join them first.
	// Kept instructions are read back from the file, and the user's skill
	// paths ride along beside the one sync adds.
	if carriedInstructions {
		keys["instructions"] = emit.CarriedJSONValue(keys["instructions"])
	} else if memoryCleaned {
		// Rules moved into AGENTS.md: the claim on the old list moves to
		// the cleaned one, as for carried instructions.
		keys["instructions"] = emit.CleanedJSONValue(existing, keys["instructions"])
	} else if memoryOnly {
		keys["instructions"] = emit.ClaimedJSONItems(keys["instructions"], addedMemory)
	}
	if skills, ok := keys["skills"].(map[string]any); ok && len(paths) > 0 {
		skills["paths"] = emit.ClaimedJSONItems(skills["paths"], addedPaths)
	}
	emit.MergeEntriesOf(keys, "mcp")
	return sess.MergeJSONFileNested(path, keys, []string{"skills", permissionKey}, dryRun)
}

// skillsPaths returns the `skills.paths` list kilo.jsonc needs so Kilo
// Code scans the configured skills directory, or nil when the directory
// is one Kilo Code already scans. Vendor: "The `skills.paths` key
// accepts absolute paths, `~/` home-relative paths, or paths relative to
// the project root" (packages/kilo-docs/pages/customize/skills.md).
//
// Any path the user already listed is carried over: the merge replaces
// the whole array, so dropping them here would delete their skills from
// the next sync.
func skillsPaths(sess *emit.Session, skills []spec.Entry, skillsDir, path string, dryRun bool) (paths, added []string) {
	dir := filepath.ToSlash(filepath.Clean(skillsDir))
	if len(skills) == 0 || scannedSkillTrees[dir] {
		return nil, nil
	}
	paths = sess.ExistingNestedStrings(path, "skills", "paths", dryRun)
	for _, p := range paths {
		if filepath.ToSlash(filepath.Clean(p)) == dir {
			return paths, nil
		}
	}
	return append(paths, dir), []string{dir}
}

// AlwaysOnRule reports whether Kilo Code loads r in every session:
// ruleInstructions lists every named rule in `instructions`.
func (Adapter) AlwaysOnRule(r spec.Entry) bool {
	return r.Name != ""
}

// withoutInlinedRules drops from an existing `instructions` list the
// entries an earlier sync wrote for rules the shared AGENTS.md now
// carries, and reports whether it dropped any. Other entries, the
// user's own included, stay.
func withoutInlinedRules(existing []string, inlined []spec.Entry, rulesDir string) ([]string, bool) {
	stale := map[string]bool{}
	for _, entry := range ruleInstructions(inlined, rulesDir) {
		stale[filepath.ToSlash(filepath.Clean(entry))] = true
	}
	kept := []string{}
	for _, entry := range existing {
		if !stale[filepath.ToSlash(filepath.Clean(entry))] {
			kept = append(kept, entry)
		}
	}
	return kept, len(kept) < len(existing)
}

// ruleInstructions returns one `instructions` entry per rule spec: the
// project-relative path RulesDirectory writes it to, scope subdirectory
// included (see the package doc for why this lists explicit paths
// rather than a `.kilo/rules/*.md` glob).
func ruleInstructions(rules []spec.Entry, rulesDir string) []string {
	out := make([]string, 0, len(rules))
	for _, r := range rules {
		if r.Name == "" {
			continue
		}
		dir := rulesDir
		if s := r.EffectiveScope(); s != "" {
			dir = filepath.Join(rulesDir, s)
		}
		out = append(out, filepath.ToSlash(filepath.Join(dir, r.Name+".md")))
	}
	return out
}

func buildMCPMap(mcps []spec.Entry, notes *emit.Notes) map[string]any {
	return emit.MCPServersBy(mcps, func(e spec.Entry) map[string]any {
		return buildMCPEntry(e, notes)
	})
}

// buildMCPEntry renders one kilo.jsonc `mcp` entry. Stdio specs
// combine `command` + `args` into a single `command` array and set
// `"type": "local"`; HTTP / SSE / remote specs set `"type": "remote"`
// with a `url`/`headers` block. `environment` (not `env`) carries a
// stdio server's environment variables. An entry missing its
// transport's required field (command for stdio, url for remote) is
// dropped: there is nothing for Kilo Code to run or connect to.
//
// A spec's `disabled: true` maps to Kilo Code's own `enabled: false`
// key (B9, target-audit 2026-08-01 follow-up): the documented MCP
// example carries `"enabled": true` alongside type/command/environment/
// timeout, so the vendor concept exists under that name. Kilo Code's
// own default (enabled) needs no explicit key, matching the codex
// adapter's identical convention for its `enabled` field.
func buildMCPEntry(e spec.Entry, notes *emit.Notes) map[string]any {
	e.Meta = emit.ResolveMeta(e.Meta, target)
	kind, _ := e.Meta["type"].(string)
	transport := emit.PortableMCPTransport(kind)
	if transport == "" {
		transport = "stdio"
	}
	out := map[string]any{}

	switch transport {
	case "stdio":
		cmd, _ := e.Meta["command"].(string)
		if cmd == "" {
			return nil
		}
		out["type"] = "local"
		out["command"] = combineCommand(cmd, e.Meta)
		switch cwd := e.Meta["cwd"].(type) {
		case nil:
		case string:
			if cwd != "" {
				out["cwd"] = cwd
			}
		default:
			notes.Project("kilo: MCP " + e.Name + " cwd must be a string, so sync leaves it out and Kilo starts the server in the workspace")
		}
		if env := emit.StringMap(e.Meta["env"]); len(env) > 0 {
			out["environment"] = env
		}
	case "http", "sse":
		url, _ := e.Meta["url"].(string)
		if url == "" {
			return nil
		}
		out["type"] = "remote"
		out["url"] = url
		if cwd, set := e.Meta["cwd"]; set && cwd != nil && cwd != "" {
			notes.Project("kilo: MCP " + e.Name + " sets cwd, which has no effect on a remote server, so sync leaves it out")
		}
		if oauth, ok := e.Meta["oauth"].(bool); ok && !oauth {
			out["oauth"] = false
		}
		if h := emit.StringMap(e.Meta["headers"]); len(h) > 0 {
			out["headers"] = h
		}
	default:
		return nil
	}

	if disabled, _ := e.Meta["disabled"].(bool); disabled {
		out["enabled"] = false
	}
	if raw := e.Meta["timeout"]; raw != nil {
		if timeout, whole := emit.WholeNumber(raw); whole && timeout > 0 && int64(timeout) < 1<<53 {
			out["timeout"] = timeout
		} else {
			notes.Project("kilo: MCP " + e.Name + " timeout must be a whole number of milliseconds from 1 to 9007199254740991, so sync leaves it out and Kilo uses its default")
		}
	}

	return out
}

// combineCommand folds Kilo Code's expected `command: [cmd, arg1,
// ...]` array out of agnostic-ai's separate `command` + `args` fields.
func combineCommand(cmd string, meta map[string]any) []string {
	parts := []string{cmd}
	parts = append(parts, emit.StringSlice(meta["args"])...)
	return parts
}

// MCPLaunchView reports that the MCP builder reads ResolveMeta, so an
// `x-<target>` url, args, or type replaces the top-level one.
func (Adapter) MCPLaunchView() emit.MCPLaunchView {
	return emit.MCPLaunchView{Resolved: true}
}

// withoutOutOfRootIndexes drops the absolute repo-store index from list and
// says so. Kilo reads no file outside the project root from a project
// kilo.jsonc and drops it without a trace, so writing the entry would
// only imply personal memory loads.
func withoutOutOfRootIndexes(list []string, notes *emit.Notes) []string {
	out := make([]string, 0, len(list))
	for _, index := range list {
		if !filepath.IsAbs(index) {
			out = append(out, index)
			continue
		}
		notes.Project("kilo: " + index + " is not written to " + defaultMCPFile + ", since Kilo ignores project instruction files outside the project root; add it to instructions in ~/.config/kilo/kilo.jsonc to load personal memory")
	}
	return out
}

// AgentCoverage names the agent fields this target writes.
func (Adapter) AgentCoverage() emit.Capabilities { return caps }
