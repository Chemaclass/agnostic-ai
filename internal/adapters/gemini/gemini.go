// Package gemini emits Gemini CLI configs.
//
// The project-root `GEMINI.md` is written centrally by `sync` as a
// slim pointer to the source specs (one body shared with every other
// target's entry-point file). When `outputs.gemini.rules-file` is set,
// this adapter instead writes the legacy concatenated layout at that
// path so users on older workflows keep their behavior.
//
// Agents emit as one native subagent Markdown file per agent under
// `.gemini/agents/<name>.md`: "Custom agents are defined as Markdown
// files (`.md`) with YAML frontmatter ... Project-level:
// `.gemini/agents/*.md` (Shared with your team)"
// (geminicli.com/docs/core/subagents, cross-confirmed by `/agents
// reload`, which "Rescans agent directories (`~/.gemini/agents` and
// `.gemini/agents`)"; target-audit 2026-09-11, #733). That surface is
// what buys automatic delegation, an isolated context window, `@name`
// invocation, and the `/agents` listing. Up to this release agents
// emitted as a slash-command TOML instead, which made an agent a prompt
// the user had to type rather than a subagent Gemini could delegate to,
// and shared both a directory and a `<name>.toml` filename with
// commands, so a same-named agent and command overwrote each other.
// Set `outputs.gemini.emit-agents-as-commands: true` to keep writing
// that TOML alongside the native file, the same opt-in shape
// `emit-skills-as-commands` already has; off by default so the two
// surfaces do not carry the same agent twice and the filename collision
// stays closed. A managed TOML a prior sync left at the old path is
// swept for every current agent name when the key is off.
//
// Frontmatter carries the two required fields, `name` and `description`
// (the latter falling back to the spec name), plus `kind`, `model`,
// `temperature`, `max_turns`, and `timeout_mins` when declared. The body
// is the system prompt. `mcp_servers` (inline per-agent MCP servers)
// passes through when set, top-level or under `x-gemini`. Gemini's docs
// call it `mcpServers`, but its agent loader rejects that key, so an
// `x-gemini.mcpServers` is written as `mcp_servers` with a note.
//
// `tools` is the one field that needs translating. Gemini names its own
// tools (`read_file`, `write_file`, `replace`, `glob`, `grep_search`,
// `run_shell_command`, `web_fetch`, `google_web_search`;
// geminicli.com/docs/reference/tools), which shares no spelling with
// agnostic-ai's Claude-style set, so this adapter maps the eight generic
// names onto them. A mixed list keeps the known names with a coverage
// note. Sync refuses a restriction if no names map because omitting
// tools would grant every tool from the parent session. Set
// `x-gemini.tools` to write Gemini's own vocabulary directly, including
// the documented `*`, `mcp_*`, and `mcp_<server>_*` wildcards; that
// override always wins outright over the translated form.
//
// Skills emit natively as one folder per skill under `.gemini/skills/<name>/`
// (SKILL.md + bundled assets), the workspace tier Gemini CLI scans.
// Gemini CLI also scans the cross-tool `.agents/skills/` alias at the
// same tier, and within a tier that alias takes precedence over
// `.gemini/skills/` for a same-named skill
// (geminicli.com/docs/cli/skills/, target-audit 2026-08-08, #563).
// Gemini CLI resolves that itself at discovery time, so this adapter
// adds no conflict detection of its own. Setting
// `outputs.gemini.emit-skills-as-commands: true` additionally writes a
// TOML per skill with a `skill-` filename prefix.
//
// MCP stdio servers accept an optional `cwd` (working directory for the
// server process), the same field Codex documents; it is part of the
// cross-tool MCP spec, not a gemini-only extension. Every mcpServers.<name>
// entry, regardless of transport, also accepts `timeout` (milliseconds),
// `trust` (bypass tool-call confirmations), `description`, `includeTools`,
// and `excludeTools`; all five pass through verbatim
// (geminicli.com/docs/reference/configuration.md, target-audit
// 2026-09-03, #661).
//
// Hooks use nested command handlers in `hooks.<event>[].hooks`. Portable
// timeout values are seconds and become milliseconds. Native handler groups
// under x-gemini.hooks preserve per-command metadata and sequential execution
// through import (geminicli.com/docs/hooks/reference/, #762).
//
// Settings map the portable model to `model.name` in `.gemini/settings.json`.
// Native model siblings and unrelated settings survive sync. `x-gemini`
// settings pass through; portable permissions produce a coverage note.
//
// Ignore specs emit as `.geminiignore` (override via
// outputs.gemini.ignore-file), gitignore syntax under a `#` provenance
// header: "Create a file named `.geminiignore` in the root of your
// project directory" (geminicli.com/docs/cli/gemini-ignore/,
// target-audit 2026-08-27, #625). `.aiexclude` belongs to Gemini Code
// Assist, a separate product, and appears nowhere in Gemini CLI's
// configuration reference, so the adapter sweeps the managed copy it
// wrote there up to v0.49.
package gemini

