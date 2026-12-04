// Package qoder emits .qoder/rules/*.md and .qoder/agents/*.md for
// Qoder.
//
// Qoder reads project rules from `.qoder/rules/*.md`: one file per
// rule, each carrying a name and description. Qoder's IDE docs state
// rules content takes precedence over `AGENTS.md` on a conflict; the CLI
// docs load both and give no order. Qoder also reads the cross-tool root
// `AGENTS.md`, which is written centrally by `sync` as a slim pointer
// to the source specs, not by this adapter. Rule activation frontmatter
// preserves description, alwaysApply, trigger, glob, and paths, including
// x-qoder overrides. Without activation fields, Qoder loads rules always.
// Portable scope takes precedence over native activation metadata.
//
// Agents emit as one Markdown file per agent spec at
// `.qoder/agents/<name>.md` (override via outputs.qoder.agents-dir):
// docs.qoder.com/extensions/subagent documents `name` and
// `description` as required frontmatter, plus optional `model`,
// `tools`, `skills`, and `mcpServers`. docs.qoder.com/cli/subagent's
// field reference additionally documents `color` (one of eight named
// values, e.g. `red`, `cyan`, shown while the Subagent runs in the
// TUI); the smaller `/extensions/subagent` page omits it but defers to
// the CLI page as "the complete guide" for the identical
// `.qoder/agents/<name>.md` path, so this adapter emits `color` too
// when a spec sets it, the same shared portable field augment and kilo
// already promote (#588). `tools` renders as a
// comma-separated string (`tools: Read, Grep, Bash`). docs.qoder.com/
// cli/subagent documents two other forms too, a YAML inline array
// (`tools: [Read, Grep, Bash]`) and a YAML block list, so the
// comma-separated form is this adapter's choice among three valid
// options, not the only one the vendor documents (target-audit
// 2026-08-08, #563). Qoder's built-in tool vocabulary is Claude-style
// (`Bash`, `Edit`, `Write`, `Glob`, `Grep`, `Read`, `WebFetch`,
// `WebSearch`), so agnostic-ai's generic `tools` list passes through
// safely here: joined into the comma form on emit and split back into a
// list on `import qoder`. That is the opposite of kilo and augment,
// whose vendor tool vocabularies differ from agnostic-ai's and which
// drop a generic `tools` list with a coverage note instead of guessing
// a translation; qoder is the one target where passthrough is confirmed
// safe.
//
// The native skills tree stays separate even though Qoder CLI 1.1.11 also reads .agents/skills.
//
// MCP servers merge into `.qoder/settings.json` (override via
// outputs.qoder.mcp-file) under a root `mcpServers` map. See mcp.go for
// the emitted field set.
//
// That file replaced the project-root `.mcp.json` in #641. Both are
// documented project-level locations on
// docs.qoder.com/cli/mcp-reference's own scope table, but `.mcp.json`
// is the identical literal path Claude Code writes, and the two
// adapters only shared it while their emitted bytes stayed identical.
// They no longer can: Qoder documents nine per-server fields Claude
// Code does not (`trust`, `includeTools`, `excludeTools`,
// `alwaysAllow`, a working `disabled`, and more), Claude Code documents
// four Qoder does not (`headersHelper`, `alwaysLoad`, and its own
// `oauth` and `timeout` shapes), and a spec using any of them would
// have made two adapters write different bytes to one path. That trips
// sync's collision check as a hard error, on a pair of targets both in
// the default set. Moving to Qoder's own file removes the shared path
// instead of arbitrating it.
//
// One migration note: a `.mcp.json` left behind by an older
// agnostic-ai still loads, and the vendor's precedence order puts it
// ahead of `.qoder/settings.json` for a same-named server. Sync cannot
// sweep it, since a JSON file carries no provenance header and the file
// may well belong to Claude Code. A Qoder-only project should delete it
// by hand once.
//
// Commands emit as one Markdown file per command spec at
// `.qoder/commands/<name>.md` (override via outputs.qoder.commands-dir):
// docs.qoder.com/cli/commands tables the project-level location as
// `.qoder/commands/<command_name>.md`, "Recommended (team sharing)",
// and corroborates the same path for the IDE at
// docs.qoder.com/user-guide/commands ("Project Commands", "Only
// effective in the current project root directory and its
// subdirectories"), so this is not a CLI-only surface. The CLI page's
// field table documents exactly two frontmatter keys: `description`
// (Required: Yes) and `name` (Required: No, "serves only as the
// display name in the TUI; the invocation name is always derived from
// the file path"). Since the filename already drives invocation the
// same way it does for kilo and trae, this adapter never writes `name`
// and always writes `description`, falling back to the command's name
// when the spec has none rather than leave a required key blank.
// Subdirectories under `.qoder/commands/` namespace with `:` per the
// CLI page's naming conventions, the same convention augment
// documents; this adapter still writes every command flat, since the
// generic Command spec carries no subdirectory segment to route
// through. One precedence quirk worth flagging rather than silently
// hitting later: the CLI page states "If a command with the same name
// exists at both the project-level and User-Level, the User-Level
// command takes precedence and overrides the project-level command
// with the same name" — backwards from the read-order most targets
// document, and this adapter has no reach into the user-level tier
// (`~/.qoder/commands/`) to warn about a collision. The IDE page
// describes different UI behavior for the same case ("a scope
// indicator will be attached in the list for easy distinction"
// rather than an override), so the two products may not resolve a
// same-named pair identically; either way, a project-level command
// this adapter writes can be shadowed by a user-level file this
// adapter never touches.
//
// Hooks merge into that same `.qoder/settings.json` file under a
// `hooks` key. The hookLifecycle list in hooks.go orders the events
// documented at docs.qoder.com/cli/hooks-reference. The adapter writes
// `event:` verbatim. Qoder nests hooks
// the same way Claude Code does:
// `{"hooks": {"<Event>": [{"matcher": ..., "hooks": [{"type":
// "command", "command": ..., ...}]}]}}`. The PreToolUse/PostToolUse
// matcher is also Claude's own tool-name vocabulary ("e.g. Bash, Write,
// Edit, Read, Glob, Grep; MCP tool names like mcp__server__tool"), so a
// matcher carried over from a Claude spec matches, unlike openhands and
// windsurf. See hooks.go for the field mapping and the vendor quote for
// each field's semantics; see mcp.go's emitSettings for why the
// `mcpServers` and `hooks` keys merge in one write rather than two.
// Generic command, HTTP, and prompt handlers emit their documented fields.
// Other handler types produce a coverage note. Import does not recover hooks.
// Settings specs join that write: `model` maps to `model.name`, while
// allow, deny, and ask permission lists map directly. Native sibling
// fields inside both objects are preserved. With memory.personal: repo
// and a gitignored settings file, the repo store joins
// permissions.additionalDirectories, which Qoder approves writes in.
package qoder

