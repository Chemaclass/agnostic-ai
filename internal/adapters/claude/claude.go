// Package claude emits Claude Code configs.
//
// The adapter writes these Claude Code files:
//   - agents   -> <dir>/agents/<name>.md
//   - skills   -> <dir>/skills/<name>/SKILL.md
//   - rules    -> <dir>/rules/<name>.md (one file per rule)
//   - hooks    -> <dir>/settings.json
//   - mcps     -> .mcp.json
//   - commands -> <dir>/commands/<name>.md (slash commands)
//   - settings -> <dir>/settings.json (permissions, model)
//   - environments -> <dir>/launch.json (preview servers) and setup hooks
//
// Disabled project MCP servers are rejected through disabledMcpjsonServers
// in .claude/settings.json. An internal sidecar records generated additions
// so re-enabling a server preserves manually authored rejection entries.
//
// Rules emit one file per spec under `.claude/rules/` so a hand-authored
// CLAUDE.md is never clobbered. Claude Code auto-loads every `.md` file
// under that directory (recursively) at session start, and scopes a rule
// to matching files when its frontmatter carries a `paths:` glob list. A
// spec that declares the cross-tool `globs` field (the Cursor spelling)
// emits it as `paths` here so one spec scopes the rule on both tools.
// `outputs.claude.rules-mode: import` (which appends a sentinel-marked
// block of `@.claude/rules/<name>.md` imports to the CLAUDE.md pointer
// body) predates native rules loading and stays only for users pinned to
// older Claude Code versions. Set `outputs.claude.rules-file: CLAUDE.md`
// to fall back to the legacy concatenated single-file layout instead.
//
// CLAUDE.md is written for this target in every layout, including a
// `rules-file` pointed somewhere else. Claude Code v2.1.277 reads
// AGENTS.md as project instructions when no CLAUDE.md sits at or above
// the working directory, so a project that emitted no CLAUDE.md handed
// Claude Code the AGENTS.md codex, amp, or warp wrote, rule bodies
// routed away from claude included. The user-facing toggle for that
// fallback (`cc-plugin-agents-md@builtin`, `agents-md@builtin` before
// v2.1.285; option `instructionFiles`) is user or managed scope and
// "Claude Code ignores it in project and local settings
// files", so this repo cannot turn it off; writing CLAUDE.md is the only
// lever it has. A `rules-file` off the entry point additionally gets an
// `@<path>` import in the pointer body, since a merged file outside
// `.claude/rules/` is on no documented auto-load path.
//
// Hooks support command, http, mcp_tool, and prompt handlers. Non-command
// payloads retain common filters and timeouts without command-only options.
// Import preserves these stable handlers; experimental agent hooks are excluded.
// Claude Code ignores hook `once` in settings files, so it emits with a field no-op note.
// The dedicated .mcp.json is managed as a whole document.
package claude

import (
	"cmp"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/chemaclass/agnostic-ai/internal/adapters/claudehooks"
	"github.com/chemaclass/agnostic-ai/internal/adapters/internal/emit"
	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/markdown"
	"github.com/chemaclass/agnostic-ai/internal/spec"
)

var hookPaths = emit.HookPaths{
	ProjectRootVariable: "CLAUDE_PROJECT_DIR",
	CommandForm:         emit.HookCommandForm{CommandsOnly: true},
}

func (Adapter) HookPaths() emit.HookPaths { return hookPaths }

const (
	target             = "claude"
	defaultDir         = ".claude"
	defaultRulesDir    = ".claude/rules"
	defaultCommandsDir = ".claude/commands"
	defaultAgentsDir   = ".claude/agents"
	defaultSkillsDir   = ".claude/skills"
	defaultMCPFile     = ".mcp.json"
)

var (
	// settingsOverlayPath is the project-relative path to the captured
	// non-hooks portion of `.claude/settings.json`. `agnostic-ai import
	// claude` writes this file; the emitter loads it and layers the
	// spec-derived `hooks` key on top. The overlay survives a wipe of
	// `.claude/`, so a re-sync from a fresh checkout still produces a
	// settings.json with statusLine, enabledPlugins, and any other keys
	// the user had configured.
	settingsOverlayPath = emit.Overlay(target, "claude.settings.json")
	// hookEventsOverlayPath holds the keys and event order captured
	// around `hooks` at import.
	hookEventsOverlayPath = emit.Overlay(target, "claude.settings.hook-events.json")
	helperOverlays        = emit.NewHelperOverlays(target)
)

var caps = emit.Capabilities{
	ClaudeSyntax: emit.ClaudeSyntaxSupport{
		Skills:   []spec.ClaudeSyntax{spec.ClaudeShell, spec.ClaudeArguments, spec.ClaudePositional},
		Commands: []spec.ClaudeSyntax{spec.ClaudeShell, spec.ClaudeArguments, spec.ClaudePositional},
	},
	// https://code.claude.com/docs/en/sub-agents#invoke-subagents-explicitly
	// https://code.claude.com/docs/en/skills#control-who-invokes-a-skill
	ReferenceForms: map[string]string{emit.RefAgent: "the %s subagent", emit.RefSkill: "/%s"},
	SkillFields:    emit.SkillFieldCoverage{Markdown: (Adapter{}).SkillMarkdown},
	Target:         target,
	Supports:       []spec.Kind{spec.KindAgent, spec.KindSkill, spec.KindRule, spec.KindHook, spec.KindMCP, spec.KindCommand, spec.KindSettings, spec.KindEnvironment},
	AgentFields:    []string{"effort", "mcpServers", "maxTurns", "background", "hooks", "permissionMode", "disallowedTools"},
	AgentReadonly:  true,
	SettingsFields: []string{"effort"},
	Scope:          emit.ScopeCapabilities{Filters: true, ListSelectors: true},
}

// Adapter emits Claude Code configs.
type Adapter struct{}

