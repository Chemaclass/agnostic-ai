// Package augment emits configs for Augment Code.
//
// Augment reads project instructions from the root `AGENTS.md` file,
// written centrally by `sync` as a slim pointer to the source specs
// with rule bodies inlined by default (one body shared with every
// other AGENTS.md-family target). Rules additionally emit natively as
// one file per rule at `.augment/rules/<name>.md` (override via
// outputs.augment.rules-dir): "Rules are files that live in the
// `.augment/rules` directory" (docs.augmentcode.com/setup-augment/
// guidelines, target-audit 2026-08-01). Frontmatter carries
// `type: agent_requested` plus a `description` (falls back to the rule
// name, since that type requires one) when the spec sets
// `alwaysApply: false`; the vendor default `type: always_apply` is
// left implicit by omitting the key. There is no `name` key for rules:
// Augment derives rule identity from the filename, same as every other
// AGENTS.md-family target's per-file surface.
//
// Augment also reads a second, older root file, `.augment-guidelines`:
// a single concatenated document of project guidelines. It stays
// opt-in via `outputs.augment.rules-file` for continuity, but the
// vendor's own precedence order truncates it first under budget
// pressure, which is why the native per-file directory above, not this
// document, is the adapter's default rules surface.
// `.augment-guidelines` reuses the same generic legacy-rules-file
// mechanism the zed, aider, warp, and antigravity adapters use for
// their own opt-in merged documents (`Session.EmitLegacyRulesFile`);
// there is no dedicated `guidelines-file` config key.
//
// Agents emit as one Markdown file per agent spec at
// `.augment/agents/<name>.md` (override via outputs.augment.agents-dir).
// Frontmatter carries `name` (required) plus `description` (falls back
// to the spec name), `color`, and `model` when the spec sets them, plus
// `thinking` (Auggie 1.x) when the portable `effort` is one of off,
// minimal, low, medium, high, or xhigh (an explicit `x-augment.thinking`
// wins). Any other `effort` value raises a sync note.
// `tools` and `disabled_tools` are real Augment agent fields, but only
// in Augment's own tool vocabulary, never Claude-style names (`Read`,
// `Grep`, `Bash`, ...). The `tools` allowlist differs by version:
// Auggie 0.x uses `view`, `codebase-retrieval`, `str-replace-editor`,
// `save-file`, `remove-files`, `launch-process`, `github-api`,
// `web-fetch` and `web-search`; Auggie 1.x accepts only `read`, `bash`,
// `edit`, `write`, `grep`, `find`, `ls` and `web-fetch`. 1.x
// `disabled_tools` takes any tool name, including MCP, codebase-retrieval
// and web-search tools. agnostic-ai's generic cross-tool
// `tools` field is always Claude-style, so this adapter never emits it
// under either key: doing so would silently restrict nothing, the same
// failure class as kilo's B2 (target-audit 2026-08-01). An agent that
// sets `tools` surfaces a coverage note instead of a silent no-op.
// `x-augment: {tools: [...]}` / `x-augment: {disabled_tools: [...]}`
// pass through verbatim: an author writing directly under the augment
// namespace is presumed to already be using Augment's own vocabulary,
// and that value may be either a YAML list or a comma-separated
// string, both vendor-documented, so passthrough never has to guess
// which.
//
// Skills emit into the shared `.agents/skills/<name>/SKILL.md` tree
// (override via outputs.augment.skills-dir), the same tree codex, amp,
// zed, crush, openhands, and windsurf already write byte-identically,
// so sync.shared-skills keeps deduping across it. Augment also reads
// `.claude/skills/` and `.augment/skills/` directly, but
// `.agents/skills/` covers it without a third on-disk copy: "Skills
// from all locations are loaded and made available to the agent", not
// first-match-wins. The one tradeoff: `.agents/skills/` is the lowest
// of Augment's six precedence slots, so a same-named skill a user
// hand-authors under `.augment/skills/` wins over the synced one; this
// only matters outside agnostic-ai's own managed tree.
//
// MCP servers merge into `<workspace>/.augment/settings.json` (override
// via outputs.augment.mcp-file) under an `mcpServers` map: "Project
// settings (shared, per-project) ... Best for team-shared project
// configuration, such as shared MCP servers or tool permissions"
// (docs.augmentcode.com/cli/config). The shape is
// emit.MCPSchemaServersMap exactly — stdio carries `command`/`args`/
// `env` with no `type`; remote carries an explicit `type: "http"|"sse"`
// plus `url`/`headers` (docs.augmentcode.com/cli/integrations) — the
// same builder Claude Code, Cursor, Qoder, and Factory already share.
// This file also holds `shell`, `startupScript`, `theme`, plugin keys,
// and tool permissions, so the write goes through emit.MergeJSONFile
// and only ever sets the `mcpServers` key: every other key already in
// the file, hand-authored or written by Auggie itself, survives the
// sync untouched. "MCP server and plugin entries are replaced, not
// deep-merged" is the vendor's own semantics for a same-named server
// across tiers (user vs. project settings), not a reason to touch
// unrelated keys in the one file this adapter writes to. No per-server
// `disabled` key is documented here, so a spec's `disabled: true` is
// stripped with a coverage note (the same choice claude.go and
// qoder.go make for their own MCP files) rather than writing a key
// Auggie would silently ignore. The transport set is closed at those
// three names ("-t, --transport <transport> - stdio|sse|http (default:
// "stdio")"), so a `type: ws` spec emits no server at all and raises
// its own coverage note: the shared builder's `ws` branch is Claude
// Code's shape, and Augment names no WebSocket transport on any CLI
// page (target-audit 2026-09-18, #855). This surface reaches Auggie CLI: the
// settings-file hierarchy and the `mcpServers` shape both live under
// the "Auggie CLI" docs section, distinct from the VS Code / JetBrains
// extension's own Settings Panel GUI for MCP configuration
// (docs.augmentcode.com/setup-augment/mcp), which does not read this
// file (target-audit 2026-08-27, #633).
//
// Hooks merge into that same `.augment/settings.json` file under a
// `hooks` key, in the same single emitSettings write as `mcpServers`
// (see hooks.go and emitSettings below): "Project-scoped settings
// (`.augment/settings.json` and `.augment/settings.local.json`) allow
// repositories to ship hook configurations that apply automatically to
// all contributors" (docs.augmentcode.com/cli/hooks). Seven events
// in Auggie 1.x: `PreToolUse`, `PostToolUse`, `Stop`, `SessionStart`,
// `SessionEnd`, `PromptSubmit`, `Notification` (the 0.x reference
// documents the first five; see hookLifecycle in hooks.go). `timeout` reaches the file in **milliseconds**: the shared
// hook spec's own `timeout` field is documented in seconds
// (docs/site/content/docs/spec-format/hooks.md), so this adapter multiplies by 1000
// before writing it, unlike factory, goose, and qoder's seconds-native
// renderers; the vendor default when the key is absent is 60000.
// `args` stays a separate array, which Auggie 0.37.1 and 1.x both run
// with no shell. `matcher` is optional even for `PreToolUse`/`PostToolUse` (vendor
// default `.*`) and unused for the events that take none (`Stop`, `SessionStart`, `SessionEnd`, and in Auggie 1.x `PromptSubmit` and `Notification`), whose own
// example omits the key outright rather than writing an empty string,
// so this adapter never sets it there either. Matchers take Augment's
// tool names (`bash`, `edit`, `write`, ... in 1.x; `launch-process`,
// `str-replace-editor`, `save-file`, ... in 0.x), so a Claude-style
// matcher surfaces a coverage note. See hooks.go for the detail.
//
// Settings specs merge into that same file under `toolPermissions`, in
// the same one emitSettings write: "`toolPermissions` is honored by the
// Auggie CLI and by Cosmos cloud agents", and "Committing a
// `.augment/settings.json` to your repository is the recommended way to
// enforce an organizational policy (for example, blocking `git merge`)
// on every cloud agent that runs there"
// (docs.augmentcode.com/cli/permissions, target-audit 2026-09-18,
// #856).
//
// The shape is an ordered array, not a map, and one rule's `permission`
// is an **object**: "`permission` must be an object with a `type`
// field, `{ "type": "deny" }`, not the bare string `"deny"`. A rule
// with a bare-string permission is malformed and is dropped." Order is
// load-bearing too ("first match wins"), so deny rules emit first, then
// `ask` rules as `ask-user`, then allow rules; see buildToolPermissions.
//
// The portable `model` and `effort` become `defaultModel` and
// `defaultThinkingLevel`, which Auggie 1.x reads and 0.x ignores.
//
// A path- or URL-scoped rule such as `Read(src/**)` surfaces a
// coverage note rather than a guess: it has no Augment matcher, since only `terminal` takes one
// (`shellInputRegex`), so flattening it onto a bare `read` would widen
// it to every file on disk. `x-augment.toolPermissions` passes an
// author's own native rules through verbatim, ahead of the translated
// ones. See settings.go.
//
// Commands emit at `.augment/commands/<name>.md`, and ignore specs emit
// at the project-root `.augmentignore`. Both paths respect their output
// overrides.
//
// caps.Supports declares KindRule, KindAgent, KindSkill, KindMCP,
// KindHook, KindCommand, KindIgnore, and KindSettings.
package augment

