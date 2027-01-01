// Package codex emits Codex CLI configs.
//
// The project-root `AGENTS.md` is written centrally by `sync` as a
// slim pointer to the source specs (one body shared with every other
// target's entry-point file). When `outputs.codex.rules-file` is set,
// this adapter instead writes the legacy concatenated layout at that
// path so users on older workflows keep their behavior.
//
// Agents emit as one TOML file per agent under .codex/agents/ (override
// via outputs.codex.agents-dir) following the Codex subagents schema.
// .codex/ is Codex CLI's native lookup root; set agents-dir to
// .agents/agents for the community shared subagent layout.
//
// Skills emit as a folder per skill under .agents/skills/<name>/ (override
// via outputs.codex.skills-dir), the path Codex CLI scans from the cwd up
// to the repo root. Each folder contains a SKILL.md with `name` +
// `description` frontmatter plus the skill body. When the spec provides
// `x-codex.interface`, `x-codex.policy`, or `x-codex.dependencies`, an
// additional `agents/openai.yaml` is written alongside SKILL.md for UI
// customization and policy declarations. Amp reads the same layout at the
// same path; identical bytes dedupe, so co-enabling both is safe.
//
// Codex settings and MCP servers live in `.codex/config.toml`. The last
// portable Settings model fills `model` unless outputs.codex.config.model
// sets a target-specific value; an imported overlay still has final
// precedence for backward compatibility. MCP servers use one
// `[mcp_servers.<name>]` table each). A name is quoted (`emit.TOMLKey`)
// when it carries a character a bare TOML key rejects; Codex CLI
// 0.152.0 widened the accepted server-name charset to include `:`,
// `@`, `/`, and `.` for package-style names such as
// `npm:@modelcontextprotocol/server-sequential.thinking`
// (openai/codex#41700), and an unquoted header for one of those names
// is invalid TOML that aborts the whole file's parse (#706). Lifecycle
// hooks (SessionStart, Stop, UserPromptSubmit, PreToolUse, PostToolUse,
// pre/post compact) emit to `.codex/hooks.json`. Override the hooks
// path via `outputs.codex.hooks-file`.
//
// An MCP spec's `disabled: true` maps to Codex's own `enabled = false`
// key (`learn.chatgpt.com/docs/config-file/config-reference` documents
// `mcp_servers.<id>.enabled: boolean`, not `disabled`), the one target
// where this field genuinely works. Stdio servers also accept `cwd`
// (working directory, part of the cross-tool MCP spec); http servers
// accept `auth` (`oauth` | `chatgpt`), `http_headers_helper`
// ("Supported only for locally connected HTTP MCP servers") and its
// `http_headers_helper_env_vars` list (read by Codex only in a user or
// administrator entry; the empty list is kept), read
// verbatim from the spec's top-level fields the same way
// `bearer_token_env_var` already is. `enabled_tools` and
// `disabled_tools` carry no transport restriction and pass through on
// any server (#661). A `tools` map emits the vendor's per-tool
// sub-tables, `[mcp_servers.<name>.tools.<tool>]`, whose keys pass
// through verbatim rather than being mapped one by one: the table is
// vendor-owned and gains entries without warning, and nothing in the
// spec vocabulary corresponds to `output_token_limit` or the per-tool
// approval override it documents today (#678). Codex-specific
// `env_vars` and `env_http_headers` retain the vendor's mixed-array
// and environment-backed header shapes. `required`, `startup_timeout_sec`,
// `tool_timeout_sec`, `default_tools_approval_mode`, and
// `environment_id` carry no transport restriction and pass
// through on any server; `scopes`, `oauth_resource`, and an
// `[mcp_servers.<name>.oauth]` sub-table (`client_id`, `callback_url`,
// `callback_port`) authenticate to an MCP HTTP server, so they land
// alongside `auth` on the http/sse branch only (#693).
//
// Hook entries accept an optional `additionalContextLimit` (token
// threshold for how much hook output reaches the model), propagated
// into `.codex/hooks.json` the same way `commandWindows` already is.
// An explicit zero is preserved because Codex gives it distinct behavior.
// `async` (run the command hook in the background instead of blocking
// the session on it) propagates the same way; `import codex` reads it
// back from `.codex/hooks.json`, a hand-authored nested
// `[[hooks.<event>.hooks]]` TOML array (the vendor's own documented
// inline shape), or the flat `[[hooks.<event>]]` form this tool
// accepted before the nested shape was added (#669).
//
// A hook can also call an already-connected MCP server's tool instead
// of running a shell command: `type: mcp_tool` with `server`, `tool`,
// and an optional `input` argument-template object emits as
// `{type, server, tool, input, timeout, statusMessage}` in
// `.codex/hooks.json`, the same file command hooks use (#693).
package codex

