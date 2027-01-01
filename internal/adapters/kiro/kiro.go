// Package kiro emits steering files, native agent profiles, native
// skill folders, hook definitions, and MCP config for AWS Kiro.
//
// Kiro loads Markdown steering documents from `.kiro/steering/`. Every
// file starts with a YAML frontmatter block (it must be the first
// content in the file, no blank line before it) whose `inclusion` key
// picks one of three loading modes this adapter uses:
//
//   - `always`: loaded on every interaction. Used for rules with no
//     glob or scope to target.
//   - `fileMatch` (+ `fileMatchPattern`): loaded when the active file
//     matches the pattern. Used for rules that carry `globs` or a
//     source-layout scope.
//
// (Kiro also documents `auto` and `manual` steering modes; this
// adapter has no rule shape that needs either.)
//
// Skills are a native Kiro surface too, not a steering-file convention:
// one folder per skill at `.kiro/skills/<name>/SKILL.md`
// (kiro.dev/docs/skills/: "Workspace skills (`.kiro/skills/`)", loaded
// by glob at `skill://.kiro/skills/*/SKILL.md`), the standard Agent
// Skills layout (`name` + `description` frontmatter) this adapter
// shares byte-for-byte with the `.agents/skills/` render ten other
// targets already produce (emit.WriteSkillFolders). Bundled sibling
// assets (`scripts/`, `references/`, `assets/`) copy alongside
// SKILL.md, so a skill package keeps progressive disclosure and
// slash-command invocation instead of losing them. A prior version of
// this adapter flattened skills into `.kiro/steering/skill-<name>.md`
// with `inclusion: auto`, which dropped bundled assets entirely and
// never reached Kiro's own skill picker (#642); sync sweeps a stale
// file of that shape left behind for a current skill name, the same
// convention agents already use below.
//
// Agents are a native Kiro surface, not a steering-file convention: one
// YAML-frontmatter Markdown file per agent at `.kiro/agents/<name>.md`,
// the tree Kiro's own agent picker reads (kiro.dev/docs/custom-agents/:
// "Workspace-level: `.kiro/agents/` ... Configuration lives in YAML
// frontmatter, your system prompt is the document body"). `description`
// (falls back to the agent's name) and `model` pass through; the full
// documented field set also includes `tools`, `mcpServers`,
// `permissions`, `hooks`, `keyboardShortcut` (CLI 2.x only), `welcomeMessage`,
// `excludedTools`, `includeMcpJson`, and `includePowers`
// (kiro.dev/docs/custom-agents/configuration-reference/), of which only
// `tools` has an agnostic-ai spec equivalent.
//
// That page documents Kiro's own `tools` vocabulary: the category
// tags `read`, `write`, `shell`, `web`, and `subagent`,
// `@server_name` / `@server_name/tool_name` for one or all tools from a
// specific MCP server, `@mcp` for every MCP tool across servers,
// `@builtin` for every built-in tool, and `*` for everything. Built-ins
// such as `knowledge` and `invoke_sub_agent` are selected by direct tool
// ID. The tools page (kiro.dev/docs/tools/) lists the same five tags;
// `spec` and `context` are hook-matcher tags only. This adapter translates
// agnostic-ai's Claude-style names onto that vocabulary
// (toolCapabilities): `Read`, `Grep`, and `Glob` collapse onto `read`;
// `Write` and `Edit` onto `write`; `Bash` onto `shell`; `WebFetch` and
// `WebSearch` onto `web`, deduplicated so several Claude-style names
// sharing a category emit that tag once.
// Kiro's built-in-tools catalog (kiro.dev/docs/tools/) documents each
// category as a bundle, not a single tool: `write` covers `fs_write`,
// `fs_append`, `str_replace`, and `delete_file`, so an agent declaring
// only `Edit` also gains delete capability on Kiro; `web` covers both
// `web_fetch` and `web_search`, so `WebFetch` alone also grants search.
// No finer Kiro category avoids this short of emitting Kiro's internal
// per-tool identifiers instead of its documented category vocabulary,
// which would also give up the vendor's stated guarantee that a
// category picks up new tools shipped under it automatically. A name
// with no table entry (anything outside agnostic-ai's
// Read/Write/Edit/Bash/Grep/Glob/WebFetch/WebSearch set) is never
// guessed at or written verbatim; it drops from the emitted list and
// folds into one coverage note per sync, while any name in the same
// list that does translate still emits.
//
// The portable spec name remains the filename identity. Kiro also supports
// a separate display `name`, exposed through `x-kiro.name` so changing the
// label never changes the canonical spec or output filename. Arbitrary
// `x-kiro` keys pass through verbatim, and `x-kiro.tools` always wins
// outright over the translated form (never merged alongside it), so an
// author who already knows Kiro's own vocabulary can bypass the table
// entirely or set `mcpServers`, `permissions`, `hooks`,
// `keyboardShortcut`, `welcomeMessage`, `excludedTools`,
// `includeMcpJson`, or `includePowers` directly. A prior version of
// this adapter flattened agents into `.kiro/steering/agent-<name>.md`
// with `inclusion: manual`; that path never reached Kiro's agent picker
// and dropped every field steering has no key for, so this adapter now
// sweeps any such file a prior sync left behind for a current agent
// name.
//
// Hooks are also native: one JSON file per hook spec at
// `.kiro/hooks/<name>.json` (kiro.dev/docs/hooks/: "Hooks are JSON
// files stored in `.kiro/hooks/` at the workspace level"), each holding
// `{"version": "v1", "hooks": [...]}`. A hook entry carries `name`,
// `trigger` (the spec's `event`, passed through verbatim like every
// other adapter's hook event), an optional `matcher`, an `action`
// object, an optional `timeout`, and the spec's generic `description`
// field (docs/site/content/docs/spec-format/hooks.md: "Free-form documentation"; the
// vendor field reference lists the matching `hooks[].description` as
// "Documentation only"). A spec's `command:` (string or list)
// renders `action: {"type": "command", "command": ...}`; a list
// produces one entry per command in the same file, `name` suffixed
// `-2`, `-3`, ... to stay unique. An explicit `timeout: 0` disables
// command timeouts; omitting it keeps Kiro's 60-second default.
// `disabled: true` on the spec writes `"enabled": false`
// (the vendor default, enabled, needs no explicit
// key), mirroring the `disabled`/`enabled` convention already used for
// MCP entries. Every entry marshals from a `map[string]any`, not a
// fixed struct, so arbitrary `x-kiro` keys pass through verbatim
// (emit.MergeCustomTargetMeta): `confirm` (the vendor's Stop-hook
// confirmation block: "Ask for confirmation before a Stop command hook
// runs", taking `question`, `options` (`id`/`label`/`run` each), and an
// optional `confirmCommand`) has no agnostic-ai spec equivalent and so
// is only reachable this way. `x-kiro.action` replaces the generic
// command or command list with one native action. It accepts
// `{"type": "agent", "prompt": ...}` without a dummy command, or
// `{"type": "command", "command": ...}`. The type and its required
// non-empty string are validated before emission; an invalid override
// returns an error instead of running a fallback command.
// Before #642, `hookEntry` was a fixed Go struct: `description`
// and `confirm` were unreachable at any layer, including x-kiro,
// because a struct cannot marshal a key it does not declare. Unlike
// Claude Code, Codex, Gemini, and Cursor, this adapter does not
// materialize stashed hook scripts from `.agnostic-ai/scripts/` into
// `.kiro/hooks/`: that directory is where Kiro looks for hook
// definitions, and there is no vendor confirmation that a plain script
// file living alongside them is safe.
//
// MCP servers write to `.kiro/settings/mcp.json` as a `mcpServers` map.
// A local server carries `command` plus optional `args` and `env`; a
// remote server carries `url` plus optional `headers` and `env`, and
// a `type` discriminant so the transport is never guessed. Both
// transports also carry `description` and `roots` when the spec sets
// them, plus `disabled` (Kiro's own key, honored as written, unlike
// Claude Code and Cursor which have no file-based equivalent) and
// `autoApprove` / `disabledTools` tool lists. kiro.dev's own local- and
// remote-server field tables document `disabled`, `autoApprove`, and
// `disabledTools`, but list neither `description` nor `roots`, so this
// adapter writes both unconfirmed, the same as every other target
// sharing this builder. A remote server additionally carries
// `oauth` (`clientId`, `clientSecret`, `redirectUri`,
// `clientMetadataUrl`, `oauthScopes`) and top-level `oauthScopes`.
// Scope precedence depends on the client and version; set one list.
// An explicitly empty `oauthScopes: []` emits as written,
// since kiro.dev/docs/mcp/configuration/ makes that the documented
// remedy for OAuth scope errors (target-audit 2026-08-27, #634).
//
// Ignore specs emit as the project `.kiroignore` (override via
// outputs.kiro.ignore-file), with gitignore syntax and a `#` provenance
// header. The IDE honors the file only when it is listed in
// `kiroAgent.agentIgnoreFiles`. CLI V3 honors workspace `.kiroignore`,
// `~/.kiro/settings/kiroignore`, and Git's global ignore file
// (`core.excludesfile`, only in Git repositories). Matching files are
// blocked from direct reads and filtered from content and filename
// search results (kiro.dev/docs/kiroignore/).
//
// Commands emit their bodies as `.kiro/prompts/<name>.md`, with Markdown
// provenance and native argument placeholders preserved. No command
// frontmatter is emitted (kiro.dev/docs/cli/chat/manage-prompts/).
//
// The root `AGENTS.md` entry-point (which Kiro reads directly and
// always includes) is written centrally by `sync`, not by this
// adapter.
package kiro