// New returns a Claude adapter.
func New() *Adapter { return &Adapter{} }

// Name returns the target identifier.
func (Adapter) Name() string { return target }

func (Adapter) DefaultEntryPointPath() string { return "CLAUDE.md" }

func (Adapter) Capabilities() []spec.Kind { return caps.Supports }

func (Adapter) MCPTransports() emit.MCPTransports {
	return emit.MCPTransports{OffSwitchOnly: true}
}

func (Adapter) ClaudeSyntaxSupport() emit.ClaudeSyntaxSupport { return caps.ClaudeSyntax }

var specVariablePaths = emit.VariablePaths{
	SkillsDir:   defaultSkillsDir,
	AgentsDir:   defaultAgentsDir,
	CommandsDir: defaultCommandsDir,
	RulesDir:    defaultRulesDir,
	MCPFile:     defaultMCPFile,
	Relative: map[string]string{
		emit.VarSkillsDir:   "skills",
		emit.VarAgentsDir:   "agents",
		emit.VarCommandsDir: "commands",
		emit.VarRulesDir:    "rules",
	},
}

func (Adapter) SpecVariablePaths() *emit.VariablePaths { return &specVariablePaths }

func (Adapter) WritesRulesFile() bool { return true }

func (Adapter) ScopeCapabilities() emit.ScopeCapabilities { return caps.Scope }

func (Adapter) ReferenceForms() map[string]string { return caps.ReferenceForms }

func (Adapter) GitignoreHints(cfg *config.Config) []string {
	// gitignore patterns are always forward-slashed, so normalize the
	// joined paths even though the dir override may arrive OS-native.
	dir := filepath.ToSlash(filepath.Clean(emit.OutputDir(cfg, target, defaultDir)))
	return []string{
		dir + "/agent-memory-local/",
		dir + "/settings.local.json",
		dir + "/worktrees/",
		dir + "/scheduled_tasks.lock",
	}
}

func noteFrontmatterSize(sess *emit.Session, kind spec.Kind, name, path, body string) {
	const limit = 64 * 1024
	if len(body) <= limit || sess.UserTier() || sess.IsUnmanaged(path) {
		return
	}
	frontmatter, _, _, _ := spec.SplitRawFrontmatter([]byte(body))
	if size := len(frontmatter); size > limit {
		sess.Notes().NoteTargetText(target, kind, 1, fmt.Sprintf("%s: %s %s has %d bytes of frontmatter, over Claude Code's 64 KB per-file limit. Shorten its frontmatter so Claude Code 2.1.340 or later can load it", target, kind, name, size))
		sess.Notes().EntryOmitted(target, kind, name)
	}
}

// Emit writes the agents, skills, rules, and hook settings.
func (Adapter) Emit(sess *emit.Session, b spec.Bundle, cfg *config.Config, dryRun bool) error {
	if err := emit.ReportUnsupported(caps, b, cfg.OnUnsupported, sess); err != nil {
		return err
	}
	if !sess.ComparingCommittedContent() {
		if err := (Adapter{}).RefuseSpecs(b, cfg); err != nil {
			return err
		}
	}

	dir := emit.OutputDir(cfg, target, defaultDir)
	if err := emitAutoMemoryDirectory(sess, dir, cfg, dryRun); err != nil {
		return err
	}

	if err := reportWidenedTools(b.Agents, cfg.OnUnsupported, sess.Notes()); err != nil {
		return err
	}
	agentsDir := emit.OutputAgentsDir(cfg, target, emit.OutputSubDir(cfg, target, "agents", defaultAgentsDir))
	if err := (Adapter{}).EmitAgents(sess, b.Agents, agentsDir, dryRun); err != nil {
		return err
	}

	skillsDir := emit.OutputSkillsDir(cfg, target, emit.OutputSubDir(cfg, target, "skills", defaultSkillsDir))
	for _, s := range b.Skills {
		options := emit.SkillFolderOptions{SkipAsset: claudeSkillSkipFor(s)}
		body := (Adapter{}).SkillMarkdown(s)
		noteFrontmatterSize(sess, spec.KindSkill, s.Name, filepath.Join(skillsDir, s.Name, "SKILL.md"), body)
		if err := sess.WriteSkillFolderFiles(s, skillsDir, body, dryRun, options); err != nil {
			return err
		}
	}

	commandsDir := emit.OutputCommandsDir(cfg, target, emit.OutputSubDir(cfg, target, "commands", defaultCommandsDir))
	for _, c := range b.Commands {
		path := filepath.Join(commandsDir, c.Name+".md")
		body := emit.DocumentStyled(c.Meta, c.MetaKeys, c.MetaStyles, c.Body, target)
		noteFrontmatterSize(sess, spec.KindCommand, c.Name, path, body)
		if err := sess.WriteEntryFile(path, emit.WithHeader(body, emit.FormatMarkdown), dryRun, c); err != nil {
			return err
		}
	}

	if err := writeRules(sess, b.Rules, cfg, dryRun); err != nil {
		return err
	}

	hooks := b.HooksFor(target)
	if slices.Contains(cfg.Targets, "cursor") {
		NoteCursorDropsArgs(hooks, ".claude/settings.json", sess.Notes())
	}
	setupHooks, err := emitWorktreeSetup(sess, b.Environments, dir, dryRun)
	if err != nil {
		return err
	}
	cloudHooks, err := emitCloudInstall(sess, b.Environments, cfg, dryRun)
	if err != nil {
		return err
	}
	hooksForSettings := append(GuardCursorCopies(cfg, hooks, sess.CursorHookCopy), setupHooks...)
	if err := writeSettings(sess, append(hooksForSettings, cloudHooks...), b.Settings, b.MCPs, dir, cfg, dryRun); err != nil {
		return err
	}
	if err := emitLaunch(sess, b.Environments, dir, dryRun); err != nil {
		return err
	}

	if err := sess.MaterializeHookScripts(hooks, target, dryRun); err != nil {
		return err
	}

	if err := sess.RestoreHelperFiles(helperOverlays, dryRun); err != nil {
		return err
	}

	mcps := withoutMCPDisabled(b.MCPs)
	noteReservedNames(b.Skills, b.Commands, mcps, sess.Notes())
	return sess.WriteMCPFile(mcps, emit.MCPSchemaServersMap,
		emit.OutputMCPFile(cfg, target, defaultMCPFile), dryRun, emit.WithClaudeMCPExtras())
}