import (
	"fmt"
	"path/filepath"
	"slices"

	"github.com/BurntSushi/toml"

	"github.com/chemaclass/agnostic-ai/internal/adapters/internal/emit"
	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/spec"
)

const (
	target            = "codex"
	defaultAgentsDir  = ".codex/agents"
	defaultSkillsDir  = emit.CodexSkillsRoot
	defaultConfigFile = ".codex/config.toml"
	// legacyAgentsDir is the pre-v0.26 agents default under `.agents/`.
	// legacySkillsDir is the v0.26..v0.42 skills default: Codex CLI
	// only scans `.agents/skills`, so `.codex/skills` was a dead path.
	// legacyCommandsDir is the pre-v0.43 prompts default: Codex reads
	// custom prompts only from `~/.codex/prompts` and deprecates them
	// in favor of skills, so the project-level copy was never loaded.
	// Sync sweeps each legacy tree after emitting to the current
	// default so user projects do not carry stale agnostic-ai-managed
	// copies at two paths. The sweep only fires when the active path
	// differs (i.e. the user did not opt into that path explicitly via
	// the matching `outputs.codex.*` key).
	legacyAgentsDir   = ".agents/agents"
	legacySkillsDir   = ".codex/skills"
	legacyCommandsDir = ".codex/prompts"
)

var (
	// configOverlayPath is the project-relative path to the captured
	// non-hooks/non-mcp portion of `.codex/config.toml`. `agnostic-ai
	// import codex` writes this file; the emitter prepends it before
	// the spec-derived hooks + MCP sections so a re-sync from a fresh
	// checkout still carries the user's first-class Codex keys (model,
	// sandbox, history, ...). Keys Codex ignores in a project config
	// stay in the overlay but not in the output.
	configOverlayPath = emit.Overlay(target, "codex.config.toml")
	helperOverlays    = emit.NewHelperOverlays(target)
)

var caps = emit.Capabilities{
	ClaudeSyntax: emit.ClaudeSyntaxSupport{
		Commands: []spec.ClaudeSyntax{spec.ClaudeArguments, spec.ClaudePositional},
	},
	// Codex documents a skill sigil. It names no agent in a prompt, only spawn phrasing.
	// https://learn.chatgpt.com/docs/agent-configuration/subagents.md
	// https://learn.chatgpt.com/docs/build-skills.md#how-chatgpt-and-codex-use-skills
	ReferenceForms: map[string]string{emit.RefSkill: "$%s"},
	Target:         target,
	// Codex consumes agents, rules, skills, MCP servers via
	// .codex/config.toml, and lifecycle hooks via .codex/hooks.json.
	// Commands stay declared-supported but emit only behind
	// outputs.codex.commands-dir: Codex loads custom prompts from
	// ~/.codex/prompts only and deprecates them in favor of skills, so
	// a project-level prompts tree would never be read.
	// Reviews land as a `## Code Review Rules` section in the root and
	// scoped AGENTS.md, which sync writes for every reader of that file.
	// Environments land in .codex/environments/environment.toml.
	Supports: []spec.Kind{spec.KindAgent, spec.KindRule, spec.KindSkill, spec.KindHook, spec.KindMCP, spec.KindCommand, spec.KindSettings, spec.KindReview, spec.KindEnvironment},
	// effort: effort.go notes the integer budgets it cannot write.
	AgentFields:         []string{"effort"},
	AgentReadonly:       true,
	SettingsFields:      []string{"effort"},
	ForeignClaudeModels: emit.ClaudeModelNames,
	Scope:               emit.ScopeCapabilities{Document: "AGENTS.md"},
}

// Adapter emits Codex configs.
type Adapter struct{}

// New returns a Codex adapter.
func New() *Adapter { return &Adapter{} }

// Name returns the target identifier.
func (Adapter) Name() string { return target }

func (Adapter) DefaultEntryPointPath() string { return "AGENTS.md" }

func (Adapter) Capabilities() []spec.Kind { return caps.Supports }

func (Adapter) ClaudeSyntaxSupport() emit.ClaudeSyntaxSupport { return caps.ClaudeSyntax }

var specVariablePaths = emit.VariablePaths{
	SkillsDir: defaultSkillsDir,
	AgentsDir: defaultAgentsDir,
	MCPFile:   defaultConfigFile,
}

func (Adapter) MCPTransports() emit.MCPTransports {
	return emit.MCPTransports{NoWebSocket: true, OffSwitchOnly: true}
}