import (
	"fmt"
	"path/filepath"
	"strings"

	"github.com/chemaclass/agnostic-ai/internal/adapters/internal/emit"
	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/spec"
)

const (
	target              = "kiro"
	defaultSteeringDir  = ".kiro/steering"
	defaultAgentsDir    = ".kiro/agents"
	defaultSkillsDir    = ".kiro/skills"
	defaultCommandsDir  = ".kiro/prompts"
	defaultHooksDir     = ".kiro/hooks"
	defaultMCPFile      = ".kiro/settings/mcp.json"
	defaultIgnoreFile   = ".kiroignore"
	defaultSettingsFile = ".kiro/settings/cli.json"
	// legacyAgentPrefix names the flattened steering file this adapter
	// used to write per agent before agents moved to their native
	// `.kiro/agents/` surface (see the package doc). Kept only so
	// emitAgents can sweep away a stale file of this shape left behind
	// by an older sync.
	legacyAgentPrefix = "agent-"
	// legacySkillPrefix names the flattened steering file this adapter
	// used to write per skill before skills moved to their native
	// `.kiro/skills/` surface (see the package doc). Kept only so
	// emitSkills can sweep away a stale file of this shape left behind
	// by an older sync.
	legacySkillPrefix = "skill-"
)

var caps = emit.Capabilities{
	ClaudeSyntax: emit.ClaudeSyntaxSupport{
		Commands: []spec.ClaudeSyntax{spec.ClaudeArguments},
	},
	CommandFields: emit.CommandFieldCoverage{Dropped: []string{"allowed-tools", "argument-hint", "model"}, FiltersOverrides: true},
	Target:        target,
	Supports:      []spec.Kind{spec.KindAgent, spec.KindSkill, spec.KindRule, spec.KindMCP, spec.KindHook, spec.KindCommand, spec.KindIgnore, spec.KindSettings},
	// Each name in an agent's mcpServers is written as the MCP spec's
	// inline definition, the only form Kiro takes.
	AgentFields: []string{"mcpServers"},
	// Kiro reads claude-* model ids, not Claude's aliases.
	ForeignClaudeModels: emit.ClaudeModelAliases,
	Scope:               emit.ScopeCapabilities{Filters: true, ListSelectors: true},
}

