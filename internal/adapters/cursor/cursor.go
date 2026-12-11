// Package cursor emits Cursor editor configs.
//
// Rules emit as .cursor/rules/*.mdc with alwaysApply=true, or false for a
// rule with narrower globs (frontmatter override honored). Agents emit natively as Cursor subagents at
// .cursor/agents/<name>.md (Cursor 2.4+); Cursor also reads .claude/agents/
// and .grok/agents/, and .cursor/ wins a name clash. Skills emit natively
// as one folder per skill under .cursor/skills/<name>/SKILL.md (the Agent
// Skills layout Cursor 2.4+ discovers), including bundled asset files.
// Commands emit to .cursor/commands/<name>.md, Cursor's standard
// project commands location. Hooks land in .cursor/hooks.json, MCP
// servers in .cursor/mcp.json, Bugbot review guidance in
// .cursor/BUGBOT.md (root and per scope), background agent bootstrap in
// .cursor/environment.json, ignore lists in .cursorignore, and deny
// protected paths in .cursor/cli.json.
//
// A BUGBOT.md file counts as one rule to Bugbot:
// cursor.com/docs/bugbot#rule-limits documents "Each rule is truncated
// at 30,000 characters when included in a review. The combined rules
// Bugbot includes for a review are capped at 100,000 characters." Since
// same-scope review specs concatenate into one file, several
// comfortably-sized specs can still add up past the per-file cap once
// combined. agnostic-ai never truncates on the author's behalf, so an
// over-cap file still emits in full; sync raises a surface-gap note
// instead (target-audit 2026-09-24, #1125). The 100,000-character
// combined budget spans every rule source Bugbot reads for one review:
// team rules, repository rules, and every BUGBOT.md on the path from the
// changed file up to the root. Team and repository rules live outside
// this repo, so sync checks only the chain of BUGBOT.md files it writes
// and notes a chain that passes the budget on its own.
//
// An MCP spec's `disabled: true` has no file-based equivalent here:
// cursor.com/docs/mcp documents no `disabled` (or `enabled`) key
// anywhere in its server schema, only a sidebar UI toggle. The emitter
// drops the field rather than write one Cursor ignores, and buffers a
// coverage note so the drop is loud, not silent.
//
// A stdio MCP server also accepts `envFile` (a path to an env file to
// load additional variables); a remote server (`url`) accepts a static
// `auth` object (`CLIENT_ID`, `CLIENT_SECRET`, `scopes`) for providers
// without OAuth Dynamic Client Registration. Neither is documented for
// the other targets sharing this adapter's MCP builder, so both are
// scoped to cursor.com/docs/mcp.md's own emission path (target-audit
// 2026-09-03, #661).
//
// A stdio server also carries an explicit `"type": "stdio"`. Cursor's
// stdio field table marks the discriminant required ("**type** | Yes |
// Server connection type"), and every JSON example on that page has
// it. This one is cursor-scoped in the other direction: Claude Code
// documents that "Claude Code reads an entry with no `type` as a stdio
// server", so pushing the key onto every target sharing the builder
// would write a field those vendors never document (target-audit
// 2026-09-19, #895).
//
// Prompt hooks emit type, prompt, optional model, and common native options.
// Command hooks retain their existing shape. The dedicated MCP file is
// managed as a whole document.
package cursor

import (
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/chemaclass/agnostic-ai/internal/adapters/internal/emit"
	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/spec"
)

var hookPaths = emit.HookPaths{
	ProjectRootVariable: "CLAUDE_PROJECT_DIR",
	CommandForm:         emit.HookCommandForm{SkipPrompt: true},
}

func (Adapter) HookPaths() emit.HookPaths { return hookPaths }

const (
	target             = "cursor"
	defaultDir         = ".cursor/rules"
	defaultExt         = ".mdc"
	defaultAgentsDir   = ".cursor/agents"
	defaultSkillsDir   = ".cursor/skills"
	defaultCommandsDir = ".cursor/commands"
	defaultMCPFile     = ".cursor/mcp.json"
	// defaultReviewFile is the Bugbot basename; each file lands inside a
	// `.cursor/` dir (root or per scope), the location Bugbot reads.
	defaultReviewFile     = "BUGBOT.md"
	NativeEnvironmentPath = ".cursor/environment.json"
	defaultIgnoreFile     = ".cursorignore"
	defaultHooksFile      = ".cursor/hooks.json"
)