import (
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"github.com/chemaclass/agnostic-ai/internal/adapters/internal/emit"
	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/spec"
)

const (
	target             = "gemini"
	defaultCommandsDir = ".gemini/commands"
	// defaultAgentsDir is Gemini CLI's project-level subagent
	// directory: "Project-level: `.gemini/agents/*.md` (Shared with
	// your team)" (geminicli.com/docs/core/subagents).
	defaultAgentsDir    = ".gemini/agents"
	defaultSkillsDir    = ".gemini/skills"
	defaultSettingsFile = ".gemini/settings.json"
	defaultIgnoreFile   = ".geminiignore"
	// legacyIgnoreFile is the ignore default up to v0.49. `.aiexclude` is
	// Gemini Code Assist's file, not Gemini CLI's, so every pattern we
	// wrote there went unread. Sync sweeps the managed copy after
	// emitting to the current default: an ignore file that looks
	// applied but is not hides secrets less well than none at all. The
	// sweep is skipped when the active path matches, i.e. the user
	// opted back in via `outputs.gemini.ignore-file`.
	legacyIgnoreFile    = ".aiexclude"
	skillFilenamePrefix = "skill-"
)

var caps = emit.Capabilities{
	CommandFields:       emit.CommandFieldCoverage{Dropped: []string{"allowed-tools", "argument-hint", "model"}},
	Target:              target,
	Supports:            []spec.Kind{spec.KindAgent, spec.KindSkill, spec.KindRule, spec.KindHook, spec.KindMCP, spec.KindCommand, spec.KindIgnore, spec.KindSettings},
	AgentFields:         []string{"maxTurns"},
	ForeignClaudeModels: emit.ClaudeModelNames,
	AgentFieldReasons: map[string]string{
		"mcpServers": "sync writes no inline agent server here; set x-gemini.mcp_servers",
	},
	Scope: emit.ScopeCapabilities{Document: "GEMINI.md"},
}

func capabilities(cfg *config.Config) emit.Capabilities {
	coverage := caps
	if emit.EmitSkillsAsCommands(cfg, target) {
		coverage.SkillFields.AdditionalFields = func(skill spec.Entry) map[string]any {
			fields, keys := commandCustomMeta(skill)
			preserved := map[string]any{}
			var native strings.Builder
			for _, key := range keys {
				native.Reset()
				if emit.WriteTOMLValue(&native, key, fields[key]) {
					preserved[key] = fields[key]
				}
			}
			return preserved
		}
	}
	return coverage
}

// Adapter emits Gemini CLI configs.
type Adapter struct{}

// New returns a Gemini adapter.
func New() *Adapter { return &Adapter{} }

// Name returns the target identifier.
func (Adapter) Name() string { return target }

func (Adapter) DefaultEntryPointPath() string { return "GEMINI.md" }

var specVariablePaths = emit.VariablePaths{SkillsDir: defaultSkillsDir,
	CommandsDir: defaultCommandsDir,
	MCPFile:     defaultSettingsFile}

func (Adapter) SpecVariablePaths() *emit.VariablePaths { return &specVariablePaths }

func (Adapter) WritesRulesFile() bool { return true }

func (Adapter) InlinesRulesIntoEntryPoint() bool { return true }

// NamespacedCommands reports that Gemini CLI reads `git/commit.toml` as
// the command `git:commit`.
func (Adapter) NamespacedCommands() bool { return true }

func (Adapter) Capabilities() []spec.Kind { return caps.Supports }