import (
	"path/filepath"
	"slices"
	"strings"

	"github.com/chemaclass/agnostic-ai/internal/adapters/internal/emit"
	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/spec"
)

const (
	target           = "augment"
	defaultRulesDir  = ".augment/rules"
	defaultAgentsDir = ".augment/agents"
	// defaultSkillsDir is the shared cross-tool skills tree Augment
	// scans (alongside .augment/skills/ and .claude/skills/); codex,
	// amp, zed, crush, openhands, and windsurf already write here, so
	// identical skill folders dedupe under sync.shared-skills.
	defaultSkillsDir   = ".agents/skills"
	defaultCommandsDir = ".augment/commands"
	defaultIgnoreFile  = ".augmentignore"
	// defaultSettingsFile is the project-tier settings file (see the
	// package doc). This adapter sets the `mcpServers`, `hooks`,
	// `toolPermissions`, `defaultModel`, and `defaultThinkingLevel`
	// keys on it; every other key (shell,
	// startupScript, theme, plugin keys) is left alone by
	// emit.MergeJSONFile.
	defaultSettingsFile = ".augment/settings.json"
)

var caps = emit.Capabilities{
	ClaudeSyntax: emit.ClaudeSyntaxSupport{
		Commands: []spec.ClaudeSyntax{spec.ClaudeArguments},
	},
	CommandFields:  emit.CommandFieldCoverage{Dropped: []string{"allowed-tools"}},
	Target:         target,
	Supports:       []spec.Kind{spec.KindRule, spec.KindAgent, spec.KindSkill, spec.KindMCP, spec.KindHook, spec.KindCommand, spec.KindIgnore, spec.KindSettings},
	AgentFields:    []string{"effort"},
	SettingsFields: []string{"effort"},
	Scope:          emit.ScopeCapabilities{Document: "AGENTS.md"},
}