// reviewCharLimit is Bugbot's per-file cap: "Each rule is truncated at
// 30,000 characters when included in a review"
// (cursor.com/docs/bugbot#rule-limits). A BUGBOT.md counts as one rule,
// so this is measured on the emitted file, not the spec body: several
// same-scope review specs that are each small can still concatenate
// past it.
const reviewCharLimit = 30000

// reviewTooLongReason is the user-facing half of the over-cap note.
const reviewTooLongReason = "Cursor Bugbot truncates a BUGBOT.md over 30,000 characters; split the review across sibling scopes"

// reviewBudgetLimit is Bugbot's per-review budget: "The combined rules
// Bugbot includes for a review are capped at 100,000 characters. If you
// exceed that combined cap, some rules may be omitted."
// (cursor.com/docs/bugbot#rule-limits). One review reads the root
// BUGBOT.md plus every BUGBOT.md on the way up from a changed file, so
// a scope's chain is itself and its ancestor scopes. Team rules count
// too and live outside the repo; only the part agnostic-ai writes is
// measured, so a chain over the budget on its own is certain to lose
// rules.
const reviewBudgetLimit = 100000

// reviewOverBudgetReason is the user-facing half of the chain note.
const reviewOverBudgetReason = "Cursor Bugbot caps the BUGBOT.md files one review reads (a scope and its ancestors) at 100,000 characters combined and may omit some; shorten that chain"

// reviewTooLongSurface names what the over-cap file misses.
const reviewTooLongSurface = "Bugbot's review in full"

var caps = emit.Capabilities{
	// https://cursor.com/docs/subagents.md#explicit-invocation
	// https://cursor.com/docs/skills.md
	ReferenceForms: map[string]string{emit.RefAgent: "the %s subagent", emit.RefSkill: "/%s"},
	SkillFields:    emit.SkillFieldCoverage{Markdown: skillMarkdown},
	Target:         target,
	Supports:       []spec.Kind{spec.KindAgent, spec.KindSkill, spec.KindRule, spec.KindHook, spec.KindMCP, spec.KindCommand, spec.KindReview, spec.KindEnvironment, spec.KindIgnore, spec.KindSettings},
	AgentFields:    []string{"background"},
	AgentReadonly:  true,
	AgentFieldReasons: map[string]string{
		"effort": `Cursor has no effort key; put it in the model id, e.g. model: {cursor: "claude-opus-5[effort=high]"}`,
	},
	// Cursor reads inherit and claude-* model ids, not Claude's aliases.
	ForeignClaudeModels: emit.ClaudeModelAliases,
	CommandFields:       emit.CommandFieldCoverage{Dropped: []string{"allowed-tools", "argument-hint"}, FiltersOverrides: true},
	Scope:               emit.ScopeCapabilities{ReadsAgentsMD: true, Filters: true},
}

// environRoutingKeys are the agnostic-ai spec fields stripped after
// emit.ResolveMeta before the remaining keys pass through to
// `.cursor/environment.json`. ResolveMeta already removes the target
// allow/deny keys and the x-<target> namespace. The remaining reserved
// keys describe the spec or are translated separately.
var environRoutingKeys = map[string]struct{}{
	"name": {}, "scope": {}, "description": {},
	spec.EnvironmentVariablesField: {}, spec.EnvironmentAllowedDomainsField: {},
}

// Adapter emits Cursor configs.
type Adapter struct{}

// New returns a Cursor adapter.
func New() *Adapter { return &Adapter{} }

// Name returns the target identifier.
func (Adapter) Name() string { return target }

func (Adapter) Capabilities() []spec.Kind { return caps.Supports }

var specVariablePaths = emit.VariablePaths{SkillsDir: defaultSkillsDir,
	AgentsDir:   defaultAgentsDir,
	CommandsDir: defaultCommandsDir,
	RulesDir:    defaultDir,
	MCPFile:     defaultMCPFile}

func (Adapter) SpecVariablePaths() *emit.VariablePaths { return &specVariablePaths }

func (Adapter) LoadsEntryPointRules(*config.Config) bool { return true }