// Adapter emits AWS Kiro configs.
type Adapter struct{}

// New returns a Kiro adapter.
func New() *Adapter { return &Adapter{} }

// Name returns the target identifier.
func (Adapter) Name() string { return target }

func (Adapter) DefaultEntryPointPath() string { return "AGENTS.md" }

func (Adapter) Capabilities() []spec.Kind { return caps.Supports }

func (Adapter) MCPTransports() emit.MCPTransports {
	return emit.MCPTransports{OffSwitchOnly: true}
}

func (Adapter) ClaudeSyntaxSupport() emit.ClaudeSyntaxSupport { return caps.ClaudeSyntax }

var specVariablePaths = emit.VariablePaths{AgentsDir: defaultAgentsDir,
	RulesDir: defaultSteeringDir,
	MCPFile:  defaultMCPFile}

func (Adapter) SpecVariablePaths() *emit.VariablePaths { return &specVariablePaths }

func (Adapter) LoadsEntryPointRules(*config.Config) bool { return true }

func (Adapter) CommandFieldCoverage() emit.CommandFieldCoverage { return caps.CommandFields }

func (Adapter) ScopeCapabilities() emit.ScopeCapabilities { return caps.Scope }

// ForeignClaudeModels lists the Claude model names the agent `model` key cannot load.
func (Adapter) ForeignClaudeModels() []string { return caps.ForeignClaudeModels }