// Adapter emits Augment configs.
type Adapter struct{}

// New returns an Augment adapter.
func New() *Adapter { return &Adapter{} }

// Name returns the target identifier.
func (Adapter) Name() string { return target }

func (Adapter) DefaultEntryPointPath() string { return "AGENTS.md" }

func (Adapter) Capabilities() []spec.Kind { return caps.Supports }

func (Adapter) InlinesRulesIntoEntryPoint() bool { return true }

func (Adapter) ClaudeSyntaxSupport() emit.ClaudeSyntaxSupport { return caps.ClaudeSyntax }

var specVariablePaths = emit.VariablePaths{
	SkillsDir:   defaultSkillsDir,
	AgentsDir:   defaultAgentsDir,
	CommandsDir: defaultCommandsDir,
	RulesDir:    defaultRulesDir,
}

func (Adapter) SpecVariablePaths() *emit.VariablePaths { return &specVariablePaths }

func (Adapter) LoadsEntryPointRules(*config.Config) bool { return true }

func (Adapter) WritesRulesFile() bool { return true }

func (Adapter) CommandFieldCoverage() emit.CommandFieldCoverage { return caps.CommandFields }

func (Adapter) ScopeCapabilities() emit.ScopeCapabilities { return caps.Scope }

func (Adapter) RendersSpecFile(e spec.Entry, _ *config.Config, _ string) bool {
	if e.Kind != spec.KindSettings {
		return true
	}
	settings := []spec.Entry{e}
	permissions, _ := buildToolPermissions(settings, emit.DiscardNotes)
	keys := map[string]any{}
	emit.DiscardNotes.MergeSettingsCustomKeys(keys, settings, target, toolPermissionsKey, mcpServersKey)
	emit.DiscardNotes.MergeSettingsCustomRecordMap(keys, settings, target, mcpServersKey)
	return len(permissions) > 0 || len(keys) > 0 || hasSettingsDefaults(settings)
}