func (Adapter) CommandFieldCoverage() emit.CommandFieldCoverage { return caps.CommandFields }

func (Adapter) ScopeCapabilities() emit.ScopeCapabilities { return caps.Scope }

func (Adapter) ReferenceForms() map[string]string { return caps.ReferenceForms }

// ForeignClaudeModels lists the Claude model names the agent `model` key cannot load.
func (Adapter) ForeignClaudeModels() []string { return caps.ForeignClaudeModels }

// Emit writes one .mdc per rule, one native subagent per agent under
// `.cursor/agents/`, one native skill folder per skill under
// `.cursor/skills/`, one command per command spec under
// `.cursor/commands/`, plus an `.cursor/mcp.json` when MCP entries
// exist.
func (Adapter) Emit(sess *emit.Session, b spec.Bundle, cfg *config.Config, dryRun bool) error {
	if err := emit.ReportUnsupported(caps, b, cfg.OnUnsupported, sess); err != nil {
		return err
	}
	b = emit.WithoutForeignClaudeModels(caps, b)
	if err := sess.RulesDirectory(b, emit.RulesDirOpts{
		Dir: emit.OutputRulesDir(cfg, target, defaultDir),
		Ext: defaultExt,
		// Agents and skills emit natively under .cursor/agents/ and
		// .cursor/skills/; flattened .mdc copies would double-expose
		// each of them.
		SkipAgents: true,
		SkipSkills: true,
		FormatRule: func(e spec.Entry) string { return emit.WithHeader(mdc(e), emit.FormatMarkdown) },
	}, dryRun); err != nil {
		return err
	}
	agentsDir := emit.OutputAgentsDir(cfg, target, defaultAgentsDir)
	if err := (Adapter{}).EmitAgents(sess, b.Agents, agentsDir, dryRun); err != nil {
		return err
	}
	skillsDir := emit.OutputSkillsDir(cfg, target, defaultSkillsDir)
	for _, s := range b.Skills {
		dir, err := emit.ScopedSkillsDir(s.Scope, skillsDir)
		if err != nil {
			return err
		}
		if err := emitSkill(sess, s, dir, dryRun); err != nil {
			return err
		}
		// Cursor loads skills only from the workspace it opens, not its
		// parents, so a root skill also goes into each listed workspace.
		if s.Scope != "" {
			continue
		}
		for _, ws := range emit.StringSlice(s.Meta["workspaces"]) {
			dir, err := emit.ScopedSkillsDir(strings.Trim(filepath.ToSlash(ws), "/"), skillsDir)
			if err != nil {
				return err
			}
			if err := emitSkill(sess, s, dir, dryRun); err != nil {
				return err
			}
		}
	}
	if err := emitReviews(sess, b, cfg, dryRun); err != nil {
		return err
	}
	if err := emitEnvironment(sess, b, cfg, dryRun); err != nil {
		return err
	}
	if err := emitWorktrees(sess, b.Environments, dryRun); err != nil {
		return err
	}
	if err := sess.WriteIgnoreFile(b.Ignores, target, emit.OutputIgnoreFile(cfg, target, defaultIgnoreFile), dryRun); err != nil {
		return err
	}
	commandsDir := emit.OutputCommandsDir(cfg, target, defaultCommandsDir)
	for _, c := range b.Commands {
		path := commandsDir + "/" + c.Name + ".md"
		if err := sess.WriteEntryFile(path, emit.WithHeader(command(c), emit.FormatMarkdown), dryRun, c); err != nil {
			return err
		}
	}
	if err := emitHooks(sess, b.HooksFor(target), cfg, dryRun); err != nil {
		return err
	}
	if err := emitCLIConfig(sess, cfg, b.Settings, dryRun); err != nil {
		return err
	}
	mcps := sess.Notes().StripMCPDisabled(target, b.MCPs, mcpDisabledNoOpReason)
	return sess.WriteMCPFile(mcps, emit.MCPSchemaServersMap, emit.OutputMCPFile(cfg, target, defaultMCPFile), dryRun, emit.WithCursorMCPExtras())
}

// mcpDisabledNoOpReason explains, in the flushed coverage note, why
// `disabled: true` on an MCP spec never reaches `.cursor/mcp.json`:
// Cursor has no per-server disable key there. See the package doc
// comment for the vendor source.
const mcpDisabledNoOpReason = "no file-based way to pre-disable a project-scoped MCP server; use Cursor's own sidebar toggle instead"