func (Adapter) SpecVariablePaths() *emit.VariablePaths { return &specVariablePaths }

func (Adapter) WritesRulesFile() bool { return true }

func (Adapter) InlinesRulesIntoEntryPoint() bool { return true }

func (Adapter) ScopeCapabilities() emit.ScopeCapabilities { return caps.Scope }

func (Adapter) ReferenceForms() map[string]string { return caps.ReferenceForms }

func (Adapter) RendersSpecFile(e spec.Entry, cfg *config.Config, _ string) bool {
	switch e.Kind {
	case spec.KindCommand:
		return emit.OutputCommandsDir(cfg, target, "") != ""
	case spec.KindSkill:
		return codexEmitsSkills(cfg)
	case spec.KindSettings:
		settings := emit.WithoutForeignClaudeModels(caps, spec.Bundle{Settings: []spec.Entry{e}}).Settings
		protected, _ := spec.ProtectedPaths(settings)
		if renderConfigTOML(settings, nil, nil, nil, "", nil, emit.DiscardNotes) != "" || len(protected) > 0 {
			return true
		}
		if cfg.Outputs[target].ExecPoliciesFromPermissions && nativeExecPoliciesSource(cfg) == "" {
			for _, list := range []string{"allow", "ask", "deny"} {
				for _, rule := range specPermissions(e, list) {
					if _, ok := bashPermissionPrefix(rule); isBashRule(rule) && ok {
						return true
					}
				}
			}
		}
		return false
	default:
		return true
	}
}

// ForeignClaudeModels lists the Claude model names the agent `model` key cannot load.
func (Adapter) ForeignClaudeModels() []string { return caps.ForeignClaudeModels }

func modelCoverage(cfg *config.Config, overlayKeys map[string]bool) emit.Capabilities {
	coverage := caps
	codexCfg := cfg.Outputs[target].Config
	coverage.SettingsModelOverridden = codexCfg != nil && codexCfg.Model != "" || overlayKeys["model"]
	return coverage
}

// Emit writes one TOML per agent, one folder per skill,
// .codex/config.toml (MCP), .codex/hooks.json (hooks), and—when opted
// in via outputs.codex.rules-file—a legacy concatenated rules document.
// Commands emit only when outputs.codex.commands-dir is set (Codex
// deprecated custom prompts and never reads a project-level tree). The
// project-root AGENTS.md is written by `sync`, not here.
func (Adapter) Emit(sess *emit.Session, b spec.Bundle, cfg *config.Config, dryRun bool) error {
	overlay, overlayKeys, err := loadConfigOverlay(sess)
	if err != nil {
		return err
	}
	coverage := modelCoverage(cfg, overlayKeys)
	if err := emit.ReportUnsupported(coverage, b, cfg.OnUnsupported, sess); err != nil {
		return err
	}
	b = emit.WithoutForeignClaudeModels(coverage, b)
	policies, translatingPermissions, err := resolveExecPoliciesWithSession(sess, b.Settings, cfg, sess.Notes())
	if err != nil {
		return err
	}
	protected, err := spec.ProtectedPaths(b.Settings)
	if err != nil {
		return err
	}

	agentsDir := emit.OutputAgentsDir(cfg, target, defaultAgentsDir)
	skillsDir := emit.OutputSkillsDir(cfg, target, defaultSkillsDir)

	if err := (Adapter{}).EmitAgents(sess, b.Agents, agentsDir, dryRun); err != nil {
		return err
	}
	switch {
	case translatingPermissions:
		sess.Notes().FieldNoOp(target, spec.KindSettings, "permissions",
			specsWithOtherToolPermissions(b.Settings), otherToolPermissionsReason)
	case len(policies) == 0:
		sess.Notes().FieldNoOp(target, spec.KindSettings, "permissions",
			emit.SpecsWithPermissions(b.Settings), permissionsUseExecPoliciesReason)
	}
	sess.Notes().FieldNoOp(target, spec.KindSettings, emit.XPrefix+target,
		specsWithCustomSettings(b.Settings), customSettingsNoRouteReason)

	if codexEmitsSkills(cfg) {
		for _, s := range b.Skills {
			dir, err := emit.ScopedSkillsDir(s.Scope, skillsDir)
			if err != nil {
				return err
			}
			if err := emitSkill(sess, s, dir, dryRun); err != nil {
				return err
			}
		}
	}

	commandsDir := emit.OutputCommandsDir(cfg, target, "")
	if commandsDir != "" {
		for _, c := range b.Commands {
			path := filepath.Join(commandsDir, c.Name+".md")
			rmeta, rkeys := sess.Notes().ResolveMetaOrdered(c.Meta, c.MetaKeys, target)
			body := emit.FrontmatterStyled(rmeta, rkeys, c.MetaStyles) + "\n" + c.Body
			if err := sess.WriteEntryFile(path, emit.WithHeader(body, emit.FormatMarkdown), dryRun, c); err != nil {
				return err
			}
		}
	} else {
		sess.Notes().CoverageGap(target, spec.KindCommand, len(b.Commands),
			"Codex loads custom prompts from ~/.codex/prompts only and deprecates them for skills")
	}

	if emit.LegacyRulesFileOwnsEntryPoint(cfg, target) {
		sess.Notes().CoverageGap(target, spec.KindReview, unscopedReviews(b.Reviews),
			"the root AGENTS.md, which sync does not write while outputs.codex.rules-file names it")
	}
	if err := sess.EmitLegacyRulesFile(b, cfg, target, emit.MergedOpts{Title: "AGENTS.md"}, dryRun); err != nil {
		return err
	}

	if err := emitConfigTOML(sess, b, cfg, overlay, overlayKeys, dryRun); err != nil {
		return err
	}
	if err := emitEnvironment(sess, b.Environments, cfg, dryRun); err != nil {
		return err
	}
	if err := sweepLegacyTrees(sess, agentsDir, skillsDir, commandsDir, dryRun); err != nil {
		return err
	}
	hooks := b.HooksFor(target)
	if err := noteEditHookPayload(sess, hooks, cfg.OnUnsupported); err != nil {
		return err
	}
	emitted := hooks
	if len(protected) > 0 {
		emitted = append(slices.Clone(hooks), protectHookWithSession(sess))
	}
	if err := emitHooksJSON(sess, emitted, cfg, dryRun); err != nil {
		return err
	}
	if err := emitProtectScript(sess, protected, dryRun); err != nil {
		return err
	}
	if err := emitExecPolicies(sess, cfg, policies, dryRun); err != nil {
		return err
	}
	if err := sess.MaterializeHookScripts(hooks, target, dryRun); err != nil {
		return err
	}
	return sess.RestoreHelperFiles(helperOverlays, dryRun)
}