// Emit writes one `.augment/rules/<name>.md` per rule, one
// `.augment/agents/<name>.md` per agent, one shared
// `.agents/skills/<name>/SKILL.md` folder per skill, one native command
// file per command, `.augmentignore`, and merges MCP servers and hooks
// into `.augment/settings.json`. The legacy concatenated
// `.augment-guidelines` document remains opt-in via
// `outputs.augment.rules-file`, scoped to rules only so an agent or
// skill body never leaks into it. The root AGENTS.md entry-point (with
// rule bodies inlined) is written centrally by `sync`, not here.
func (Adapter) Emit(sess *emit.Session, b spec.Bundle, cfg *config.Config, dryRun bool) error {
	if err := emit.ReportUnsupported(caps, b, cfg.OnUnsupported, sess); err != nil {
		return err
	}
	if err := sess.EmitLegacyRulesFile(spec.Bundle{Rules: b.Rules}, cfg, target, emit.MergedOpts{
		Title: "Project guidelines",
	}, dryRun); err != nil {
		return err
	}
	if err := sess.RulesDirectory(b, emit.RulesDirOpts{
		Dir:        emit.OutputRulesDir(cfg, target, defaultRulesDir),
		FormatRule: func(e spec.Entry) string { return emit.WithHeader(ruleMarkdown(e), emit.FormatMarkdown) },
		// Agents and skills emit through their own native surfaces
		// below; a flattened rule-form copy would double-expose both.
		SkipAgents: true,
		SkipSkills: true,
	}, dryRun); err != nil {
		return err
	}
	agentsDir := emit.OutputAgentsDir(cfg, target, defaultAgentsDir)
	if err := (Adapter{}).EmitAgents(sess, b.Agents, agentsDir, dryRun); err != nil {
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
	if err := sess.WriteIgnoreFile(b.Ignores, target, emit.OutputIgnoreFile(cfg, target, defaultIgnoreFile), dryRun); err != nil {
		return err
	}
	return emitSettings(sess, b.MCPs, b.Hooks, b.Settings, emit.OutputMCPFile(cfg, target, defaultSettingsFile), dryRun)
}

func emitCommands(sess *emit.Session, commands []spec.Entry, dir string, dryRun bool) error {
	for _, command := range commands {
		path := filepath.Join(dir, filepath.FromSlash(command.Scope), command.Name+".md")
		resolved := emit.ResolveMeta(command.Meta, target)
		front := map[string]any{}
		var keys []string
		for _, key := range []string{"description", "argument-hint", "model"} {
			if value, ok := resolved[key]; ok {
				front[key] = value
				keys = append(keys, key)
			}
		}
		emit.MergeCustomTargetMeta(front, &keys, command.Meta, target, "description", "argument-hint", "model")
		body := emit.FrontmatterOrdered(front, keys) + "\n" + command.Body
		if err := sess.WriteFile(path, emit.WithHeader(body, emit.FormatMarkdown), dryRun); err != nil {
			return err
		}
	}
	return nil
}

// emitSettings merges MCP servers under `mcpServers` (the exact shape
// emit.MCPSchemaServersMap already produces for Claude Code, Cursor,
// Qoder, and Factory), hooks under `hooks` (see hooks.go), and the
// portable permission policy under `toolPermissions` (see settings.go)
// into `.augment/settings.json` in one `MergeJSONFile` call. Routes
// through emit.MergeJSONFile so the file's other keys (shell,
// startupScript, theme, plugin keys) survive the sync untouched; only
// those three are ever set here.
//
// That file is JSONC: "The files support JSON with Comments (JSONC),
// allowing comments and trailing commas for better documentation"
// (docs.augmentcode.com/cli/config). `encoding/json` rejects both, so
// MergeJSONFile strips JSONC before parsing. Keys survive; comments do
// not, since the document is re-rendered from parsed values, and the
// sync that drops them says so (target-audit 2026-09-11, #725).
//
// Both keys merge in the same call rather than two separate ones.
// MergeJSONFile reads the on-disk file fresh on every call, and during
// sync's collision-detection capture pass writes never reach disk, so
// a second call would read the same pre-write file and produce a
// second, divergent snapshot for the same path from the same target:
// one carrying only `mcpServers`, the other only `hooks`. That trips
// the collision check as though two targets disagreed on the file's
// content, when only this adapter writes it (qoder hit exactly this,
// #629, #718).
// mcpServersKey is the map Augment reads its MCP servers from, and the
// one key here whose values are whole records rather than properties.
const mcpServersKey = "mcpServers"

func emitSettings(sess *emit.Session, mcps, hooks, settings []spec.Entry, path string, dryRun bool) error {
	mcps = sess.Notes().StripMCPDisabled(target, mcps, mcpDisabledNoOpReason)
	mcps = sess.Notes().DropMCPWebSocket(target, mcps, mcpWebSocketGapReason)
	keys := map[string]any{}
	if servers := sess.Notes().BuildMCPServersMap(mcps, emit.MCPSchemaServersMap); servers != nil {
		keys[mcpServersKey] = servers
	}
	if block := buildHooksBlock(hooks, sess.Notes()); block != nil {
		keys[hooksKey] = block
	}
	rules, droppedRules := buildToolPermissions(settings, sess.Notes())
	noteSettingsGaps(droppedRules, sess.Notes())
	if len(rules) > 0 {
		keys[toolPermissionsKey] = rules
	}
	mergeSettingsDefaults(keys, settings, sess.Notes())
	// An `x-augment` block on a settings spec carries the keys this
	// adapter does not model, `shell` and `startupScript` among them,
	// into the same write. `toolPermissions` is excluded:
	// buildToolPermissions already puts an author's native rules at the
	// head of the array, ahead of the translated ones, and Augment
	// takes the first match, so order decides the policy. The general
	// merge appends instead, which would move them (#949, #966).
	//
	// `mcpServers` is excluded for a different reason and unioned by
	// server name below: a server definition is one record, and merging
	// inside one put the hatch's `command` beside the spec's `args`
	// (#974).
	sess.Notes().MergeSettingsCustomKeys(keys, settings, target, toolPermissionsKey, mcpServersKey)
	sess.Notes().MergeSettingsCustomRecordMap(keys, settings, target, mcpServersKey)
	if len(keys) == 0 {
		return nil
	}
	if err := sess.MaterializeNeutralHookScripts(hooks, target, emit.HookScriptsDir(target), dryRun); err != nil {
		return err
	}
	emit.MergeEntriesOf(keys, mcpServersKey)
	return sess.MergeJSONFile(path, keys, dryRun)
}

// mcpDisabledNoOpReason explains, in the flushed coverage note, why
// `disabled: true` on an MCP spec never reaches `.augment/settings.json`:
// no per-server disable key is documented there (see the package doc),
// the same choice claude.go and qoder.go make for their own MCP files.
const mcpDisabledNoOpReason = "no confirmed per-server disable key in .augment/settings.json; use auggie mcp remove to drop the entry instead"

// mcpWebSocketGapReason explains, in the flushed coverage note, why a
// `type: ws` MCP spec never reaches `.augment/settings.json`. Augment
// publishes a closed transport set for `auggie mcp add`, "-t,
// --transport <transport> - stdio|sse|http (default: "stdio")"
// (docs.augmentcode.com/cli/integrations), and names no WebSocket
// transport anywhere in its CLI docs. The shared builder's `ws` branch
// was confirmed against Claude Code, so an inherited `{"type": "ws",
// "url": ...}` here asserts support no Augment sentence backs
// (target-audit 2026-09-18, #855).
const mcpWebSocketGapReason = "WebSocket transport is not supported; Augment documents only stdio, sse, and http"

// AlwaysOnRule reports whether Augment applies r to every prompt: the
// rule's `type` is the vendor default, always_apply.
func (Adapter) AlwaysOnRule(r spec.Entry) bool {
	if custom, _ := emit.CustomTargetMeta(r.Meta, target); custom != nil {
		if t, ok := custom["type"].(string); ok {
			return t == "always_apply"
		}
	}
	return alwaysApplies(emit.ResolveMeta(r.Meta, target))
}

// alwaysApplies reads `alwaysApply`, true when the spec leaves it unset.
func alwaysApplies(m map[string]any) bool {
	if v, ok := m["alwaysApply"].(bool); ok {
		return v
	}
	return true
}

// ruleMarkdown renders one `.augment/rules/<name>.md` file. `type`
// stays absent for the vendor default (`always_apply`); setting the
// spec's generic `alwaysApply: false` (the same field Cursor rules
// already use) switches it to `agent_requested`, which the vendor
// requires a `description` for, so one falls back to the rule name
// exactly like every other adapter's description fallback. An explicit
// `x-augment.type` still overrides either computed value, including to
// the IDE-only `manual` value the package doc calls out. `name` never
// emits: Augment has no such key for rules (see the package doc), so
// it stays excluded even through the x-augment escape hatch. `globs` /
// `alwaysApply` are Cursor's own spelling and have no Augment meaning,
// so neither is copied through.
func ruleMarkdown(e spec.Entry) string {
	resolved := emit.ResolveMeta(e.Meta, target)
	always := alwaysApplies(resolved)
	meta := map[string]any{}
	var keys []string
	if !always {
		meta["type"] = "agent_requested"
		keys = append(keys, "type")
	}
	desc, _ := resolved["description"].(string)
	if desc == "" && !always {
		desc = e.Name
	}
	if desc != "" {
		meta["description"] = desc
		keys = append(keys, "description")
	}
	// "type" is deliberately not excluded: an explicit x-augment.type
	// can still request the IDE-only `manual` value the package doc
	// calls out, or otherwise override the two values computed above.
	emit.MergeCustomTargetMeta(meta, &keys, e.Meta, target, "description", "name", "alwaysApply", "globs")
	front := emit.FrontmatterOrdered(meta, keys)
	body := strings.TrimSpace(e.Body)
	if front == "" {
		return body + "\n"
	}
	if body == "" {
		return front + "\n"
	}
	return front + "\n" + body + "\n"
}

// EmitAgents writes one `<dir>/<name>.md` per agent spec. Agents whose
// spec declares a generic `tools` list get no restriction on Augment
// (see agentMarkdown), so the whole batch surfaces one coverage note
// instead of a silent drop.
func (Adapter) EmitAgents(sess *emit.Session, agents []spec.Entry, dir string, dryRun bool) error {
	sess.ReportEntryNotes(agents, func(entries []spec.Entry) {
		noteUnsupportedAgentEffort(entries, sess.Notes())
	})
	var droppedTools []spec.Entry
	for _, a := range agents {
		path := filepath.Join(dir, a.Name+".md")
		md, dropped := agentMarkdown(a)
		if dropped {
			droppedTools = append(droppedTools, a)
		}
		if err := sess.WriteEntryFile(path, emit.WithHeader(md, emit.FormatMarkdown), dryRun, a); err != nil {
			return err
		}
	}
	sess.ReportEntryNotes(droppedTools, func(agents []spec.Entry) {
		sess.Notes().NoteAgentToolsNoOp(target, agents, "Augment's tool names differ from agnostic-ai's Claude-style tools (the tools allowlist takes view, codebase-retrieval, str-replace-editor, ... on 0.x and only read, bash, edit, write, grep, find, ls, web-fetch on 1.x; disabled_tools takes any tool name); set x-augment.tools / x-augment.disabled_tools directly instead")
	})
	return nil
}

// agentMarkdown renders a single `.augment/agents/<name>.md` file:
// `name` (required, from the spec name) and `description` (falls back
// to the spec name), plus `color` and `model` when the spec sets them,
// followed by the spec body as the agent's system prompt. `name` is
// excluded from the x-augment passthrough so it cannot diverge from
// the filename it also drives. `tools` / `disabled_tools` are excluded
// from the generic per-field copy (see the package doc): only an
// explicit x-augment.tools / x-augment.disabled_tools override reaches
// the frontmatter, via the MergeCustomTargetMeta passthrough below.
// droppedTools reports whether the spec declared the generic `tools`
// field with no x-augment override to rescue it, so the caller can
// fold every such agent into one coverage note per sync.
func agentMarkdown(a spec.Entry) (body string, droppedTools bool) {
	resolved := emit.ResolveMeta(a.Meta, target)
	desc, _ := resolved["description"].(string)
	if desc == "" {
		desc = a.Name
	}
	meta := map[string]any{
		"name":        a.Name,
		"description": desc,
	}
	keys := []string{"name", "description"}
	for _, k := range []string{"color", "model"} {
		if v, ok := resolved[k]; ok {
			meta[k] = v
			keys = append(keys, k)
		}
	}
	if level, ok := agentThinking(a); ok {
		meta["thinking"] = level
		keys = append(keys, "thinking")
	}
	emit.MergeCustomTargetMeta(meta, &keys, a.Meta, target, "name", "description", "color", "model")
	front := emit.FrontmatterOrdered(meta, keys)
	droppedTools = len(emit.ToolNames(a.Meta["tools"])) > 0 && !emit.TargetMetaSets(a.Meta, target, "tools") && !emit.TargetMetaSets(a.Meta, target, "disabled_tools")
	trimmed := strings.TrimSpace(a.Body)
	if trimmed == "" {
		return front + "\n", droppedTools
	}
	return front + "\n" + trimmed + "\n", droppedTools
}

// agentThinking maps the portable `effort` onto the Auggie 1.x agent
// `thinking` key when it is one of effortLevels and `x-augment.thinking`
// is not set, since the explicit key wins.
func agentThinking(a spec.Entry) (string, bool) {
	level, _ := emit.ResolveMeta(a.Meta, target)["effort"].(string)
	if !slices.Contains(effortLevels, level) {
		return "", false
	}
	x, _ := emit.CustomTargetMeta(a.Meta, target)
	if _, explicit := x["thinking"]; explicit {
		return "", false
	}
	return level, true
}

// noteUnsupportedAgentEffort reports an `effort` that has no `thinking`
// level: a value outside effortLevels, or an integer budget. An agent
// that sets `x-augment.thinking` is skipped.
func noteUnsupportedAgentEffort(agents []spec.Entry, collectors ...*emit.Notes) {
	notes := emit.FirstNotes(collectors)
	unsupported := 0
	for _, a := range agents {
		resolved := emit.ResolveMeta(a.Meta, target)
		v := resolved["effort"]
		if v == nil || v == "" {
			continue
		}
		if level, ok := v.(string); ok && slices.Contains(effortLevels, level) {
			continue
		}
		if x, _ := emit.CustomTargetMeta(a.Meta, target); x != nil {
			if _, explicit := x["thinking"]; explicit {
				continue
			}
		}
		unsupported++
	}
	notes.FieldNoOp(target, spec.KindAgent, "effort", unsupported,
		"the agent file has no reasoning effort key for this value; thinking takes off, minimal, low, medium, high or xhigh, or set x-augment.thinking")
}

// AgentCoverage names the agent fields this target writes.
func (Adapter) AgentCoverage() emit.Capabilities { return caps }

// Auggie 1.x only; 0.x documents `${workspaceFolder}` alone.
// https://docs.augmentcode.com/cli/integrations.md#variable-expansion
func (Adapter) MCPEnvRefForms() emit.MCPEnvRefForms {
	return emit.MCPEnvRefForms{
		Env:      spec.EnvRefDollar,
		Headers:  spec.EnvRefDollar,
		URL:      spec.EnvRefDollar,
		Args:     spec.EnvRefDollar,
		Defaults: true,
	}
}