func (Adapter) CommandFieldCoverage() emit.CommandFieldCoverage { return caps.CommandFields }

func (Adapter) ScopeCapabilities() emit.ScopeCapabilities { return caps.Scope }

func (Adapter) RendersSpecFile(e spec.Entry, cfg *config.Config, _ string) bool {
	if e.Kind != spec.KindSettings {
		return true
	}
	settings := emit.WithoutForeignClaudeModels(capabilities(cfg), spec.Bundle{Settings: []spec.Entry{e}}).Settings
	keys := map[string]any{}
	emit.DiscardNotes.MergeSettingsCustomKeys(keys, settings, target, "mcpServers")
	emit.DiscardNotes.MergeSettingsCustomRecordMap(keys, settings, target, "mcpServers")
	protected, _ := spec.ProtectedPaths(settings)
	return emit.DiscardNotes.SettingsModel(settings, target) != "" || len(keys) > 0 || len(protected) > 0
}

func (Adapter) MCPTransports() emit.MCPTransports {
	return emit.MCPTransports{NoWebSocket: true}
}

// ForeignClaudeModels lists the Claude model names the agent `model` key cannot load.
func (Adapter) ForeignClaudeModels() []string { return caps.ForeignClaudeModels }

// Emit writes one native subagent per agent under `.gemini/agents/`
// (plus a command TOML per agent when opted in), one TOML per command
// under `.gemini/commands/`, one native skill folder per skill under
// `.gemini/skills/` (plus a TOML per skill when opted in),
// `.gemini/settings.json`, `.geminiignore`, the protect hook script
// when settings protect paths, and—when opted in via
// outputs.gemini.rules-file—a legacy concatenated rules document. The
// project-root GEMINI.md is written by `sync`, not here.
func (Adapter) Emit(sess *emit.Session, b spec.Bundle, cfg *config.Config, dryRun bool) error {
	coverage := capabilities(cfg)
	if err := emit.ReportUnsupported(coverage, b, cfg.OnUnsupported, sess); err != nil {
		return err
	}
	b = emit.WithoutForeignClaudeModels(coverage, b)
	protected, err := spec.ProtectedPaths(b.Settings)
	if err != nil {
		return err
	}
	hooks := b.HooksFor(target)
	emitted := hooks
	if len(protected) > 0 {
		emitted = append(slices.Clone(hooks), protectHook())
	}

	commandsDir := emit.OutputCommandsDir(cfg, target, defaultCommandsDir)

	agentsDir := emit.OutputAgentsDir(cfg, target, defaultAgentsDir)
	if err := (Adapter{}).EmitAgents(sess, b.Agents, agentsDir, dryRun); err != nil {
		return err
	}
	if err := emitAgentCommands(sess, b.Agents, commandsDir, cfg, dryRun); err != nil {
		return err
	}
	if err := emitCommands(sess, b.Commands, commandsDir, dryRun); err != nil {
		return err
	}
	skillsDir := emit.OutputSkillsDir(cfg, target, defaultSkillsDir)
	if err := sess.WriteSkillFolders(b.Skills, target, skillsDir, dryRun); err != nil {
		return err
	}
	if emit.EmitSkillsAsCommands(cfg, target) {
		if err := emitSkillCommands(sess, b.Skills, commandsDir, dryRun); err != nil {
			return err
		}
	}
	if err := sess.EmitLegacyRulesFile(b, cfg, target, emit.MergedOpts{Title: "GEMINI.md"}, dryRun); err != nil {
		return err
	}
	if err := emitSettings(sess, b, cfg, emitted, SettingsFilePath(cfg), dryRun); err != nil {
		return err
	}
	if err := emitProtectScript(sess, protected, dryRun); err != nil {
		return err
	}
	ignoreFile := emit.OutputIgnoreFile(cfg, target, defaultIgnoreFile)
	if err := sess.WriteIgnoreFile(b.Ignores, target, ignoreFile, dryRun); err != nil {
		return err
	}
	if ignoreFile != legacyIgnoreFile {
		if err := sess.RemoveGenerated(legacyIgnoreFile, dryRun); err != nil {
			return err
		}
	}
	return sess.MaterializeHookScripts(hooks, target, dryRun)
}