// hooksDoc is the `.cursor/hooks.json` shape per the Cursor hooks docs:
// a numeric `version` plus a `hooks` map keyed by lifecycle event name,
// each event holding an array of `{command, matcher?}` entries.
type hooksDoc struct {
	Version int            `json:"version"`
	Hooks   map[string]any `json:"hooks"`
}

// emitHooks writes the managed `.cursor/hooks.json` from the hook specs
// scoped to cursor. Entries sync did not write stay, and only sync's own
// leave when the specs go (#1858). The path is overridable via
// `outputs.cursor.hooks-file`. Hook scripts stashed under
// `.agnostic-ai/scripts/` materialize into `.cursor/hooks/` so the
// emitted `command:` paths resolve.
func emitHooks(sess *emit.Session, hooks []spec.Entry, cfg *config.Config, dryRun bool) error {
	path := emit.OutputHooksFile(cfg, target, defaultHooksFile)
	if err := ReportDroppedHookEvents(cfg.OnUnsupported, path, hooks, sess.Notes()); err != nil {
		return err
	}
	byEvent := buildHooksWithSession(sess, hooks, slices.ContainsFunc(hooks, func(h spec.Entry) bool {
		return DroppedHookEvent(h) != "" && sess.ClaudeHookCopy(h)
	}))
	if len(byEvent) == 0 {
		// Releasing the file takes out only sync's entries. Cursor needs
		// `version` beside any hook the user wrote, so it stays theirs.
		if sess.ClaimsKey(path, "version") && sess.HoldsUnclaimedEntries(path, "hooks", dryRun) {
			keys := map[string]any{"version": emit.CarriedJSONValue(1)}
			if err := sess.MergeJSONFileOrdered(path, keys, nil, []string{"version", "hooks"}, dryRun); err != nil {
				return fmt.Errorf("cursor hooks: %w", err)
			}
		}
		return nil
	}
	// Hook entries sync did not write stay; sync claims only its own (#1858).
	value, ok, err := sess.OwnedEventLists(path, "hooks", byEvent, dryRun)
	if err != nil {
		return fmt.Errorf("cursor hooks: %w", err)
	}
	if !ok {
		return nil
	}
	keys := map[string]any{"hooks": value, "version": 1}
	if sess.HasJSONKey(path, "version", dryRun) && (!sess.ClaimsKey(path, "version") || sess.HoldsUnclaimedEntries(path, "hooks", dryRun)) {
		// The user's own version key stays theirs when sync lets go.
		keys["version"] = emit.CarriedJSONValue(1)
	}
	if err := sess.MergeJSONFileOrdered(path, keys, []string{"hooks"}, []string{"version", "hooks"}, dryRun); err != nil {
		return fmt.Errorf("cursor hooks: %w", err)
	}
	return sess.MaterializeHookScripts(hooks, target, dryRun)
}

// buildHooks groups hook specs by their `event` frontmatter into Cursor's
// `hooks.<event> = [{command, matcher?}, ...]` shape. Cursor reads only
// its own lifecycle names there (e.g. `beforeShellExecution`,
// `afterFileEdit`), so a hook on any other event, such as Claude Code's
// PreToolUse, is left out, and ReportDroppedHookEvents says so.
// `matcher` is omitted when
// absent. A `command:` list yields one entry per element. The optional
// Cursor entry fields `timeout` (seconds), `loop_limit`, and
// `failClosed` pass through from the same-named spec Meta keys.
//
// keepTarget writes the sessionStart hook that names the target even
// when no command survives, because Cursor runs the Claude Code copy of
// a hook left out here and that copy reads the variable.
func buildHooks(hooks []spec.Entry, keepTarget bool) map[string]any {
	return buildHooksWithSession(nil, hooks, keepTarget)
}