// sweepLegacyTrees removes agnostic-ai-managed leftovers from prior
// codex default layouts when the user is now emitting to the current
// defaults (or any other path that differs from the legacy ones):
// pre-v0.26 agents under `.agents/agents`, v0.26..v0.42 skills under
// `.codex/skills` (a path Codex CLI never scans), and pre-v0.43
// prompts under `.codex/prompts` (Codex reads prompts from
// `~/.codex/prompts` only). Files without the agnostic-ai header are
// left untouched so hand-authored content survives the sweep. Each
// sweep is skipped when the active path matches the legacy one, since
// that means the user explicitly opted into that layout.
func sweepLegacyTrees(sess *emit.Session, agentsDir, skillsDir, commandsDir string, dryRun bool) error {
	if agentsDir != legacyAgentsDir {
		// Scoped to .toml: antigravity's vendor-documented subagent path
		// is this same directory, and its `<name>.md` files carry the
		// same provenance header a whole-tree sweep deletes on (#638).
		// Codex agents are TOML at both the native and the legacy path,
		// so nothing codex-managed escapes this filter.
		if err := sess.RemoveGeneratedTreeExt(legacyAgentsDir, ".toml", dryRun); err != nil {
			return err
		}
	}
	if skillsDir != legacySkillsDir {
		if err := sess.RemoveGeneratedTree(legacySkillsDir, dryRun); err != nil {
			return err
		}
	}
	if commandsDir != legacyCommandsDir {
		if err := sess.RemoveGeneratedTree(legacyCommandsDir, dryRun); err != nil {
			return err
		}
	}
	// Keep the shared `.agents/` parent even when the legacy agents tree
	// was its last child. Other adapters write `.agents/rules`, skills,
	// and commands concurrently, so removing the parent races with their
	// directory creation. RemoveGeneratedTree already removes the
	// target-owned `.agents/agents` subtree completely.
	return nil
}

// codexEmitsSkills reports whether the codex adapter should write the
// per-skill tree on this sync. Defaults to true so codex picks up the
// emitted skills at its native `.agents/skills/<name>/` lookup path.
//
// Amp emits the same SKILL.md layout to the same default path. Both
// renderers produce identical bytes for a spec without per-target
// overrides, so the double write dedupes; a spec with divergent
// `x-codex`/`x-amp` overrides surfaces through the collision check.
// Users who explicitly want to skip codex skill emission opt out with
// `outputs.codex.shared-subagents: false`.
func codexEmitsSkills(cfg *config.Config) bool {
	if cfg == nil {
		return true
	}
	if o, ok := cfg.Outputs[target]; ok && o.SharedSubagents != nil {
		return *o.SharedSubagents
	}
	return true
}