// emitSettings writes (or merges into) .gemini/settings.json with the
// `mcpServers`, `hooks`, and settings keys. Routes through a nested merge so
// any user-managed Gemini settings survive the sync.
func emitSettings(sess *emit.Session, b spec.Bundle, cfg *config.Config, hooks []spec.Entry, path string, dryRun bool) error {
	keys := map[string]any{}
	if err := includeMemoryDirectory(sess, keys, cfg, path, dryRun); err != nil {
		return err
	}
	if servers := buildMCPServers(b.MCPs); len(servers) > 0 {
		keys["mcpServers"] = servers
	}
	if block := buildHooks(sess, hooks); len(block) > 0 {
		keys["hooks"] = block
	}
	if model := sess.Notes().SettingsModel(b.Settings, target); model != "" {
		keys["model"] = map[string]any{"name": model}
	}
	sess.Notes().FieldNoOp(target, spec.KindSettings, "permissions", emit.SpecsWithPermissions(b.Settings),
		"portable permission lists have no Gemini mapping; use x-gemini for native settings")
	sess.Notes().MergeSettingsCustomKeys(keys, b.Settings, target, "mcpServers")
	sess.Notes().MergeSettingsCustomRecordMap(keys, b.Settings, target, "mcpServers")
	if slices.Contains(cfg.Builtins, emit.MemoryBuiltin) && emit.PersonalMemoryLeavesCheckoutIn(cfg, path, settingsKinds, target) {
		claimMemoryDirectories(sess, keys, path, dryRun)
	}
	// Hook entries sync did not write stay; sync claims only its own,
	// x-gemini hooks included, once they joined the block (#1858).
	value, ok, err := sess.OwnedEventLists(path, "hooks", keys["hooks"], dryRun)
	if err != nil {
		return fmt.Errorf("gemini hooks: %w", err)
	}
	if ok {
		keys["hooks"] = value
	} else {
		delete(keys, "hooks")
	}
	if len(keys) == 0 {
		return nil
	}
	// A ledger from before per-entry claims holds the whole key; releasing
	// item claims already takes out sync's entries, the protect hook too.
	if _, writing := keys["hooks"]; !writing && !sess.ClaimsItemsUnder(path, "hooks") {
		existing := sess.ExistingJSONObject(path, "hooks", dryRun)
		if kept, stale := withoutProtectHook(existing); stale {
			// No hook spec is left, so hooks sync wrote are retired too.
			keys["hooks"] = emit.RetiredJSONValue(existing, kept)
			if len(kept) == 0 {
				keys["hooks"] = emit.RemoveJSONKey
			}
		}
	}
	emit.MergeEntriesOf(keys, "mcpServers")
	return sess.MergeJSONFileNested(path, keys, []string{"model", "hooks", "context"}, dryRun)
}

// settingsKinds are the gitignore.commit kinds that write settings.json.
// Only they keep the repo store's absolute path out of it.
var settingsKinds = []string{"settings", "mcps", "hooks"}

// RepoMemoryFiles names settings.json, whose context.includeDirectories
// holds the repo store of personal memory once memory.personal is repo.
func (Adapter) RepoMemoryFiles(cfg *config.Config) []string {
	path := SettingsFilePath(cfg)
	if !emit.RepoMemoryFile(cfg, path, settingsKinds, target) {
		return nil
	}
	return []string{path}
}

// includeMemoryDirectory adds the repo store of personal memory to
// context.includeDirectories when it lies outside the checkout, so Gemini
// CLI's file tools can save there. The user's own entries stay.
func includeMemoryDirectory(sess *emit.Session, keys map[string]any, cfg *config.Config, path string, dryRun bool) error {
	if !slices.Contains(cfg.Builtins, emit.MemoryBuiltin) || !emit.PersonalMemoryLeavesCheckoutIn(cfg, path, settingsKinds, target) {
		return nil
	}
	dir, err := sess.PersonalMemoryDirForIn(cfg, path, settingsKinds, target)
	if err != nil {
		return err
	}
	if err := sess.CreateRepoMemoryStore(cfg, dir, dryRun); err != nil {
		return err
	}
	keys["context"] = map[string]any{"includeDirectories": []any{filepath.ToSlash(dir)}}
	return nil
}