func buildHooksWithSession(sess *emit.Session, hooks []spec.Entry, keepTarget bool) map[string]any {
	byEvent := map[string][]map[string]any{}
	commands := 0
	for _, h := range hooks {
		event, _ := h.Meta["event"].(string)
		if !HasHookEvent(event) {
			continue
		}
		if kind, _ := h.Meta["type"].(string); kind == "prompt" {
			prompt, _ := h.Meta["prompt"].(string)
			if prompt == "" {
				continue
			}
			entry := map[string]any{"type": "prompt", "prompt": prompt}
			for _, key := range []string{"model", "timeout", "loop_limit", "failClosed", "matcher"} {
				if value, present := h.Meta[key]; present {
					entry[key] = value
				}
			}
			byEvent[event] = append(byEvent[event], entry)
			continue
		}
		matcher, _ := h.Meta["matcher"].(string)
		cmds := emit.HookCommands(h.Meta["command"])
		if len(cmds) == 0 {
			continue
		}
		commands += len(cmds)
		// No args field: the args fold into the command, quoted for a
		// POSIX `$SHELL`, which PowerShell on Windows also reads for
		// args without `'`.
		args := emit.StringSlice(h.Meta["args"])
		for _, cmd := range cmds {
			command := emit.PortableHookCommand(h, target, emit.ExecFormCommand(sess.RewriteHookPath(cmd, target, h.Meta), args), rewriteHookPath)
			entry := map[string]any{"command": command}
			if matcher != "" {
				entry["matcher"] = matcher
			}
			for _, k := range []string{"timeout", "loop_limit", "failClosed"} {
				if v, ok := h.Meta[k]; ok {
					entry[k] = v
				}
			}
			byEvent[event] = append(byEvent[event], entry)
		}
	}
	if commands > 0 || keepTarget {
		byEvent[HookTargetEvent] = append([]map[string]any{{"command": HookTargetCommand}}, byEvent[HookTargetEvent]...)
	}
	out := map[string]any{}
	for k, v := range byEvent {
		out[k] = v
	}
	return out
}

// rewriteHookPath maps a shared script path to Cursor's hook directory.
func rewriteHookPath(path string) string {
	return emit.RewriteHookPath(path, target)
}

// command renders a Cursor command file: Markdown whose body is the
// prompt the IDE sends when the user invokes `/name`. The docs describe
// commands as plain markdown; the optional `description`/`model`
// frontmatter is tolerated and kept for continuity.
func command(e spec.Entry) string {
	m := emit.ResolveMeta(e.Meta, target)
	desc, _ := m["description"].(string)
	model, _ := m["model"].(string)
	var b strings.Builder
	b.WriteString("---\n")
	if desc != "" {
		b.WriteString("description: " + emit.YAMLScalar(desc) + "\n")
	}
	if model != "" {
		b.WriteString("model: " + model + "\n")
	}
	b.WriteString("---\n\n")
	b.WriteString(e.Body)
	return b.String()
}

// emitReviews writes Cursor Bugbot review guidance as a `BUGBOT.md` per
// scope, inside a `.cursor/` directory: Bugbot always includes the root
// `.cursor/BUGBOT.md` and any `<dir>/.cursor/BUGBOT.md` found while
// traversing upward from changed files. Review specs honor
// `EffectiveScope` the same way rules do: an unscoped spec lands at
// `.cursor/BUGBOT.md`, a spec under `reviews/backend/` lands at
// `backend/.cursor/BUGBOT.md`. Specs sharing a scope concatenate into
// that scope's single file, so the emitted file can pass Bugbot's
// 30,000-character per-rule cap even when every contributing spec is
// small; a scope whose file does buffers a surface-gap note counting
// every spec that landed in it. The basename is overridable via
// `outputs.cursor.review-file`.
func emitReviews(sess *emit.Session, b spec.Bundle, cfg *config.Config, dryRun bool) error {
	if len(b.Reviews) == 0 {
		return nil
	}
	base := emit.OutputReviewFile(cfg, target, defaultReviewFile)
	byScope := map[string][]spec.Entry{}
	var scopeOrder []string
	for _, r := range b.Reviews {
		scope := r.EffectiveScope()
		if _, ok := byScope[scope]; !ok {
			scopeOrder = append(scopeOrder, scope)
		}
		byScope[scope] = append(byScope[scope], r)
	}
	over := 0
	written := map[string]int{}
	for _, scope := range scopeOrder {
		if emit.ScopeEscapesRoot(scope) {
			// A frontmatter `scope: ../x` would anchor BUGBOT.md outside the
			// repo (review files sit at the project root, not under a tool
			// dir). Skip it rather than write beyond the project.
			continue
		}
		var sb strings.Builder
		for i, r := range byScope[scope] {
			if i > 0 {
				sb.WriteString("\n\n")
			}
			sb.WriteString(strings.TrimRight(r.Body, "\n"))
		}
		content := emit.WithHeader(sb.String()+"\n", emit.FormatMarkdown)
		path := filepath.Join(scope, ".cursor", base)
		if !sess.IsUnmanaged(path) {
			n := utf8.RuneCountInString(content)
			written[scope] = n
			if n > reviewCharLimit {
				over += len(byScope[scope])
			}
		}
		if err := sess.WriteEntryFile(path, content, dryRun, byScope[scope]...); err != nil {
			return err
		}
	}
	sess.Notes().SurfaceGap(target, spec.KindReview, over, reviewTooLongSurface, reviewTooLongReason)
	overBudget := 0
	for _, scope := range scopeOrder {
		if _, ok := written[scope]; ok && reviewChainRunes(written, scope) > reviewBudgetLimit {
			overBudget += len(byScope[scope])
		}
	}
	sess.Notes().SurfaceGap(target, spec.KindReview, overBudget, reviewTooLongSurface, reviewOverBudgetReason)
	return nil
}