func (*Adapter) RendersSpecFile(e spec.Entry, _ *config.Config, asset string) bool {
	if e.Kind == spec.KindSettings {
		settings := []spec.Entry{e}
		return len(buildSpecSettings(settings, emit.DiscardNotes)) > 0 || len(emit.SettingsCustomKeys(settings, target)) > 0
	}
	return asset == "" || !claudeSkillSkipFor(e)(asset)
}

// claudeSkillSkipFor returns a per-skill skip predicate honoring the
// hardcoded codex-only entries (`SKILL.md`, `agents/`) plus any top-
// level paths the importer recorded as codex-only under
// `x-codex.assets`. Callers pass the predicate to emit.CopyTree.
func claudeSkillSkipFor(s spec.Entry) func(string) bool {
	codexOnly := codexOnlyAssets(s.Meta)
	return func(rel string) bool {
		if isClaudeSkillSkippedAsset(rel) {
			return true
		}
		for _, top := range codexOnly {
			if rel == top || strings.HasPrefix(rel, top+"/") {
				return true
			}
		}
		return false
	}
}

// codexOnlyAssets reads the list under `meta["x-codex"]["assets"]` and
// returns each entry as a string. Returns nil for the common case (no
// codex-only assets recorded). Accepts both `[]any` (yaml.v3 decode)
// and `[]string` (round-tripped through structs).
func codexOnlyAssets(meta map[string]any) []string {
	x, ok := meta["x-codex"].(map[string]any)
	if !ok {
		return nil
	}
	switch xs := x["assets"].(type) {
	case []string:
		return xs
	case []any:
		out := make([]string, 0, len(xs))
		for _, v := range xs {
			if s, ok := v.(string); ok && s != "" {
				out = append(out, s)
			}
		}
		return out
	}
	return nil
}

// isClaudeSkillSkippedAsset reports whether the given skill-relative path
// should be omitted from `.claude/skills/<name>/`. SKILL.md gets re-rendered
// from the spec, and `agents/openai.yaml` (plus the entire `agents/`
// subtree it lives in) is a codex-only artifact Claude does not read.
func isClaudeSkillSkippedAsset(rel string) bool {
	if rel == "SKILL.md" {
		return true
	}
	if rel == "agents" || strings.HasPrefix(rel, "agents/") {
		return true
	}
	return false
}