// Emit writes one steering file per rule, one native agent profile per
// agent, one native skill folder per skill, one prompt per command,
// one hook definition file per hook, `.kiroignore` when ignore entries exist,
// `.kiro/settings/cli.json` when a settings spec selects a model, plus
// `.kiro/settings/mcp.json` when MCP entries exist.
func (Adapter) Emit(sess *emit.Session, b spec.Bundle, cfg *config.Config, dryRun bool) error {
	if err := emit.ReportUnsupported(caps, b, cfg.OnUnsupported, sess); err != nil {
		return err
	}
	for _, agent := range b.Agents {
		if xKiroSetsTools(agent.Meta) {
			continue
		}
		for _, line := range widerTools(emit.ToolNames(agent.Meta["tools"])) {
			if err := sess.Notes().ReportWidening(target, agent.Path, line, cfg.OnUnsupported); err != nil {
				return err
			}
		}
	}
	b = emit.WithoutForeignClaudeModels(caps, b)
	dir := emit.OutputRulesDir(cfg, target, defaultSteeringDir)
	if err := emitRules(sess, b.Rules, dir, cfg, dryRun); err != nil {
		return err
	}
	agentsDir := emit.OutputAgentsDir(cfg, target, defaultAgentsDir)
	if err := (Adapter{}).EmitAgents(sess, b.Agents, agentsDir, dryRun); err != nil {
		return err
	}
	for _, a := range b.Agents {
		legacy := filepath.Join(dir, legacyAgentPrefix+a.Name+".md")
		if err := sess.RemoveGenerated(legacy, dryRun); err != nil {
			return err
		}
	}
	skillsDir := emit.OutputSkillsDir(cfg, target, defaultSkillsDir)
	if err := emitSkills(sess, b.Skills, skillsDir, dir, dryRun); err != nil {
		return err
	}
	if err := emitCommands(sess, b.Commands, commandsDir(cfg), dryRun); err != nil {
		return err
	}
	hooksDir := emit.OutputHooksDir(cfg, target, defaultHooksDir)
	if err := emitHooks(sess, b.HooksFor(target), hooksDir, dryRun); err != nil {
		return err
	}
	if err := sess.WriteIgnoreFile(b.Ignores, target, emit.OutputIgnoreFile(cfg, target, defaultIgnoreFile), dryRun); err != nil {
		return err
	}
	sess.Notes().FieldNoOp(target, spec.KindSettings, "permissions",
		emit.SpecsWithPermissions(b.Settings), permissionsNoOpReason)
	if err := emitSettings(sess, b.Settings, dryRun); err != nil {
		return err
	}
	return writeProjectMCPFile(sess, b.MCPs, emit.OutputMCPFile(cfg, target, defaultMCPFile), dryRun)
}

func writeProjectMCPFile(sess *emit.Session, mcps []spec.Entry, path string, dryRun bool) error {
	if len(mcps) == 0 {
		return nil
	}
	servers := projectMCPServers(mcps, sess.Notes())
	if len(servers) == 0 {
		return nil
	}
	raw, err := emit.MarshalJSONIndent(map[string]any{"mcpServers": servers})
	if err != nil {
		return fmt.Errorf("marshal mcp: %w", err)
	}
	return sess.WriteFile(path, string(raw)+"\n", dryRun)
}

// emitRules writes one `<dir>/<name>.md` per rule. Rules that target a
// glob or a source-layout scope render `inclusion: fileMatch`;
// everything else renders `inclusion: always`.
func emitRules(sess *emit.Session, rules []spec.Entry, dir string, cfg *config.Config, dryRun bool) error {
	for _, r := range rules {
		if cfg.RepoPersonalMemory() && r.Layer == "builtin" && r.Name == "kiro-memory-index" {
			r.Body, _, _ = strings.Cut(r.Body, "\nPersonal memory, `.agnostic-ai/local/memory/MEMORY.md`:\n")
			r.Body = strings.TrimRight(r.Body, "\n") + "\n"
		}
		path := filepath.Join(dir, r.Name+".md")
		body := emit.WithHeader(renderRule(r), emit.FormatMarkdown)
		if err := sess.WriteEntryFile(path, body, dryRun, r); err != nil {
			return err
		}
	}
	return nil
}