// reviewChainRunes sums the emitted BUGBOT.md sizes Bugbot reads for a
// change under scope: the root file, every ancestor scope's file, and
// scope's own.
func reviewChainRunes(written map[string]int, scope string) int {
	scope = filepath.ToSlash(scope)
	total := 0
	for other, n := range written {
		other = filepath.ToSlash(other)
		if other == "" || other == scope || strings.HasPrefix(scope, other+"/") {
			total += n
		}
	}
	return total
}

// emitEnvironment writes Cursor's background-agent bootstrap config to
// `.cursor/environment.json`. The spec body is the environment.json content:
// native keys pass through and allowed-domains supplies egressAllowlist
// when no native allowlist is present. Multiple environment specs merge by
// top-level key, last spec winning. The path is overridable via
// `outputs.cursor.environment-file`.
func emitEnvironment(sess *emit.Session, b spec.Bundle, cfg *config.Config, dryRun bool) error {
	if len(b.Environments) == 0 {
		return nil
	}
	sess.Notes().FieldNoOp(target, spec.KindEnvironment, "dev-commands", emit.EnvironmentsWithField(target, b.Environments, "dev-commands"),
		"Cursor has no preview server list; list long-running processes in terminals")
	sess.Notes().FieldNoOp(target, spec.KindEnvironment, "cleanup", emit.EnvironmentsWithField(target, b.Environments, "cleanup"),
		"Cursor has no worktree cleanup step")
	merged := map[string]any{}
	var domains any
	var domainSource *spec.Entry
	for _, e := range b.Environments {
		// Resolve the x-<target> namespace first so a cursor-specific
		// override wins and other targets' blocks are dropped, exactly like
		// every other adapter. Spec identity stays local, while the
		// native name comes only from the Cursor override.
		meta := emit.ResolveMeta(e.Meta, target)
		custom, _ := e.Meta[emit.XPrefix+target].(map[string]any)
		if nativeName, set := custom["name"]; set {
			if nativeName == nil {
				delete(merged, "name")
			} else {
				merged["name"] = nativeName
			}
		}
		if value, ok := meta[spec.EnvironmentAllowedDomainsField]; ok {
			domains, domainSource = value, &e
		}
		for k, v := range meta {
			if _, skip := environRoutingKeys[k]; skip || isWorktreeSetupField(k) || k == "dev-commands" || k == "cleanup" {
				continue
			}
			merged[k] = v
		}
	}
	if _, native := merged["egressAllowlist"]; !native && domainSource != nil {
		requirements, issues := spec.ReadEnvironmentRequirements(map[string]any{spec.EnvironmentAllowedDomainsField: domains})
		if len(issues) > 0 {
			return fmt.Errorf("%s: %s", domainSource.Path, strings.Join(issues, ", "))
		}
		merged["egressAllowlist"] = requirements.AllowedDomains
	}
	if len(merged) == 0 {
		return nil
	}
	raw, err := emit.MarshalJSONIndent(merged)
	if err != nil {
		return fmt.Errorf("cursor environment: %w", err)
	}
	path := emit.OutputEnvironmentFile(cfg, target, NativeEnvironmentPath)
	return sess.WriteFile(path, string(raw)+"\n", dryRun)
}