// writeSettings renders `.claude/settings.json` by layering, in order
// of increasing precedence:
//
//  1. Overlay captured during `import claude` (covers anything the user
//     keeps inside `.claude/settings.json` directly). When the overlay
//     is absent, the existing `.claude/settings.json` on disk is used as
//     the base instead so user-edited keys survive until `import claude`
//     captures them.
//  2. Agnostic `settings` specs (`.agnostic-ai/settings/*.yaml`), the
//     cross-tool source for permissions and default model.
//  3. First-class fields from `outputs.claude.settings` in
//     `agnostic-ai.yaml` (statusLine, permissions, env, model, etc).
//     Being claude-specific, these override the generic spec.
//  4. Spec-derived `hooks` block, emitted via ordered JSON so
//     `{type, command}` and `{matcher, hooks}` stay in lifecycle order
//     instead of alpha-sorted map order.
//  5. The `x-claude` block on a settings spec, the escape hatch for
//     every key in that file this adapter does not model. It is
//     applied last because it is the most specific statement of
//     intent: an author writing Claude Code's own spelling means that
//     key (#949). It merges with the layers above rather than
//     replacing them, so an `x-claude.permissions.deny` entry joins
//     the translated deny list instead of erasing it; a scalar, which
//     has no parts to keep, is still replaced (#966).
//
// Short-circuit: all layers empty -> write nothing.
func writeSettings(sess *emit.Session, hooks, settings, mcps []spec.Entry, dir string, cfg *config.Config, dryRun bool) error {
	path := filepath.Join(dir, "settings.json")
	policy, err := readMCPRejections(mcps, dir, cfg)
	if err != nil {
		return err
	}
	if policy.active && (sess.IsUnmanaged(path) || sess.IsUnmanaged(policy.path)) {
		return fmt.Errorf("claude: MCP rejection settings and ownership state must both be managed: %s", path)
	}
	overlay, overlayOK, err := loadSettingsOverlay(sess)
	if err != nil {
		return err
	}
	if _, err := spec.ProtectedPaths(settings); err != nil {
		return err
	}
	owned, err := readOwnedPermissions(dir)
	if err != nil {
		return err
	}
	specSettings := buildSpecSettings(settings, sess.Notes())
	configSettings := buildConfigSettings(cfg)
	retired := retiredConfigKeys(cfg, sess.Notes())
	custom := emit.SettingsCustomKeys(settings, target)
	noteProjectSettingsScope(settings, custom, sess.Notes())
	hasSpec := len(specSettings) > 0
	hasConfig := len(configSettings) > 0
	hasHooks := len(hooks) > 0
	noteRetiredOverlayKeys(overlay, retired, sess.Notes())
	retiredOnDisk, err := settingsFileHasKey(path, retired)
	if err != nil {
		return err
	}
	cleanupOnly := !overlayOK && !hasHooks && !hasConfig && !hasSpec && len(custom) == 0 && !policy.active && !retiredOnDisk
	if cleanupOnly && !owned.Exists() {
		return nil
	}
	doc := overlay
	settingsSource := settingsOverlayPath
	if doc == nil {
		settingsSource = path
		// No overlay yet: fall back to the existing settings.json on
		// disk so a user-edited statusLine survives until `import
		// claude` captures it. Skipped only in dryRun; capture reads it
		// so `sync --check` and `doctor --fix` keep the user's keys.
		doc, err = loadSettingsFromDisk(path, dryRun)
		if err != nil {
			return err
		}
		if doc == nil {
			doc = emit.NewOrderedJSON()
		}
	}
	claimed := claimedSettingsKeys(hooks, custom, specSettings, configSettings)
	produced := producedCustomSettingsKeys(custom)
	for _, key := range claimed {
		produced = append(produced, key.Path)
	}
	if len(hooks) > 0 {
		produced = append(produced, []string{"hooks"})
	}
	var released [][]string
	if overlay == nil {
		released = sess.DropRetiredMergedParents(path, doc, claimed, produced)
	}
	if err := policy.removeOwned(doc); err != nil {
		return err
	}
	for _, k := range retired {
		doc.Delete(k)
	}
	if err := dropStaleHookTargetEnv(doc, hooks); err != nil {
		return fmt.Errorf("%s: %w", settingsSource, err)
	}
	layers := projectSettingsLayers{spec: specSettings, config: configSettings, custom: custom}
	merged, err := layers.apply(sess, doc, path, settingsSource, overlay != nil, owned, hooks)
	if err != nil {
		return err
	}
	claimed = append(claimed, merged.hookClaims...)
	permissions := docPermissions(doc)
	if err := owned.Record(sess, permissions, merged.keep, merged.generated, dryRun); err != nil {
		return err
	}
	owns := emit.OwnedRulesOf(permissions, merged.keep, merged.generated)
	if owned.Exists() && len(owns) == 0 {
		sess.MarkCleanupOnly(filepath.Join(dir, OwnedPermissionsFile))
	}
	rejected, err := policy.apply(sess, doc, dryRun)
	if err != nil {
		return err
	}
	indent := detectSettingsIndent(sess, path)
	if overlay != nil {
		raw, err := emit.MarshalJSONIndentWith(doc, indent)
		if err != nil {
			return err
		}
		return sess.WriteFile(path, string(raw)+"\n", dryRun)
	}
	// The owned-rules record is the whole truth for the rule lists: a list
	// with none of sync's rules left releases what an earlier sync claimed.
	for _, list := range emit.PermissionLists() {
		if rules := owns[list]; len(rules) > 0 {
			claimed = append(claimed, emit.MergedKey{Path: []string{"permissions", list}, Items: rules})
		} else {
			released = append(released, []string{"permissions", list})
		}
	}
	released = append(released, releasedHookKeys(doc, hooks)...)
	// Like the rule lists, the rejection list holds the user's entries
	// too, and its record decides which ones are sync's.
	if len(rejected) > 0 {
		claimed = append(claimed, emit.MergedKey{Path: []string{rejectionKey}, Items: rejected})
	} else {
		released = append(released, []string{rejectionKey})
	}
	for _, layer := range merged.generated {
		for k, v := range layer {
			switch v.(type) {
			case []any, []string, map[string]any:
			default:
				claimed = append(claimed, emit.MergedKey{Path: []string{"permissions", k}})
			}
		}
	}
	// The file on disk is the base, so a key an earlier sync set and the
	// specs no longer produce would stay without this (#1549).
	released = append(released, sess.DropStaleMergedKeys(path, doc, claimed, released, produced)...)
	raw, err := emit.MarshalJSONIndentWith(doc, indent)
	if err != nil {
		return err
	}
	if err := sess.WriteMergedJSON(path, string(raw)+"\n", claimed, released, dryRun); err != nil {
		return err
	}
	if cleanupOnly {
		sess.MarkCleanupOnly(path)
	}
	return nil
}

type projectSettingsLayers struct {
	spec, config, custom map[string]any
}

type projectSettingsMerge struct {
	keep       map[string]any
	generated  []map[string]any
	hookClaims []emit.MergedKey
}