// EmitAgents writes one native `<agentsDir>/<name>.md` per agent (see
// agentMarkdown). A generic `tools` value translates onto Kiro's own
// category vocabulary (see the package doc and translateTools); any
// name with no table entry is dropped from the emitted list and folded
// into one coverage note per sync instead of vanishing silently. A
// category that grants more than the names that select it ask for gets
// a note naming the extra tools.
func (Adapter) EmitAgents(sess *emit.Session, agents []spec.Entry, agentsDir string, dryRun bool) error {
	var unmappedTools []spec.Entry
	for _, a := range agents {
		path := filepath.Join(agentsDir, a.Name+".md")
		md, hasUnmapped := agentMarkdown(a)
		if hasUnmapped {
			unmappedTools = append(unmappedTools, a)
		}
		if err := sess.WriteEntryFile(path, emit.WithHeader(md, emit.FormatMarkdown), dryRun, a); err != nil {
			return err
		}
	}
	sess.ReportEntryNotes(unmappedTools, func(agents []spec.Entry) {
		sess.Notes().NoteAgentToolsNoOp(target, agents, "value(s) outside agnostic-ai's Read/Write/Edit/Bash/Grep/Glob/WebFetch/WebSearch set have no confirmed Kiro category; set x-kiro.tools directly for those")
	})
	return nil
}

// emitSkills writes the standard Agent Skills folder layout for every
// skill into skillsDir (see the package doc and emit.WriteSkillFolders):
// one `<skillsDir>/<name>/SKILL.md` plus every sibling asset propagated
// byte-for-byte. It then sweeps the legacy flattened steering file at
// `<steeringDir>/skill-<name>.md` a prior sync may have left behind for
// the same name, matching the project agent migration in Emit.
func emitSkills(sess *emit.Session, skills []spec.Entry, skillsDir, steeringDir string, dryRun bool) error {
	if err := sess.WriteSkillFolders(skills, target, skillsDir, dryRun); err != nil {
		return err
	}
	for _, s := range skills {
		legacy := filepath.Join(steeringDir, legacySkillPrefix+s.Name+".md")
		if err := sess.RemoveGenerated(legacy, dryRun); err != nil {
			return err
		}
	}
	return nil
}

// renderRule renders a rule's steering-file body: frontmatter first,
// then a blank line, then the spec body.
func renderRule(e spec.Entry) string {
	front, keys := ruleFrontmatter(e)
	return withFrontmatter(front, keys, e.Body)
}

// AlwaysOnRule reports whether Kiro includes r in every interaction: the
// rule renders `inclusion: always`.
func (Adapter) AlwaysOnRule(r spec.Entry) bool {
	_, ok := fileMatchPatternFor(r)
	return !ok
}

// ruleFrontmatter picks `inclusion: fileMatch` (with `fileMatchPattern`)
// for a rule that targets a glob or a source-layout scope, otherwise
// `inclusion: always`.
func ruleFrontmatter(e spec.Entry) (map[string]any, []string) {
	if pattern, ok := fileMatchPatternFor(e); ok {
		return map[string]any{
			"inclusion":        "fileMatch",
			"fileMatchPattern": pattern,
		}, []string{"inclusion", "fileMatchPattern"}
	}
	return map[string]any{"inclusion": "always"}, []string{"inclusion"}
}

// fileMatchPatternFor returns the fileMatchPattern for a rule. Explicit
// `globs` (resolved for target-specific overrides) wins, as one string
// for one pattern or a list for several ("You can also specify multiple
// patterns using an array", kiro.dev/docs/steering); otherwise the
// source-layout scope (e.g. `rules/backend/auth.md` -> "backend/**").
// ok is false when the rule has nothing to scope to and loads always.
func fileMatchPatternFor(e spec.Entry) (pattern any, ok bool) {
	m := emit.ResolveMeta(e.Meta, target)
	switch globs := spec.GlobList(m["globs"]); len(globs) {
	case 0:
	case 1:
		return globs[0], true
	default:
		return globs, true
	}
	if s := e.EffectiveScope(); s != "" {
		return s + "/**", true
	}
	return nil, false
}

// translateTools maps a spec's generic Claude-style tools list onto
// Kiro's own category vocabulary (toolCapabilities), deduplicated in
// first-seen order since several Claude-style names collapse onto the
// same category. A name with no table entry is left out of mapped and
// reported via hasUnmapped instead of being written verbatim or dropped
// with no trace, so the caller can surface it.
func translateTools(names []string) (mapped []string, hasUnmapped bool) {
	seen := make(map[string]bool, len(names))
	for _, n := range names {
		cat, ok := emit.CapabilityTool(toolCapabilities, n, false)
		if !ok {
			cat, ok = emit.MCPAtName(n)
		}
		if !ok {
			hasUnmapped = true
			continue
		}
		if seen[cat] {
			continue
		}
		seen[cat] = true
		mapped = append(mapped, cat)
	}
	return mapped, hasUnmapped
}