// AlwaysOnRule reports whether Cursor applies r to every chat: the
// `alwaysApply` value mdc writes.
func (Adapter) AlwaysOnRule(r spec.Entry) bool {
	return alwaysApplies(emit.ResolveMeta(r.Meta, target))
}

// alwaysApplies reads `alwaysApply`; see emit.RuleAlwaysApplies.
func alwaysApplies(m map[string]any) bool {
	return emit.RuleAlwaysApplies(m)
}

// mdc renders one rule as a `.mdc` file. Rules default to
// `alwaysApply: true`, or false with globs; the spec frontmatter overrides.
func mdc(e spec.Entry) string {
	m := emit.ResolveMeta(e.Meta, target)
	desc, _ := m["description"].(string)
	globs := spec.JoinGlobs(m["globs"])
	always := alwaysApplies(m)
	// An alwaysApply:true rule ignores globs entirely, so synthesizing
	// one there is pure round-trip noise against a hand-authored source;
	// omit it (#443). An alwaysApply:false rule without globs falls back
	// to the Claude spelling (`paths`, a list, comma-joined), mirroring
	// the globs->paths translation on the claude side.
	if globs == "" && !always {
		globs = strings.Join(emit.PathList(m["paths"]), ",")
	}
	// cursor.com/docs/rules defines an explicit alwaysApply/description/
	// globs matrix: alwaysApply:false with a description and no globs is
	// "Agent reads the description and pulls the rule in when relevant"
	// (relevance-based selection), and alwaysApply:false with neither is
	// "Included only when you @-mention the rule in chat" (manual only).
	// Neither means "match every file". Synthesizing `globs: "**/*"` for
	// either turned it into an unconditional auto-attach, functionally
	// alwaysApply:true (#536); leave globs empty instead so Cursor picks
	// the mode that actually matches what the rule declares.
	var b strings.Builder
	b.WriteString("---\n")
	// Emit an empty description as a bare `description:` key (no trailing
	// space) so it byte-matches a hand-authored rule on round-trip (#443).
	if desc != "" {
		b.WriteString("description: " + emit.YAMLScalar(desc) + "\n")
	} else {
		b.WriteString("description:\n")
	}
	// Quote the globs value only when YAML needs it (a leading `*`, etc.)
	// rather than always double-quoting, which rewrote `apps/foo/**` to
	// `"apps/foo/**"` and broke byte round-trips (#443).
	if globs != "" {
		b.WriteString("globs: " + emit.YAMLScalar(globs) + "\n")
	}
	fmt.Fprintf(&b, "alwaysApply: %t\n", always)
	b.WriteString("---\n\n")
	b.WriteString(e.Body)
	return b.String()
}

// UserMCPServers renders mcps as the `mcpServers` map of ~/.cursor/mcp.json,
// with the builder the project file uses.
func (Adapter) UserMCPServers(mcps []spec.Entry, notes *emit.Notes) map[string]any {
	mcps = notes.DropMCPDisabled(target, mcps, userMCPDisabledReason)
	return notes.BuildMCPServersMap(mcps, emit.MCPSchemaServersMap, emit.WithCursorMCPExtras())
}

// userMCPDisabledReason explains a server left out under sync --scope user:
// ~/.cursor/mcp.json has no per-server disable key, and a listed server
// is live in every project.
const userMCPDisabledReason = "a disabled server is left out of ~/.cursor/mcp.json, which has no per-server disable key"

// AgentCoverage names the agent fields this target writes.
func (Adapter) AgentCoverage() emit.Capabilities { return caps }

// url, args: https://cursor.com/docs/mcp#config-interpolation
func (Adapter) MCPEnvRefForms() emit.MCPEnvRefForms {
	return emit.MCPEnvRefForms{
		Env:     spec.EnvRefDollarEnv,
		Headers: spec.EnvRefDollarEnv,
		URL:     spec.EnvRefDollarEnv,
		Args:    spec.EnvRefDollarEnv,
	}
}