import (
	"path/filepath"
	"slices"
	"strings"

	"github.com/chemaclass/agnostic-ai/internal/adapters/internal/emit"
	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/spec"
)

var hookPaths = emit.DeclareHookPaths(target, emit.HookPaths{ProjectRootVariable: "QODER_PROJECT_DIR"})

func (Adapter) HookPaths() emit.HookPaths { return hookPaths }

const (
	target             = "qoder"
	defaultDir         = ".qoder/rules"
	defaultAgentsDir   = ".qoder/agents"
	defaultSkillsDir   = ".qoder/skills"
	defaultCommandsDir = ".qoder/commands"
	defaultMCPFile     = ".qoder/settings.json"
)

var caps = emit.Capabilities{
	CommandFields: emit.CommandFieldCoverage{Dropped: []string{"allowed-tools", "argument-hint", "model"}},
	Target:        target,
	Supports:      []spec.Kind{spec.KindRule, spec.KindAgent, spec.KindSkill, spec.KindMCP, spec.KindHook, spec.KindCommand, spec.KindSettings},
	AgentFields:   []string{"effort", "mcpServers", "maxTurns", "background", "hooks", "permissionMode"},
	Scope:         emit.ScopeCapabilities{Filters: true, ListSelectors: true},
}

// Adapter emits Qoder configs.
type Adapter struct{}