func (layers projectSettingsLayers) apply(sess *emit.Session, doc *emit.OrderedJSON, path, settingsSource string, hasOverlay bool, owned emit.OwnedRules, hooks []spec.Entry) (projectSettingsMerge, error) {
	// `permissions` is a nested object whose allow/deny/ask lists are
	// additive security rules. A wholesale key replace would drop rules a
	// lower layer authored (e.g. config setting only `deny` would erase a
	// spec `allow`). Union them across overlay (base), spec, then config so
	// no layer silently loses another's rules. Scalars keep last-wins.
	// Without an overlay the base is the file on disk, which holds the
	// rules the last sync added, so those are stripped first. An overlay
	// is the user's own settings and is never stripped.
	docBase := docPermissions(doc)
	base, keep := docBase, docBase
	if !hasOverlay {
		base = owned.Strip(docBase)
		keep = nil
		if owned.Recorded() {
			keep = base
		}
	}
	translated := translatedSettingsKeys(layers.spec, layers.config, len(hooks) > 0)
	generated := []map[string]any{mapOf(layers.spec["permissions"]), mapOf(layers.config["permissions"]), mapOf(mapOf(layers.custom)["permissions"])}
	mergedPerms := mergePermissions(base, mapOf(layers.spec["permissions"]), mapOf(layers.config["permissions"]))
	delete(layers.spec, "permissions")
	delete(layers.config, "permissions")
	if len(mergedPerms) > 0 {
		layers.spec["permissions"] = mergedPerms
	} else if docBase != nil {
		doc.Delete("permissions")
	}
	var err error
	for _, k := range orderedConfigKeys(layers.spec) {
		if err := doc.Set(k, layers.spec[k]); err != nil {
			return projectSettingsMerge{}, fmt.Errorf("claude settings: marshal %s: %w", k, err)
		}
	}
	for _, k := range orderedConfigKeys(layers.config) {
		value := layers.config[k]
		if object, ok := value.(map[string]any); ok {
			if !hasOverlay {
				value, err = sess.MergeJSONEntriesInto(path, doc, k, object)
				if err != nil {
					return projectSettingsMerge{}, err
				}
			} else {
				value = mergeCustomKey(emit.DiscardNotes, doc, k, value)
			}
		}
		if err := doc.Set(k, value); err != nil {
			return projectSettingsMerge{}, fmt.Errorf("claude settings: marshal %s: %w", k, err)
		}
	}
	var hookClaims []emit.MergedKey
	switch {
	case !hasOverlay:
		// Merging into the file on disk: keep the hook entries sync did
		// not write, and claim only its own (#1858).
		hookClaims, err = mergeHooksInto(sess, doc, path, hooks)
		if err != nil {
			return projectSettingsMerge{}, err
		}
	case len(hooks) > 0:
		order := loadCapturedHookOrderWithSession(sess)
		if err := doc.SetAt(order.Index(doc.Keys()), "hooks", hookSettingsJSONWithOrder(sess, hooks, order.Events, sess.Notes())); err != nil {
			return projectSettingsMerge{}, fmt.Errorf("claude settings: marshal hooks: %w", err)
		}
	default:
		doc.Delete("hooks")
	}
	if err := addHookTargetEnv(doc, hooks); err != nil {
		return projectSettingsMerge{}, fmt.Errorf("%s: %w", settingsSource, err)
	}
	for _, k := range orderedConfigKeys(layers.custom) {
		notes := emit.DiscardNotes
		if translated[k] {
			notes = sess.Notes()
		}
		if err := doc.Set(k, mergeCustomKey(notes, doc, k, layers.custom[k])); err != nil {
			return projectSettingsMerge{}, fmt.Errorf("claude settings: marshal %s: %w", k, err)
		}
	}
	return projectSettingsMerge{keep: keep, generated: generated, hookClaims: hookClaims}, nil
}

// releasedHookKeys gives up hook paths removed while rendering the current specs.
func releasedHookKeys(doc *emit.OrderedJSON, hooks []spec.Entry) [][]string {
	var released [][]string
	if _, kept := doc.Get("hooks"); len(hooks) == 0 && !kept {
		released = append(released, []string{"hooks"})
	}
	if !hasCommandHook(hooks) && !docHasEnv(doc, emit.HookTargetEnv) {
		released = append(released, []string{"env", emit.HookTargetEnv})
		if _, kept := doc.Get("env"); !kept {
			released = append(released, []string{"env"})
		}
	}
	return released
}

func docHasEnv(doc *emit.OrderedJSON, name string) bool {
	raw, ok := doc.Get("env")
	if !ok {
		return false
	}
	var env map[string]json.RawMessage
	if err := json.Unmarshal(raw, &env); err != nil {
		return true
	}
	_, ok = env[name]
	return ok
}

func producedCustomSettingsKeys(custom map[string]any) [][]string {
	var produced [][]string
	for key, value := range custom {
		if object, ok := value.(map[string]any); ok && len(object) > 0 {
			for child := range object {
				produced = append(produced, []string{key, child})
			}
		} else {
			produced = append(produced, []string{key})
		}
	}
	return produced
}

// claimedSettingsKeys lists the key paths sync set in a settings.json it
// merged into, so a sync that stops writing the file takes out only
// those. Permissions hold the user's rules too, so the caller claims
// only the rules the owned-rules record lists. An `x-claude` value merges into the file's, so only
// its scalars, top-level or one object deep, are claimed: a list or
// object under it may hold the user's entries.
func claimedSettingsKeys(hooks []spec.Entry, custom map[string]any, layers ...map[string]any) []emit.MergedKey {
	var claimed []emit.MergedKey
	if hasCommandHook(hooks) {
		claimed = append(claimed, emit.MergedKey{Path: []string{"env", emit.HookTargetEnv}})
	}
	for _, layer := range layers {
		for k, value := range layer {
			if k == "permissions" {
				continue
			}
			if object, ok := value.(map[string]any); ok {
				for child := range object {
					claimed = append(claimed, emit.MergedKey{Path: []string{k, child}})
				}
			} else {
				claimed = append(claimed, emit.MergedKey{Path: []string{k}})
			}
		}
	}
	for k, v := range custom {
		switch value := v.(type) {
		case map[string]any:
			if k == "permissions" {
				continue
			}
			for child, childValue := range value {
				switch childValue.(type) {
				case map[string]any, []any:
				default:
					claimed = append(claimed, emit.MergedKey{Path: []string{k, child}})
				}
			}
		case []any:
		default:
			claimed = append(claimed, emit.MergedKey{Path: []string{k}})
		}
	}
	return claimed
}

// translatedSettingsKeys names the keys the spec or config layer wrote,
// so a hatch value replacing one of them is noted, while one replacing
// only the user's own overlay or file stays silent.
func translatedSettingsKeys(specSettings, configSettings map[string]any, hasHooks bool) map[string]bool {
	keys := map[string]bool{"hooks": hasHooks}
	for k := range specSettings {
		keys[k] = true
	}
	for k := range configSettings {
		keys[k] = true
	}
	return keys
}