func claimMemoryDirectories(sess *emit.Session, keys map[string]any, path string, dryRun bool) {
	context, ok := keys["context"].(map[string]any)
	if !ok {
		return
	}
	planned, ok := context["includeDirectories"].([]any)
	if !ok {
		return
	}
	existing, _ := sess.ExistingJSONObject(path, "context", dryRun)["includeDirectories"].([]any)
	merged, claims := sess.MergeOwnedLists(path, []string{"context"},
		map[string][]any{"includeDirectories": existing},
		map[string][]any{"includeDirectories": planned})
	context["includeDirectories"] = emit.ClaimedJSONItems(merged["includeDirectories"], claims["includeDirectories"])
}

func buildMCPServers(mcps []spec.Entry) map[string]any {
	return emit.MCPServersBy(mcps, buildMCPServer)
}

func buildMCPServer(e spec.Entry) map[string]any {
	transport, _ := e.Meta["type"].(string)
	if transport == "" {
		transport = "stdio"
	}
	out := map[string]any{}
	switch transport {
	case "stdio":
		if cmd, _ := e.Meta["command"].(string); cmd != "" {
			out["command"] = cmd
		}
		if args := emit.StringSlice(e.Meta["args"]); len(args) > 0 {
			out["args"] = args
		}
		if cwd, _ := e.Meta["cwd"].(string); cwd != "" {
			out["cwd"] = cwd
		}
	case "http":
		// Gemini CLI uses `httpUrl` for the streamable-HTTP endpoint.
		if url, _ := e.Meta["url"].(string); url != "" {
			out["httpUrl"] = url
		}
		if h := emit.StringMap(e.Meta["headers"]); len(h) > 0 {
			out["headers"] = h
		}
	case "sse":
		// Gemini CLI uses `url` for the SSE endpoint (not `httpUrl`).
		if url, _ := e.Meta["url"].(string); url != "" {
			out["url"] = url
		}
		if h := emit.StringMap(e.Meta["headers"]); len(h) > 0 {
			out["headers"] = h
		}
	}
	if env := emit.StringMap(e.Meta["env"]); len(env) > 0 {
		out["env"] = env
	}
	// timeout, trust, description, includeTools, excludeTools are
	// documented on every mcpServers.<name> entry regardless of
	// transport (geminicli.com/docs/reference/configuration.md), so
	// they land here rather than in the transport-specific branches
	// above. See #661.
	if timeout, ok := emit.IntField(e.Meta, "timeout"); ok {
		out["timeout"] = timeout
	}
	if trust, _ := e.Meta["trust"].(bool); trust {
		out["trust"] = true
	}
	if desc, _ := e.Meta["description"].(string); desc != "" {
		out["description"] = desc
	}
	if include := emit.StringSlice(e.Meta["includeTools"]); len(include) > 0 {
		out["includeTools"] = include
	}
	if exclude := emit.StringSlice(e.Meta["excludeTools"]); len(exclude) > 0 {
		out["excludeTools"] = exclude
	}
	native, _ := e.Meta["x-gemini"].(map[string]any)
	if oauth, ok := native["oauth"].(map[string]any); ok {
		out["oauth"] = oauth
	}
	return out
}

// emitAgentCommands writes the legacy `<dir>/<name>.toml` slash command
// per agent, the only agent surface this adapter had before agents moved
// to `.gemini/agents/` (#733). It is opt-in via
// `outputs.gemini.emit-agents-as-commands`, for a project that wants to
// keep typing `/name`; with the key off, a managed TOML a prior sync
// left at that path is swept instead. The sweep runs before
// emitCommands, so a command spec sharing the agent name still gets its
// own file written in the same run.
func emitAgentCommands(sess *emit.Session, agents []spec.Entry, dir string, cfg *config.Config, dryRun bool) error {
	asCommands := emit.EmitAgentsAsCommands(cfg, target)
	for _, a := range agents {
		if asCommands {
			if err := writeCommandTOML(sess, dir, a.Name, a, dryRun); err != nil {
				return err
			}
			continue
		}
		path, err := commandPath(dir, a.Name)
		if err != nil {
			continue
		}
		if err := sess.RemoveGenerated(path, dryRun); err != nil {
			return err
		}
	}
	return nil
}