// New returns a Qoder adapter.
func New() *Adapter { return &Adapter{} }

// Name returns the target identifier.
func (Adapter) Name() string { return target }

func (Adapter) DefaultEntryPointPath() string { return "AGENTS.md" }

func (Adapter) Capabilities() []spec.Kind { return caps.Supports }

var specVariablePaths = emit.VariablePaths{
	SkillsDir: defaultSkillsDir,
	AgentsDir: defaultAgentsDir,
	RulesDir:  defaultDir,
	MCPFile:   defaultMCPFile,
}

func (Adapter) SpecVariablePaths() *emit.VariablePaths { return &specVariablePaths }

func (Adapter) LoadsEntryPointRules(*config.Config) bool { return true }

func (Adapter) CommandFieldCoverage() emit.CommandFieldCoverage { return caps.CommandFields }

func (Adapter) ScopeCapabilities() emit.ScopeCapabilities { return caps.Scope }

func (Adapter) RendersSpecFile(e spec.Entry, _ *config.Config, _ string) bool {
	if e.Kind != spec.KindSettings {
		return true
	}
	settings := []spec.Entry{e}
	keys := map[string]any{}
	emit.DiscardNotes.MergeSettingsCustomKeys(keys, settings, target, qoderMCPKey)
	emit.DiscardNotes.MergeSettingsCustomRecordMap(keys, settings, target, qoderMCPKey)
	return emit.DiscardNotes.SettingsModel(settings, target) != "" || emit.SettingsPermissions(settings) != nil || len(keys) > 0
}