// mergeCustomKey merges one `x-claude` value onto whatever the layers
// below already put under that key instead of replacing it: a list
// unions, an object merges key by key, and a scalar is replaced
// because it has no parts to keep. The same rule every other settings
// target follows, spelled against the ordered document this adapter
// writes. Before it, an `x-claude.permissions.deny` entry erased the
// translated deny list and said nothing (#966).
//
// A value the document holds in a form this cannot parse falls back to
// the hatch alone, which is what the write did before either way.
func mergeCustomKey(notes *emit.Notes, doc *emit.OrderedJSON, key string, value any) any {
	raw, ok := doc.Get(key)
	if !ok {
		return value
	}
	var existing any
	if err := json.Unmarshal(raw, &existing); err != nil {
		return value
	}
	return notes.MergeSettingsCustomValue(target, key, existing, value)
}

// detectSettingsIndent sniffs the indent style of the overlay (preferred,
// since it captures the author's original byte-for-byte) and falls back
// to the existing on-disk settings.json. Returns "" when neither file
// has a discoverable indent, in which case MarshalJSONIndentWith uses
// its 2-space default. Lets a user with a 4-space settings.json keep
// 4-space indent across a round-trip.
func detectSettingsIndent(sess *emit.Session, settingsPath string) string {
	candidates := []string{
		settingsOverlayPath,
		settingsPath,
	}
	for _, p := range candidates {
		read := os.ReadFile
		if p == settingsOverlayPath {
			read = sess.ReadOverlay
		}
		data, err := read(p)
		if err != nil {
			continue
		}
		if indent := emit.DetectJSONIndent(data); indent != "" {
			return indent
		}
	}
	return ""
}

// loadCapturedHookOrder reads the sidecar file
// `.agnostic-ai/overlays/claude.settings.hook-events.json` written by
// import. Returns the zero Order when the file is absent or malformed;
// the caller then appends `hooks` and falls back to canonical lifecycle
// order.
func loadCapturedHookOrder() claudehooks.Order {
	return loadCapturedHookOrderWithSession(nil)
}

func loadCapturedHookOrderWithSession(sess *emit.Session) claudehooks.Order {
	data, err := sess.ReadOverlay(hookEventsOverlayPath)
	if err != nil {
		return claudehooks.Order{}
	}
	var order claudehooks.Order
	if err := json.Unmarshal(data, &order); err != nil {
		return claudehooks.Order{}
	}
	return order
}

// loadSettingsFromDisk reads an existing `.claude/settings.json` as the
// base when no captured overlay is available. Returns (nil, nil) when
// the file is absent or in dryRun. Capture mode (sync --check, doctor,
// status) still reads it: the user's keys are part input, not a pure
// output, so the captured bytes must match what sync writes. Skipping
// the read reported false drift and let `doctor --fix` delete those keys
// for users who never ran `import claude` (#465). Mirrors the overlay
// reader, which already reads during capture for the same reason (#215).
func loadSettingsFromDisk(path string, dryRun bool) (*emit.OrderedJSON, error) {
	if dryRun {
		return nil, nil
	}
	data, err := os.ReadFile(path)
	if emit.IsAbsent(err) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", path, err)
	}
	doc := emit.NewOrderedJSON()
	if err := json.Unmarshal(data, doc); err != nil {
		return nil, fmt.Errorf("parse %s: %w", path, err)
	}
	return doc, nil
}

// settingsFileHasKey reports whether the settings.json at path holds any of
// keys. It reads the file even in a dry run, so `sync --check` removes a
// retired key exactly when the real sync does. Only a missing file counts
// as not holding them; any other read or parse failure is returned.
func settingsFileHasKey(path string, keys []string) (bool, error) {
	if len(keys) == 0 {
		return false, nil
	}
	data, err := os.ReadFile(path)
	if emit.IsAbsent(err) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("read %s: %w", path, err)
	}
	var doc map[string]json.RawMessage
	if err := json.Unmarshal(data, &doc); err != nil {
		return false, fmt.Errorf("parse %s: %w", path, err)
	}
	for _, k := range keys {
		if _, ok := doc[k]; ok {
			return true, nil
		}
	}
	return false, nil
}

// orderedConfigKeys returns the keys of `configSettings` in a stable
// emit order. agnostic-ai-managed keys land in a canonical sequence so
// the diff stays predictable when none of them exist in the overlay yet.
func orderedConfigKeys(m map[string]any) []string {
	const canonical = "statusLine,permissions,enabledPlugins,env,model,outputStyle,apiKeyHelper,cleanupPeriodDays,attribution,includeCoAuthoredBy,bashOutputMaxChars"
	out := make([]string, 0, len(m))
	seen := make(map[string]bool, len(m))
	for _, k := range strings.Split(canonical, ",") {
		if _, ok := m[k]; ok && !seen[k] {
			out = append(out, k)
			seen[k] = true
		}
	}
	for k := range m {
		if !seen[k] {
			out = append(out, k)
		}
	}
	return out
}

// loadSettingsOverlay reads the captured settings overlay from
// `.agnostic-ai/overlays/claude.settings.json`. Returns (doc, true, nil)
// when the overlay exists and parses, (nil, false, nil) when it is
// absent, and (nil, false, err) on a parse failure or unexpected read
// error. Dry-run and capture read it too: it is a project-source input
// under `.agnostic-ai/`, not a previously emitted output, so skipping it
// would make previews and `sync --check` diverge from a real sync.
func loadSettingsOverlay(sess *emit.Session) (*emit.OrderedJSON, bool, error) {
	data, err := sess.ReadOverlay(settingsOverlayPath)
	if emit.IsAbsent(err) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	doc := emit.NewOrderedJSON()
	if err := json.Unmarshal(data, doc); err != nil {
		return nil, false, fmt.Errorf("parse %s: %w", settingsOverlayPath, err)
	}
	return doc, true, nil
}

func (Adapter) RulesImportDir(cfg *config.Config) string { return projectRulesDir(cfg) }

func (Adapter) SupportsFileImports() bool { return true }

func projectRulesDir(cfg *config.Config) string {
	return emit.OutputRulesDir(cfg, target, emit.OutputSubDir(cfg, target, "rules", defaultRulesDir))
}