// emitCommands writes one TOML per command spec under
// `.gemini/commands/`. Commands are the native slash-prompt surface, so
// they emit with their bare name (no `skill-` prefix).
func emitCommands(sess *emit.Session, commands []spec.Entry, dir string, dryRun bool) error {
	for _, c := range commands {
		if err := writeCommandTOML(sess, dir, c.Name, c, dryRun); err != nil {
			return err
		}
	}
	return nil
}

func emitSkillCommands(sess *emit.Session, skills []spec.Entry, dir string, dryRun bool) error {
	for _, s := range skills {
		if err := writeCommandTOML(sess, dir, skillFilenamePrefix+s.Name, s, dryRun); err != nil {
			return err
		}
	}
	return nil
}

// commandPath is where Gemini looks for the command name: it names
// `git/commit.toml` `/git:commit`, so each colon becomes a folder
// (geminicli.com/docs/cli/custom-commands). Windows cannot store a colon
// in a file name.
func commandPath(dir, name string) (string, error) {
	for _, segment := range strings.Split(name, ":") {
		if segment == "" || segment == "." || segment == ".." {
			return "", fmt.Errorf("gemini command %s: invalid namespace segment", name)
		}
	}
	return filepath.Join(dir, strings.ReplaceAll(name, ":", string(filepath.Separator))+".toml"), nil
}

func writeCommandTOML(sess *emit.Session, dir, name string, e spec.Entry, dryRun bool) error {
	path, err := commandPath(dir, name)
	if err != nil {
		return err
	}
	if namespace, _, nested := strings.Cut(name, ":"); nested {
		if err := sess.ClearStaleStreamHost(filepath.Join(dir, namespace), dryRun); err != nil {
			return err
		}
	}
	return sess.WriteEntryFile(path, emit.HeaderBlock(emit.FormatTOML)+commandTOML(e), dryRun, e)
}

func commandCustomMeta(e spec.Entry) (map[string]any, []string) {
	return emit.CustomTargetMeta(e.Meta, target, "description", "prompt")
}

// commandTOML renders one slash-command TOML. Schema:
//
//	description = "<spec description>"
//	<custom x-gemini scalar/array keys>
//	prompt = """
//	<spec body>
//	"""
//
// Gemini commands have no other native frontmatter surface, so arbitrary
// keys declared under `x-gemini` are emitted verbatim between description
// and prompt (sorted, target-scoped). See #367.
func commandTOML(e spec.Entry) string {
	// Resolve through the per-target meta so an x-gemini.description wins
	// over the (claude-side) top-level value, matching codex skillMarkdown.
	// Without this the override is silently dropped (CustomTargetMeta below
	// excludes description from the pass-through keys).
	resolved := emit.ResolveMeta(e.Meta, target)
	desc, _ := resolved["description"].(string)
	var sb strings.Builder
	if desc != "" {
		emit.WriteTOMLString(&sb, "description", desc)
	}
	if cm, keys := commandCustomMeta(e); cm != nil {
		for _, k := range keys {
			emit.WriteTOMLValue(&sb, k, cm[k])
		}
	}
	body := strings.TrimSpace(e.Body)
	if body == "" {
		body = desc
	}
	emit.WriteTOMLMultiline(&sb, "prompt", body)
	return sb.String()
}

// UserMCPServers renders mcps as the `mcpServers` map of the user
// settings file, with the builder the project file uses.
func (Adapter) UserMCPServers(mcps []spec.Entry, _ *emit.Notes) map[string]any {
	return buildMCPServers(mcps)
}

// AgentCoverage names the agent fields this target writes.
func (Adapter) AgentCoverage() emit.Capabilities { return caps }

// https://geminicli.com/docs/reference/configuration: every string value in settings.json, defaults included
func (Adapter) MCPEnvRefForms() emit.MCPEnvRefForms {
	return emit.MCPEnvRefForms{
		Env:      spec.EnvRefDollar,
		Headers:  spec.EnvRefDollar,
		URL:      spec.EnvRefDollar,
		Args:     spec.EnvRefDollar,
		Defaults: true,
		Reading:  spec.EnvRefReading{Unbraced: true, Percent: true},
	}
}