// agentMarkdown renders a single `.kiro/agents/<name>.md` file:
// `description` (falls back to the spec name), optional `model`, and
// `tools` translated onto Kiro's own category vocabulary (see
// translateTools and the package doc), plus arbitrary x-kiro passthrough
// (mcpServers, permissions, hooks, keyboardShortcut, welcomeMessage,
// excludedTools, includeMcpJson, includePowers, or an explicit tools
// override already in Kiro's own vocabulary), followed
// by the spec body as the agent's system prompt. The spec name remains the
// filename identity; `x-kiro.name` supplies Kiro's separate display name.
// `name` and `model` are excluded from the x-kiro passthrough merge below
// only because they are already handled by hand above (excluding them here
// just prevents emitting the same key twice, not a ban on x-kiro overriding model:
// ResolveMeta already flattens x-kiro.model onto the value this function
// reads). `tools` is deliberately read from the raw, unresolved meta
// rather than the resolved map: ResolveMeta would already have flattened
// an x-kiro.tools override onto it, and running that value back through
// the Claude-style translation table would misread Kiro's own vocabulary
// as unmapped. xKiroSetsTools guards the same case explicitly: when it
// is set, the generic `tools` field is left untranslated entirely and
// x-kiro.tools reaches the frontmatter only through the passthrough
// merge below, so the override always wins outright instead of merging
// alongside a translated value. hasUnmappedTools reports whether
// translateTools left at least one declared name unmapped, so the
// caller can fold every such agent into one coverage note per sync;
// names that do translate still emit even when others in the same list
// do not.
func agentMarkdown(a spec.Entry) (body string, hasUnmappedTools bool) {
	resolved := emit.ResolveMeta(a.Meta, target)
	desc, _ := resolved["description"].(string)
	if desc == "" {
		desc = a.Name
	}
	meta := map[string]any{"description": desc}
	keys := []string{"description"}
	if x, _ := emit.CustomTargetMeta(a.Meta, target); x != nil {
		if displayName, _ := x["name"].(string); displayName != "" {
			meta["name"] = displayName
			keys = append(keys, "name")
		}
	}
	if model, _ := resolved["model"].(string); model != "" {
		meta["model"] = model
		keys = append(keys, "model")
	}
	if !xKiroSetsTools(a.Meta) {
		if raw := emit.ToolNames(a.Meta["tools"]); len(raw) > 0 {
			mapped, unmapped := translateTools(raw)
			if len(mapped) > 0 {
				meta["tools"] = mapped
				keys = append(keys, "tools")
			}
			hasUnmappedTools = unmapped
		}
	}
	emit.MergeCustomTargetMeta(meta, &keys, a.Meta, target, "name", "description", "model")
	front := emit.FrontmatterOrdered(meta, keys)
	trimmed := strings.TrimSpace(a.Body)
	if trimmed == "" {
		return front + "\n", hasUnmappedTools
	}
	return front + "\n" + trimmed + "\n", hasUnmappedTools
}

// xKiroSetsTools reports whether the spec already carries an explicit
// x-kiro.tools override: the one channel this adapter trusts to already
// be Kiro's own tool vocabulary rather than agnostic-ai's generic
// Claude-style names.
func xKiroSetsTools(meta map[string]any) bool {
	return emit.TargetMetaSets(meta, target, "tools")
}

// withFrontmatter joins a rendered frontmatter block with body,
// separated by a blank line, in the shape Kiro requires: frontmatter
// as the very first bytes of the file.
func withFrontmatter(front map[string]any, keys []string, body string) string {
	var b strings.Builder
	b.WriteString(emit.FrontmatterOrdered(front, keys))
	b.WriteString("\n")
	b.WriteString(body)
	return b.String()
}

// AgentCoverage names the agent fields this target writes.
func (Adapter) AgentCoverage() emit.Capabilities { return caps }

func (Adapter) MCPEnvRefForms() emit.MCPEnvRefForms {
	return emit.MCPEnvRefForms{
		Env:     spec.EnvRefDollar,
		Headers: spec.EnvRefDollar,
	}
}