// writeRules emits rules per-file under `.claude/rules/<name>.md` by
// default; Claude Code discovers every `.md` under that directory at
// session start. Setting `outputs.claude.rules-file` switches back to
// the legacy single-file concatenated layout (typically CLAUDE.md),
// which then also carries the project-local instructions (see
// emit.AppendLegacyEntryPointLocal).
func writeRules(sess *emit.Session, rules []spec.Entry, cfg *config.Config, dryRun bool) error {
	if rulesFile := emit.OutputRulesFile(cfg, target, ""); rulesFile != "" {
		var sb strings.Builder
		sb.WriteString(emit.HeaderBlock(emit.FormatMarkdown))
		for _, r := range rules {
			body, shift := markdown.NestHeadings(r.Body, 2)
			body += "\n\n"
			sb.WriteString("## " + r.Name + "\n\n" + emit.BodySourceComment(r.Path, body, shift) + body)
		}
		content, err := sess.AppendLegacyEntryPointLocal(cfg, target, sb.String())
		if err != nil {
			return err
		}
		// With no rules, only a tiers or local block keeps the file: the central
		// writer skips an entry point this document owns.
		if len(rules) == 0 && content == sb.String() {
			return nil
		}
		return sess.WriteEntryFile(rulesFile, content, dryRun, rules...)
	}
	rulesDir := projectRulesDir(cfg)
	scoped := map[string]*strings.Builder{}
	for _, r := range rules {
		path := filepath.Join(rulesDir, r.EffectiveScope(), r.Name+".md")
		meta, keys := ruleMetaWithPaths(r.Meta, r.MetaKeys)
		body := emit.WithHeader(emit.DocumentStyled(meta, keys, r.MetaStyles, r.Body, target), emit.FormatMarkdown)
		if err := sess.WriteEntryFile(path, body, dryRun, r); err != nil {
			return err
		}
		if scope := r.EffectiveScope(); scope != "" {
			if scoped[scope] == nil {
				scoped[scope] = &strings.Builder{}
			}
			scoped[scope].WriteString(body + "\n")
		}
	}
	for _, scope := range emit.AgentsCompanionDirs(cfg, rules) {
		if err := sess.RemoveAgentsCompanion(scope, scoped[scope].String(), dryRun); err != nil {
			return err
		}
	}
	return nil
}

// AlwaysOnRule reports whether Claude Code loads r at launch: its rule
// file carries no `paths`.
func (Adapter) AlwaysOnRule(r spec.Entry) bool {
	meta, _ := ruleMetaWithPaths(r.Meta, nil)
	_, paths := emit.ResolveMeta(meta, target)["paths"]
	return !paths
}

// ruleMetaWithPaths maps the cross-tool `globs` scoping field (the
// Cursor spelling, a string or list) onto Claude Code's `paths:` list so
// one spec scopes the rule on every tool. A spec that already declares
// `paths` wins untouched. `globs` and `alwaysApply` are dropped from the
// Claude emit either way: Claude's rule frontmatter defines only
// `paths`, and a rule without it is always-on by default. Returns the
// input unchanged when there is nothing to translate.
func ruleMetaWithPaths(meta map[string]any, keys []string) (map[string]any, []string) {
	if meta == nil {
		return meta, keys
	}
	globs, hasGlobs := meta["globs"]
	_, hasAlways := meta["alwaysApply"]
	_, hasScope := meta["scope"]
	if !hasGlobs && !hasAlways && !hasScope {
		return meta, keys
	}
	out := make(map[string]any, len(meta))
	for k, v := range meta {
		if k == "globs" || k == "alwaysApply" || k == "scope" {
			continue
		}
		out[k] = v
	}
	_, hasPaths := meta["paths"]
	paths := spec.GlobList(globs)
	addPaths := !hasPaths && len(paths) > 0
	outKeys := make([]string, 0, len(keys))
	for _, k := range keys {
		switch k {
		case "globs":
			if addPaths {
				outKeys = append(outKeys, "paths")
			}
		case "alwaysApply", "scope":
		default:
			outKeys = append(outKeys, k)
		}
	}
	if addPaths {
		out["paths"] = paths
	}
	return out, outKeys
}

// hookSettingsJSONWithOrder returns the `"hooks"` block as ordered JSON.
// preferred is the event-key order captured at import time (sidecar
// `.agnostic-ai/overlays/claude.settings.hook-events.json`). Events in
// preferred come first in that order; the remainder follow canonical
// lifecycle order; new events not in either land at the tail in
// first-seen order.
func hookSettingsJSONWithOrder(sess *emit.Session, hooks []spec.Entry, preferred []string, notes *emit.Notes) *emit.OrderedJSON {
	var groups emit.HookGroups[string, claudehooks.CommandEntry]
	onceNoOp := 0
	var emittedHooks []spec.Entry
	for _, h := range hooks {
		event, _ := h.Meta["event"].(string)
		matcher, _ := h.Meta["matcher"].(string)
		if event == "" {
			continue
		}
		handlers := hookHandlersWithSession(sess, h, notes)
		if len(handlers) == 0 {
			continue
		}
		if emit.HookBoolMeta(h.Meta, "once") {
			onceNoOp++
		}
		emittedHooks = append(emittedHooks, h)
		for _, handler := range handlers {
			groups.Add(event, matcher, handler)
		}
	}
	NoteFailClosedNoOps(emittedHooks, notes)
	NoteHookEventNoOps(emittedHooks, notes)
	notes.FieldNoOp(target, spec.KindHook, "once", onceNoOp,
		"Claude Code only honors once for hooks declared in skill frontmatter; a settings.json or agent-frontmatter hook keeps running every time")
	lifecycle := slices.Concat(preferred, hookEventLifecycleOrder)
	order, byEvent := emit.OrderedHookGroups(groups, lifecycle, cmp.Compare[string], func(matcher string, handlers []claudehooks.CommandEntry) claudehooks.Group {
		return claudehooks.Group{Matcher: matcher, Hooks: handlers}
	})
	doc := emit.NewOrderedJSON()
	for _, event := range order {
		_ = doc.Set(event, byEvent[event])
	}
	return doc
}