// emitConfigTOML writes `.codex/config.toml` with the captured overlay,
// first-class config, and MCP servers when any content exists.
// The project-tier config.toml is agnostic-ai-managed: overwrite on each
// sync. The overlay (`.agnostic-ai/overlays/codex.config.toml`) carries
// every user-authored key outside hooks/mcp_servers so a wipe of
// `.codex/` between import and sync does not destroy them.
func emitConfigTOML(sess *emit.Session, b spec.Bundle, cfg *config.Config, overlay string, overlayKeys map[string]bool, dryRun bool) error {
	var codexCfg *config.CodexConfig
	if o, ok := cfg.Outputs[target]; ok {
		codexCfg = o.Config
	}
	noteIgnoredConfigFields(codexCfg, sess.Notes())
	path := emit.OutputMCPFile(cfg, target, defaultConfigFile)
	if preserved, err := sess.PreserveHandoffConfig(cfg, path, configTOMLKinds, target, handoffGrantFormat); preserved || err != nil {
		return err
	}
	roots, err := memoryWritableRoots(sess, cfg, path, dryRun)
	if err != nil {
		return err
	}
	handoff, err := sess.HandoffAccessRoot(cfg, path, configTOMLKinds, target, "sandbox_workspace_write.writable_roots", handoffGrantFormat, dryRun)
	if err != nil {
		return err
	}
	grants := slices.Clone(roots)
	if handoff != "" && !slices.Contains(grants, handoff) {
		grants = append(grants, handoff)
	}
	if overlayKeys["sandbox_workspace_write"] {
		// TOML allows one table, so the overlay's roots and sync's share it.
		roots = nil
		noteOverlayGrants(overlay, grants, sess.Notes())
		if merged, ok := addWritableRoots(overlay, grants); ok {
			overlay = merged
		} else {
			for _, dir := range grants {
				sess.Notes().Project(fmt.Sprintf("codex: %s keeps its sandbox table; add %q to sandbox_workspace_write.writable_roots in that overlay to let Codex save there", configOverlayPath, filepath.ToSlash(dir)))
			}
		}
	} else {
		roots = grants
	}
	body := renderConfigTOML(b.Settings, b.MCPs, codexCfg, roots, overlay, overlayKeys, sess.Notes())
	if body == "" || sess.IsUnmanaged(path) {
		if err := notePreservedMemoryRoot(sess, cfg, path, sess.Notes()); err != nil {
			return err
		}
	}
	if body == "" {
		// Nothing to render this sync: a prior sync may have left a stale
		// agnostic-ai-managed config.toml on disk (e.g. the user removed
		// the last MCP/hook/overlay). Clean it up so target files never
		// drift from the source specs.
		return sess.RemoveGenerated(path, dryRun)
	}
	return sess.WriteFile(path, body, dryRun)
}

// loadConfigOverlay returns the overlay body and the set of top-level
// keys it defines, without the keys Codex ignores in a project config.
// Returns ("", nil, nil) when the overlay is absent. Dry-run reads it
// too, so previews and notes match a real sync.
func loadConfigOverlay(sess *emit.Session) (string, map[string]bool, error) {
	notes := sess.Notes()
	data, err := sess.ReadOverlay(configOverlayPath)
	if emit.IsAbsent(err) {
		return "", nil, nil
	}
	if err != nil {
		return "", nil, err
	}
	doc := map[string]any{}
	if _, err := toml.Decode(string(data), &doc); err != nil {
		return "", nil, fmt.Errorf("parse %s: %w", configOverlayPath, err)
	}
	body, dropped, err := dropIgnoredOverlayKeys(string(data), doc, notes)
	if err != nil {
		return "", nil, fmt.Errorf("filter %s: %w", configOverlayPath, err)
	}
	keys := make(map[string]bool, len(doc))
	for k := range doc {
		if !slices.Contains(dropped, k) {
			keys[k] = true
		}
	}
	return body, keys, nil
}

func unscopedReviews(reviews []spec.Entry) int {
	n := 0
	for _, r := range reviews {
		if r.EffectiveScope() == "" {
			n++
		}
	}
	return n
}

// AgentCoverage names the agent fields this target writes.
func (Adapter) AgentCoverage() emit.Capabilities { return caps }