// Emit writes one .md per rule into the rules directory (default
// `.qoder/rules`), one .md per agent into the agents directory (default
// `.qoder/agents`), one folder per skill into the skills directory
// (default `.qoder/skills`, Qoder's native Agent Skills layout; a flat
// file there never loads as a skill), one .md per command into the
// commands directory (default `.qoder/commands`), plus a merged
// `.qoder/settings.json` for MCP servers and hooks.
func (Adapter) Emit(sess *emit.Session, b spec.Bundle, cfg *config.Config, dryRun bool) error {
	if err := emit.ReportUnsupported(caps, b, cfg.OnUnsupported, sess); err != nil {
		return err
	}
	if err := sess.RulesDirectory(b, emit.RulesDirOpts{
		Dir:        emit.OutputRulesDir(cfg, target, defaultDir),
		FormatRule: ruleMarkdown,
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
	return emitSettings(sess, cfg, b.MCPs, b.Hooks, b.Settings, emit.OutputMCPFile(cfg, target, defaultMCPFile), dryRun)
}

// EmitAgents writes one `<dir>/<name>.md` per agent spec.
func (Adapter) EmitAgents(sess *emit.Session, agents []spec.Entry, dir string, dryRun bool) error {
	sess.ReportEntryNotes(agents, func(entries []spec.Entry) {
		noteAgentPolicyGaps(entries, sess.Notes())
	})
	for _, a := range agents {
		path := filepath.Join(dir, a.Name+".md")
		a = emit.WithValidAgentLimitsInto(sess.NotesForPath(path), a, target, emit.AgentMaxTurns, emit.AgentBackground)
		body := emit.WithHeader(agentMarkdown(a), emit.FormatMarkdown)
		if err := sess.WriteEntryFile(path, body, dryRun, a); err != nil {
			return err
		}
	}
	return nil
}

// agentMarkdown renders one `.qoder/agents/<name>.md` file. `name`
// (from the spec name) and `description` (falls back to the spec name)
// are Qoder's required frontmatter keys; `model`, `tools`, `color`,
// `skills`, and `mcpServers` are its documented optional ones (see the
// package doc). `tools` joins agnostic-ai's generic list into Qoder's
// comma-separated string form; a spec that already wrote a plain
// string (e.g. via x-qoder) passes through unchanged. `color` is a
// shared portable concept augment.go and kilo.go already promote the
// same way (#588). `skills` and `mcpServers` pass through whatever
// shape the spec declares, since Qoder defines no agnostic-ai-native
// format for either.
//
// `memory` passes through too (#953). Qoder's field reference gives it
// this project's exact enum, "| `memory` | No | `user`, `project`,
// `local` | Persistent memory scope for this Subagent. Only active
// when global automatic memory is enabled", and reaches it only
// through this file: "Use Markdown configuration when you need
// `timeoutMins`, `temperature`, `hooks`, `memory`, `background`, or
// `isolation`". No translation, the values match. The vendor's
// conditional is top-level `autoMemoryEnabled`, default false.
func agentMarkdown(a spec.Entry) string {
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
	if model, _ := resolved["model"].(string); model != "" {
		meta["model"] = model
		keys = append(keys, "model")
	}
	if tools := qoderToolsString(resolved["tools"]); tools != "" {
		meta["tools"] = tools
		keys = append(keys, "tools")
	}
	for _, k := range []string{"color", "skills", "mcpServers", "effort", "permissionMode", "memory", "hooks", "maxTurns", "background"} {
		if v, ok := resolved[k]; ok {
			meta[k] = v
			keys = append(keys, k)
		}
	}
	emit.MergeCustomTargetMeta(meta, &keys, a.Meta, target,
		"name", "description", "model", "tools", "color", "skills", "mcpServers", "effort", "permissionMode", "memory", "hooks", "maxTurns", "background")
	front := emit.FrontmatterOrdered(meta, keys)
	trimmed := strings.TrimSpace(a.Body)
	if trimmed == "" {
		return front + "\n"
	}
	return front + "\n" + trimmed + "\n"
}

// qoderToolsString renders the generic `tools` field as Qoder's
// documented comma-separated string: `tools: Read, Grep, Bash`, no
// list syntax. A list joins with ", "; a spec that already wrote a
// plain string (typically via x-qoder.tools) passes through unchanged.
// Returns "" when tools is absent or empty, so the caller omits the key
// entirely rather than writing an empty one.
func qoderToolsString(v any) string {
	if s, ok := v.(string); ok {
		return s
	}
	return strings.Join(emit.StringSlice(v), ", ")
}

// AlwaysOnRule reports whether Qoder loads r always, per the activation
// table on its target page: `trigger` wins, then `alwaysApply`, then
// `paths` makes it file matching, and no activation field loads always.
func (Adapter) AlwaysOnRule(r spec.Entry) bool {
	meta := ruleActivation(r)
	if trigger, ok := meta["trigger"].(string); ok {
		return trigger == "always_on"
	}
	if always, ok := meta["alwaysApply"].(bool); ok {
		return always
	}
	_, paths := meta["paths"]
	return !paths
}

// ruleMarkdown preserves native activation without changing its field shapes.
func ruleMarkdown(e spec.Entry) string {
	meta := ruleActivation(e)
	body := "# " + e.Name + "\n\n" + e.Body
	if len(meta) > 0 {
		body = emit.Frontmatter(meta) + "\n" + body
	}
	return emit.WithHeader(body, emit.FormatMarkdown)
}

// ruleActivation returns the frontmatter ruleMarkdown writes for e.
func ruleActivation(e spec.Entry) map[string]any {
	resolved := emit.ResolveMeta(e.Meta, target)
	meta := map[string]any{}
	for _, key := range []string{"description", "alwaysApply", "trigger", "glob", "paths"} {
		if value, exists := resolved[key]; exists {
			meta[key] = value
		}
	}
	if e.EffectiveScope() != "" && !slices.Contains(e.NativeRuleTargets(), target) {
		// Qoder treats alwaysApply:false as manual, so only the normalized
		// paths may select a portable scoped rule.
		delete(meta, "alwaysApply")
		delete(meta, "trigger")
		delete(meta, "glob")
		meta["paths"] = e.Meta["paths"]
	}
	return meta
}

// AgentCoverage names the agent fields this target writes.
func (Adapter) AgentCoverage() emit.Capabilities { return caps }