// The `.claude/settings.json` hook wire structs (matcher groups and
// command entries) live in internal/adapters/claudehooks so the importer
// decodes the exact shape this emitter writes.

// hookEventLifecycleOrder names the canonical sequence the Claude Code
// hooks reference uses when listing hook events. Events that appear in
// the user's spec but are not in this list fall through to the tail in
// the order they were first encountered.
var hookEventLifecycleOrder = []string{
	"Setup",
	"SessionStart",
	"UserPromptSubmit",
	"UserPromptExpansion",
	"PreSkillShellCommand",
	"InstructionsLoaded",
	"PreToolUse",
	"PermissionRequest",
	"PermissionDenied",
	"PostToolUse",
	"PostToolUseFailure",
	"PostToolBatch",
	"Elicitation",
	"ElicitationResult",
	"MessageDisplay",
	"SubagentStart",
	"SubagentStop",
	"TaskCreated",
	"TaskCompleted",
	"Stop",
	"StopFailure",
	"TeammateIdle",
	"Notification",
	"ConfigChange",
	"CwdChanged",
	"DirectoryAdded",
	"FileChanged",
	"PreCompact",
	"PostCompact",
	"WorktreeCreate",
	"WorktreeRemove",
	"SessionEnd",
}

// hookIntMeta extracts an integer field from a hook spec's Meta map.
// YAML decodes numerics as int/int64/float64 depending on representation,
// so each plausible concrete type is checked. Returns 0 when the key is
// absent, an unparseable string, or any other type.
func hookIntMeta(meta map[string]any, key string) int {
	switch v := meta[key].(type) {
	case int:
		return v
	case int64:
		return int(v)
	case float64:
		return int(v)
	case string:
		var n int
		_, err := fmt.Sscanf(v, "%d", &n)
		if err != nil {
			return 0
		}
		return n
	}
	return 0
}

// UserMCPServers renders mcps as the top-level `mcpServers` map of
// ~/.claude.json, with the builder the project .mcp.json uses.
func (Adapter) UserMCPServers(mcps []spec.Entry, notes *emit.Notes) map[string]any {
	mcps = notes.DropMCPDisabled(target, mcps, userMCPDisabledReason)
	return notes.BuildMCPServersMap(mcps, emit.MCPSchemaServersMap, emit.WithClaudeMCPExtras())
}

// userMCPDisabledReason explains a dropped `disabled: true` under sync
// --scope user: user-scope servers have no per-server disable key.
const userMCPDisabledReason = "a disabled server is left out of ~/.claude.json, where a user server is live in every project"

// mergeHooksInto sets doc's `hooks` to the entries on disk sync did not
// write plus the ones hooks plan, per event, and returns the claims on
// sync's own entries. A new event lands in the captured import order.
func mergeHooksInto(sess *emit.Session, doc *emit.OrderedJSON, path string, hooks []spec.Entry) ([]emit.MergedKey, error) {
	notes := sess.Notes()
	order := loadCapturedHookOrderWithSession(sess)
	var planned map[string][]any
	var plannedOrder []string
	if rendered := hookSettingsJSONWithOrder(sess, hooks, order.Events, notes); rendered != nil {
		raw, err := emit.MarshalJSONCompact(rendered)
		if err != nil {
			return nil, fmt.Errorf("claude settings: marshal hooks: %w", err)
		}
		if planned, err = emit.RawEventLists(raw); err != nil {
			return nil, fmt.Errorf("claude settings: hooks: %w", err)
		}
		plannedOrder = rendered.Keys()
	}
	onDisk := map[string][]any{}
	diskOrder := emit.NewOrderedJSON()
	if raw, ok := doc.Get("hooks"); ok {
		var err error
		if onDisk, err = emit.RawEventLists(raw); err != nil || json.Unmarshal(raw, diskOrder) != nil {
			// A hooks value sync cannot read stays as the user wrote it.
			return nil, nil
		}
	}
	merged, claims := sess.MergeOwnedLists(path, []string{"hooks"}, onDisk, planned)
	if len(merged) == 0 {
		doc.Delete("hooks")
		return nil, nil
	}
	out := emit.NewOrderedJSON()
	for _, event := range append(diskOrder.Keys(), plannedOrder...) {
		if _, done := out.Get(event); done {
			continue
		}
		if entries, ok := merged[event]; ok {
			if err := out.Set(event, entries); err != nil {
				return nil, fmt.Errorf("claude settings: marshal hooks: %w", err)
			}
		}
	}
	if err := doc.SetAt(order.Index(doc.Keys()), "hooks", out); err != nil {
		return nil, fmt.Errorf("claude settings: marshal hooks: %w", err)
	}
	var claimed []emit.MergedKey
	for _, event := range out.Keys() {
		if items := claims[event]; len(items) > 0 {
			claimed = append(claimed, emit.MergedKey{Path: []string{"hooks", event}, Items: items})
		}
	}
	return claimed, nil
}

// AgentCoverage names the agent fields this target writes.
func (Adapter) AgentCoverage() emit.Capabilities { return caps }

// url, args: https://code.claude.com/docs/en/mcp#environment-variable-expansion-in-mcp-json
func (Adapter) MCPEnvRefForms() emit.MCPEnvRefForms {
	return emit.MCPEnvRefForms{
		Env:      spec.EnvRefDollar,
		Headers:  spec.EnvRefDollar,
		URL:      spec.EnvRefDollar,
		Args:     spec.EnvRefDollar,
		Defaults: true,
	}
}
