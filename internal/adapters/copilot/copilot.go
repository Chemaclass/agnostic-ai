// Package copilot emits GitHub Copilot custom instructions.
//
// Rules with `globs` (or a source-layout scope) emit as per-file
// `.github/instructions/<name>.instructions.md` with an `applyTo:`
// frontmatter, matching Copilot's native path-scoped instructions
// format.
//
// The `.github/copilot-instructions.md` entry-point is written
// centrally by `sync` with the AGNOSTIC_AI.md body every other
// target's entry-point file shares. When
// `outputs.copilot.rules-file` is set, this adapter instead writes the
// legacy concatenated always-on-rules layout at that path so users on
// older workflows keep their behavior.
//
// Agents emit natively as custom-agent profiles at
// `.github/agents/<name>.agent.md` and skills as one folder per skill
// at `.github/skills/<name>/SKILL.md` with bundled assets, the two
// surfaces Copilot discovers directly.
//
// Portable Settings model values merge into
// `.github/copilot/settings.json`, Copilot CLI's trusted-repository config,
// alongside `disabledMcpServers` (see below). Unrelated repository
// settings remain untouched.
//
// MCP servers emit twice, because Copilot has two readers that
// disagree on the file. `.vscode/mcp.json` is VS Code's, and VS Code
// forwards its non-interactive servers to Copilot harness sessions.
// `.github/mcp.json` is Copilot CLI's, listed on its project-level
// discovery table as "Shared configuration that is committed to the
// repository"; the same page says "The `.vscode/mcp.json` file for VS
// Code is not read by Copilot CLI." Until #646 only the VS Code file
// was written by default, so a Copilot CLI user with no VS Code in the
// loop got no MCP server at all. Override either path with
// outputs.copilot.mcp-file / outputs.copilot.cli-mcp-file.
// VS Code's servers map merges into its file, preserving user-owned
// inputs and sandbox settings. The CLI file and root mirror retain
// full-file ownership.
//
// The table's other project-level entry is a `.mcp.json` anywhere from
// the working directory up to the repository root. That one stays
// opt-in behind outputs.copilot.root-mcp-file, since the project root
// is shared ground with Claude Code and Qoder rather than Copilot's own
// directory.
//
// An MCP spec's `disabled: true` has no equivalent in either MCP file:
// VS Code's own docs state the enable/disable state "is stored
// separately from the server configuration in mcp.json, so it does not
// affect shared configuration files" (code.visualstudio.com/docs/agent-customization/mcp-servers).
// The emitter drops the field there rather than write one Copilot
// ignores, and buffers a coverage note so the drop is loud.
//
// Copilot CLI does have a file-based route, in a file this adapter
// already merges into. The repository-settings table on
// docs.github.com/en/copilot/reference/copilot-cli-reference/cli-config-dir-reference
// rows "`disabledMcpServers` | `string[]` | Union—repository can add
// entries, never remove | MCP servers configured but not started",
// under "Only the keys listed in the following table are supported at
// the repository level." Every MCP spec marked `disabled: true` has
// its name written there, sorted. Until #888 a user who wrote
// `disabled: true` got the server started anyway under Copilot CLI,
// and the coverage note told them no file-based route existed. The
// note now covers the VS Code half only, which stays correct.
//
// The two Copilot CLI MCP files also carry a per-server `tools`
// allowlist: "Enter `*` to include all tools, or provide a
// comma-separated list of tool names"
// (docs.github.com/en/copilot/how-tos/copilot-cli/customize-copilot/add-mcp-servers),
// whose own configuration-file example has `"tools": ["*"]` on both a
// local and an http server. It stays off `.vscode/mcp.json`, whose
// reference documents no such key, and off every other target sharing
// the builder: codex has a `tools` key too, and it is a map of
// per-tool sub-tables, a different shape entirely (#888).
//
// `.vscode/mcp.json` also carries fields the plain mcpServers map
// does not: `cwd`, `envFile`, `sandboxEnabled`, and `sandbox` on a stdio
// server, `dev.watch` on every server, `dev.debug` on stdio, and `oauth`
// on HTTP/SSE (code.visualstudio.com/docs/agents/reference/mcp-configuration,
// #692, #2212). `.github/mcp.json` and the root mirror stay on the plain
// schema, since Copilot CLI's own docs never name any of them. The CLI
// files do carry the CLI's own per-server client settings (`timeout`,
// `deferTools`, `filterMapping`, `oidc`, OAuth keys on remote servers,
// `disableToolCache` on local ones), read from the top level or
// `x-copilot` (#3442).
//
// Hooks emit to `.github/hooks/agnostic-ai.json`, one of possibly
// several `*.json` files Copilot loads from that directory and merges:
// "Repository-level hook files — .github/hooks/*.json in the
// repository root", read by both Copilot CLI and Copilot cloud agent
// (docs.github.com/en/copilot/reference/hooks-reference, "Hooks
// locations"). The wrapper is `{"version": 1, "hooks": {...}}` with
// an integer version — confirmed from the vendor's own example,
// `{ "version": 1, "hooks": { ... } }`, not the quoted string `"v1"`
// Kiro's own wrapper needed a fix for (#626) — and each hook entry is
// a flat object carrying `matcher` directly, not Claude's nested
// `{matcher, hooks: [...]}` Group. `event:` passes through verbatim,
// same as every other hook emitter in this repo: both the PascalCase
// vocabulary Claude Code, Codex, OpenHands, Windsurf, and Qoder share
// (`PreToolUse`) and Copilot's own camelCase form (`preToolUse`) are
// independently valid, vendor-documented event-name spellings for
// this same file, selecting between "VS Code compatible" and
// "camelCase" hook payload formats respectively. The PascalCase form
// also carries Claude's own matcher semantics and tool names, so a
// spec written for Claude Code reaches Copilot unchanged. The
// camelCase form tests the matcher as a full-match regex: on
// preToolUse, postToolUse, and permissionRequest against Copilot's own
// lowercase tool names, on subagentStart against the agent name, on
// notification against notification_type, and on preCompact against
// the trigger. A Claude tool name there, a matcher on any other event,
// and an invalid regex each earn a coverage note (see hooks.go). The vendor's own table lists 14 events today, one more
// than the 13 #629 recorded, so both counts are named here rather than
// only the newer one.
//
// Two of those 14 rows are camelCase-only, and the both-casings rule
// does not reach them: `userPromptTransformed` and `subagentStart` ("A
// subagent is spawned (before it runs)."). Neither has a PascalCase
// pairing anywhere on the page, so a spec spelling either one in
// PascalCase (`SubagentStart` is legal on claude and codex) emits a key
// Copilot parses and never fires. `HookEvents` excludes that spelling
// from validation for Copilot.
//
// A command hook also carries `cwd` and `env`, Copilot's own two
// command-hook fields ("Working directory for the command", and
// "Environment variables to set (supports variable expansion)"). Both
// are copilot-scoped: Claude Code's command-hook field table has
// neither. Read from the spec's top level or from `x-copilot` (#888).
//
// A hook spec that sets `args` emits `exec` plus `args` in place of
// `command`, Copilot's own shell-free form, which is not Claude Code's
// shape (see hookEntry in hooks.go). It carries a surface tradeoff the
// vendor states on the same page, so it raises a coverage note (#755).
//
// The same page's "Hooks locations" section names a second file this
// repo already writes: "Cross-tool `.claude/settings.json` and
// `.claude/settings.local.json` files in the repository are also read."
// Sources are "loaded ... and combined", and "When the same event
// appears in multiple sources, all hook entries from all sources are
// run." claude and copilot are both in config.DefaultTargets(), so one
// hook spec targeting both runs twice under Copilot CLI out of the box.
// The vendor names no toggle for that read. This adapter writes both
// files anyway, since each target is asked for by name and declining
// one silently would be the bigger surprise; docs/site/content/docs/targets/_index.md
// carries the warning instead (#755).
package copilot

import (
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"go.yaml.in/yaml/v3"

	"github.com/chemaclass/agnostic-ai/internal/adapters/internal/emit"
	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/spec"
)

var hookPaths = emit.DeclareHookPaths(target, emit.HookPaths{ScriptsDir: ".github/hooks/scripts"})

func (Adapter) HookPaths() emit.HookPaths { return hookPaths }

const (
	target                 = "copilot"
	defaultInstructionsDir = ".github/instructions"
	defaultAgentsDir       = ".github/agents"
	defaultSkillsDir       = ".github/skills"
	defaultMCPFile         = ".vscode/mcp.json"
	defaultCLIMCPFile      = ".github/mcp.json"
	defaultSettingsFile    = ".github/copilot/settings.json"
	instructionFileSuffix  = ".instructions.md"
	agentFileSuffix        = ".agent.md"
	catchAllApplyTo        = "**"
)

var caps = emit.Capabilities{
	// These forms apply to Copilot CLI; the cloud agent documents neither.
	// https://docs.github.com/en/copilot/how-tos/copilot-cli/customize-copilot/create-custom-agents-for-cli
	// https://docs.github.com/en/copilot/how-tos/copilot-cli/customize-copilot/add-skills
	ReferenceForms: map[string]string{emit.RefAgent: "the %s agent", emit.RefSkill: "the /%s skill"},
	Target:         target,
	Supports:       []spec.Kind{spec.KindAgent, spec.KindSkill, spec.KindRule, spec.KindMCP, spec.KindHook, spec.KindSettings, spec.KindEnvironment},
	// effort: agent.go notes the unmapped field and native alternatives.
	AgentFields:    []string{"effort"},
	SettingsFields: []string{"effort"},
	SkillFields:    emit.SkillFieldCoverage{Markdown: skillMarkdown, AllowedTools: (Adapter{}).SkillAllowedTools},
	AgentFieldReasons: map[string]string{
		"mcpServers": "sync writes no inline agent server here; set x-copilot.mcp-servers",
		"hooks":      "sync writes no agent hooks here; set x-copilot.hooks, which Copilot CLI reads",
	},
	Scope: emit.ScopeCapabilities{ReadsAgentsMD: true, Filters: true},
}

// Adapter emits GitHub Copilot configs.
type Adapter struct{}

// New returns a Copilot adapter.
func New() *Adapter { return &Adapter{} }

// Name returns the target identifier.
func (Adapter) Name() string { return target }

func (Adapter) DefaultEntryPointPath() string { return emit.CopilotInstructionsFile }

// ProtectedPaths explains why protected paths stay advisory: Copilot's
// permission rules live only in device-level MDM settings.
func (Adapter) ProtectedPaths() (enforcement, reason string) {
	return "", "Copilot takes deny and ask rules only from device-level MDM settings, so protected paths are advisory; state them in a rule"
}

func (Adapter) Capabilities() []spec.Kind { return caps.Supports }

var specVariablePaths = emit.VariablePaths{
	SkillsDir:               defaultSkillsDir,
	AgentsDir:               defaultAgentsDir,
	RulesDir:                defaultInstructionsDir,
	MCPFile:                 defaultMCPFile,
	RulesUseInstructionsDir: true,
}

func (Adapter) SpecVariablePaths() *emit.VariablePaths { return &specVariablePaths }

func (Adapter) WritesRulesFile() bool { return true }

func (Adapter) ScopeCapabilities() emit.ScopeCapabilities { return caps.Scope }

func (Adapter) ReferenceForms() map[string]string { return caps.ReferenceForms }

func (Adapter) RendersSpecFile(e spec.Entry, _ *config.Config, _ string) bool {
	settings := []spec.Entry{e}
	return e.Kind != spec.KindSettings || emit.DiscardNotes.SettingsModel(settings, target) != "" ||
		emit.DiscardNotes.SettingsEffortLevel(settings, target, settingsEffortLevels) != "" || len(emit.SettingsCustomKeys(settings, target)) > 0
}

// Emit writes per-rule instructions, one native agent profile per
// agent, one native skill folder per skill, the optional legacy
// concatenated always-on rules file (only when
// `outputs.copilot.rules-file` is set), `.github/hooks/agnostic-ai.json`
// when hook entries exist, and `.vscode/mcp.json` when MCP entries
// exist. When `outputs.copilot.chatmodes-dir` is set, also writes one
// Copilot Custom Chat Mode per agent at that directory. The
// `.github/copilot-instructions.md` entry-point is written by `sync`,
// not here.
func (Adapter) Emit(sess *emit.Session, b spec.Bundle, cfg *config.Config, dryRun bool) error {
	skillsDir := emit.OutputSkillsDir(cfg, target, defaultSkillsDir)
	coverage := caps
	if sess.SkillsDirWrittenByOthers(skillsDir, target) {
		coverage.SkillFields = emit.SkillFieldCoverage{Markdown: sharedSkillMarkdown}
	}
	if err := emit.ReportUnsupported(coverage, b, cfg.OnUnsupported, sess); err != nil {
		return err
	}
	if err := emitSetupSteps(sess, b.Environments, cfg, dryRun); err != nil {
		return err
	}
	if err := emitInstructionFiles(sess, b, cfg, dryRun); err != nil {
		return err
	}
	if err := (Adapter{}).EmitAgents(sess, b.Agents, emit.OutputAgentsDir(cfg, target, defaultAgentsDir), dryRun); err != nil {
		return err
	}
	byDir := skillsByDir(sess, b.Skills, skillsDir, skillsDir == defaultSkillsDir)
	dirs := slices.Sorted(maps.Keys(byDir))
	for _, dir := range dirs {
		if err := writeSkillFolders(sess, byDir[dir], dir, dryRun); err != nil {
			return err
		}
	}
	if err := emitChatmodes(sess, b, cfg, dryRun); err != nil {
		return err
	}
	if err := emitLegacyRulesFile(sess, b, cfg, dryRun); err != nil {
		return err
	}
	if err := emitHooks(sess, b.HooksFor(target), cfg, dryRun); err != nil {
		return err
	}
	if err := emitSettings(sess, b.Settings, b.MCPs, dryRun); err != nil {
		return err
	}
	if emit.SyncSetsVSCodeAgentsMd(cfg) {
		// copilot-instructions.md carries the AGENTS.md body, so VS Code
		// chat would load it twice.
		if err := sess.MergeJSONFile(emit.VSCodeSettingsFile, map[string]any{emit.VSCodeAgentsMdKey: false}, dryRun); err != nil {
			return err
		}
	}
	return emitMCP(sess, b, cfg, dryRun)
}

var copilotMCPEnums = map[string][]string{
	"deferTools":     {"auto", "never"},
	"filterMapping":  {"none", "markdown", "hidden_characters"},
	"oauthGrantType": {"authorization_code", "client_credentials"},
}

// emitMCP writes the two Copilot MCP files, plus the workspace-root
// copy when outputs.copilot.root-mcp-file is set. They carry the same
// servers under different wrappers, because they have different
// readers.
//
// `.vscode/mcp.json` is VS Code's own file and keeps `servers`.
// `.github/mcp.json` and the opt-in root `.mcp.json` are read by
// Copilot CLI, and that reader rejects the VS Code wrapper: "The
// `.vscode/mcp.json` file for VS Code is not read by Copilot CLI. It
// uses the unsupported top-level key `servers`."
// (docs.github.com/en/copilot/how-tos/copilot-cli/customize-copilot/add-mcp-servers).
// The same page accepts `mcpServers`, and its own migration recipe is a
// rename of that one key.
func emitMCP(sess *emit.Session, b spec.Bundle, cfg *config.Config, dryRun bool) error {
	mcps := sess.Notes().StripMCPDisabled(target, b.MCPs, mcpDisabledNoOpReason)
	editorFile := emit.OutputMCPFile(cfg, target, defaultMCPFile)
	editorForms := vscodeMCPEnvRefForms
	editorForms.File = editorFile
	editorMCPs := editorForms.RewriteMCPEnvRefs(target, emit.MCPLaunchView{}, mcps, sess.Notes())
	mcps = emit.DecodeMCPEscapes(target, mcps)
	servers := sess.Notes().BuildMCPServersMap(editorMCPs, emit.MCPSchemaVSCodeServers, emit.WithVSCodeMCPExtras())
	if len(servers) > 0 {
		if err := sess.MergeJSONFile(editorFile, map[string]any{"servers": emit.MergeJSONEntries(servers)}, dryRun); err != nil {
			return err
		}
	}
	// The `tools` allowlist rides the two Copilot CLI files only. VS
	// Code's own MCP reference documents no such per-server key, and
	// `.vscode/mcp.json` above is its file.
	if err := sess.WriteMCPFile(mcps, emit.MCPSchemaServersMap,
		emit.OutputCLIMCPFile(cfg, target, defaultCLIMCPFile), dryRun, emit.WithCopilotCLIMCPExtras(copilotMCPEnums)); err != nil {
		return err
	}
	root := emit.OutputRootMCPFile(cfg, target)
	if root == "" {
		return nil
	}
	return sess.WriteMCPFile(mcps, emit.MCPSchemaServersMap, root, dryRun, emit.WithCopilotCLIMCPExtras(copilotMCPEnums))
}

// mcpDisabledNoOpReason explains, in the flushed coverage note, why
// `disabled: true` on an MCP spec never reaches the emitted MCP files:
// no MCP schema here has a per-server disable key. It is narrower than
// it was: Copilot CLI does have a file-based route, the repository-level
// `disabledMcpServers` array in `.github/copilot/settings.json`, which
// this adapter now writes (see settings.go, #888). The note is about
// the VS Code side, whose reader has no equivalent key.
const mcpDisabledNoOpReason = "the .vscode/mcp.json reader has no per-server disable key; toggle the server in VS Code (Copilot CLI is covered by disabledMcpServers in .github/copilot/settings.json)"

// emitChatmodes writes one `.chatmode.md` per agent under the
// configured chat-modes directory. No-op when the dir is unset, so
// existing setups are unaffected.
func emitChatmodes(sess *emit.Session, b spec.Bundle, cfg *config.Config, dryRun bool) error {
	dir := emit.OutputChatmodesDir(cfg, target, "")
	if dir == "" {
		return nil
	}
	for _, a := range b.Agents {
		path := filepath.Join(dir, a.Name+".chatmode.md")
		body := emit.WithHeader(renderChatmode(a), emit.FormatMarkdown)
		if err := sess.WriteEntryFile(path, body, dryRun, a); err != nil {
			return err
		}
	}
	return nil
}

// renderChatmode renders a Copilot Custom Chat Mode file. Frontmatter
// is restricted to the keys Copilot reads (description, tools, model);
// extras would noisy-warn on activation.
func renderChatmode(e spec.Entry) string {
	m := emit.ResolveMeta(e.Meta, target)
	desc, _ := m["description"].(string)
	model, _ := m["model"].(string)
	tools, hasTools := profileTools(m["tools"])
	var b strings.Builder
	b.WriteString("---\n")
	if desc != "" {
		b.WriteString("description: " + emit.YAMLScalar(desc) + "\n")
	}
	if model != "" {
		b.WriteString("model: " + model + "\n")
	}
	if hasTools {
		b.WriteString("tools: [")
		for i, t := range tools {
			if i > 0 {
				b.WriteString(", ")
			}
			b.WriteString(t)
		}
		b.WriteString("]\n")
	}
	b.WriteString("---\n\n")
	b.WriteString(e.Body)
	return b.String()
}

// otherSkillsDirs are the other project skill directories Copilot reads
// ("create a `.github/skills`, `.claude/skills`, or `.agents/skills`
// directory in your repository").
var otherSkillsDirs = []string{".agents/skills", ".claude/skills"}

// skillsByDir groups skills by the directory sync writes them to. With
// the default directory, a skill that already lives in another directory
// Copilot reads, and not in the default one, is written where it lives:
// a copy in .github/skills would be a second folder for the same skill.
// A directory another enabled target writes is left to that target, so
// what is on disk there cannot change under a parallel sync.
func skillsByDir(sess *emit.Session, skills []spec.Entry, dir string, isDefault bool) map[string][]spec.Entry {
	out := map[string][]spec.Entry{}
	for _, s := range skills {
		to := dir
		if isDefault && s.EffectiveScope() == "" {
			to = existingSkillDir(sess, dir, s.Name)
		}
		out[to] = append(out[to], s)
	}
	return out
}

func existingSkillDir(sess *emit.Session, dir, name string) string {
	if _, err := os.Stat(filepath.Join(dir, name, "SKILL.md")); err == nil {
		return dir
	}
	for _, other := range otherSkillsDirs {
		if sess.SkillsDirWrittenByOthers(other, target) {
			continue
		}
		if _, err := os.Stat(filepath.Join(other, name, "SKILL.md")); err == nil {
			return other
		}
	}
	return dir
}

// emitInstructionFiles writes one `.instructions.md` per rule. Scoped
// rules carry their `applyTo` glob; always-on rules emit as catch-all
// (`applyTo: "**"`) instructions so they reach Copilot by default. The
// one exception: when the user opted into the legacy concatenated
// layout via `outputs.copilot.rules-file`, always-on rules go there
// instead and are skipped here to avoid duplication.
func emitInstructionFiles(sess *emit.Session, b spec.Bundle, cfg *config.Config, dryRun bool) error {
	dir := emit.OutputInstructionsDir(cfg, target, defaultInstructionsDir)
	legacyRulesFile := emit.OutputRulesFile(cfg, target, "") != ""

	for _, r := range b.Rules {
		if isAlwaysOn(r) && legacyRulesFile {
			continue
		}
		if err := writeInstruction(sess, dir, applyToFor(r), r, dryRun); err != nil {
			return err
		}
	}
	return nil
}

// writeInstruction writes one `<name>.instructions.md` into dir.
func writeInstruction(sess *emit.Session, dir, applyTo string, e spec.Entry, dryRun bool) error {
	path := filepath.Join(dir, e.Name+instructionFileSuffix)
	body := emit.WithHeader(renderInstruction(e, applyTo), emit.FormatMarkdown)
	return sess.WriteEntryFile(path, body, dryRun, e)
}

// emitLegacyRulesFile writes always-on rules to the
// outputs.copilot.rules-file path (when set). No-op when the user has
// not opted into the legacy concatenated layout; `sync` writes the
// canonical pointer body to `.github/copilot-instructions.md` instead.
// The project-local instructions follow when rulesFile is that entry
// point (see emit.AppendLegacyEntryPointLocal).
func emitLegacyRulesFile(sess *emit.Session, b spec.Bundle, cfg *config.Config, dryRun bool) error {
	rulesFile := emit.OutputRulesFile(cfg, target, "")
	if rulesFile == "" {
		return nil
	}
	alwaysOn := alwaysOnRules(b.Rules)
	var sb strings.Builder
	sb.WriteString("# GitHub Copilot Instructions\n\n")
	sb.WriteString("Generated by agnostic-ai.\n\n")
	if len(alwaysOn) > 0 {
		sb.WriteString("## Rules\n\n")
	}
	for _, r := range alwaysOn {
		emit.WriteSection(&sb, r.Name, r)
	}
	content, err := emit.AppendLegacyEntryPointLocal(cfg, target, sb.String())
	if err != nil {
		return err
	}
	// With no always-on rule, only a tiers or local block keeps the file: the
	// central writer skips an entry point this document owns.
	if len(alwaysOn) == 0 && content == sb.String() {
		return nil
	}
	return sess.WriteEntryFile(rulesFile, content, dryRun, alwaysOn...)
}

// AlwaysOnRule reports whether Copilot reads r on every request, in
// both the per-rule and the legacy rules-file layout.
func (Adapter) AlwaysOnRule(r spec.Entry) bool {
	return isAlwaysOn(r)
}

func alwaysOnRules(rules []spec.Entry) []spec.Entry {
	out := make([]spec.Entry, 0, len(rules))
	for _, r := range rules {
		if isAlwaysOn(r) {
			out = append(out, r)
		}
	}
	return out
}

// isAlwaysOn reports whether a rule belongs in the merged main file
// rather than as a scoped per-file instruction. An explicit
// `alwaysApply: true` wins; otherwise a rule is always-on only when it
// has neither `globs` nor a source-layout scope to target.
func isAlwaysOn(r spec.Entry) bool {
	m := emit.ResolveMeta(r.Meta, target)
	if v, ok := m["alwaysApply"].(bool); ok {
		if v {
			return true
		}
		// alwaysApply: false without globs is an on-demand instruction.
		if spec.JoinGlobs(m["globs"]) == "" && r.EffectiveScope() == "" {
			return false
		}
	}
	if g := spec.JoinGlobs(m["globs"]); g != "" {
		return false
	}
	return r.EffectiveScope() == ""
}

// applyToFor returns the `applyTo` glob for a per-file instruction.
// Explicit `globs` wins; otherwise the source-layout scope (e.g.
// `rules/backend/auth.md` -> "backend/**"); otherwise the catch-all.
// A rule with `alwaysApply: false` and neither gets "": VS Code then
// loads the file on demand, when its description matches the task.
func applyToFor(e spec.Entry) string {
	m := emit.ResolveMeta(e.Meta, target)
	if g := spec.JoinGlobs(m["globs"]); g != "" {
		return g
	}
	if s := e.EffectiveScope(); s != "" {
		return s + "/**"
	}
	if v, ok := m["alwaysApply"].(bool); ok && !v {
		return ""
	}
	return catchAllApplyTo
}

// renderInstruction renders a single `.instructions.md` body with
// `applyTo:` and `description:` frontmatter, then the spec body. VS Code
// reads the description to load the file on demand ("Include it for
// on-demand discovery", code.visualstudio.com/docs/copilot/customization/
// custom-instructions), which an italic line in the body cannot do.
func renderInstruction(e spec.Entry, applyTo string) string {
	front := map[string]any{}
	var keys []string
	if applyTo != "" {
		front["applyTo"] = applyTo
		keys = append(keys, "applyTo")
	}
	if d := e.Description(); d != "" {
		front["description"] = d
		keys = append(keys, "description")
	}
	// applyTo stays double-quoted (its glob can start with `*`, which a
	// plain scalar cannot). Forcing the source style keeps existing files
	// byte-identical while custom x-copilot keys append below it. See #367.
	styles := map[string]yaml.Style{"applyTo": yaml.DoubleQuotedStyle}
	// An `x-copilot.globs` already became applyTo; Copilot reads no `globs`.
	emit.MergeCustomTargetMeta(front, &keys, e.Meta, target, "applyTo", "globs")
	var b strings.Builder
	b.WriteString(emit.FrontmatterStyled(front, keys, styles))
	b.WriteString("\n")
	b.WriteString(e.Body)
	return b.String()
}

// UserMCPServers renders mcps as the `mcpServers` map of
// ~/.copilot/mcp-config.json, the shape the CLI's project file takes,
// `tools` allowlist included.
func (Adapter) UserMCPServers(mcps []spec.Entry, collectors ...*emit.Notes) map[string]any {
	notes := emit.FirstNotes(collectors)
	mcps = notes.DropMCPDisabled(target, emit.DecodeMCPEscapes(target, mcps), userMCPDisabledReason)
	servers := notes.BuildMCPServersMap(mcps, emit.MCPSchemaServersMap, emit.WithCopilotCLIMCPExtras(copilotMCPEnums))
	// The CLI reference marks `tools` required on every server, and "*"
	// is its documented default for all tools.
	for _, raw := range servers {
		if server, ok := raw.(map[string]any); ok && server["tools"] == nil {
			server["tools"] = []string{"*"}
		}
	}
	return servers
}

// userMCPDisabledReason explains a dropped `disabled: true` under sync
// --scope user: the user MCP file has no per-server disable key.
const userMCPDisabledReason = "a disabled server is left out of the user MCP file, which has no per-server disable key"

// AgentCoverage names the agent fields this target writes.
func (Adapter) AgentCoverage() emit.Capabilities { return caps }

// MCPEnvRefForms is the form of the Copilot CLI files and the user file.
// `.vscode/mcp.json` takes vscodeMCPEnvRefForms instead, which emitMCP
// applies to its own copy. The CLI page documents `${VAR:-default}` for
// `env` and only "variable expansion" for `headers`; the VS Code page
// documents defaults for both. Neither documents `url`.
// https://docs.github.com/en/copilot/reference/copilot-cli-reference/cli-command-reference
// https://code.visualstudio.com/docs/agents/reference/mcp-configuration
func (Adapter) MCPEnvRefForms() emit.MCPEnvRefForms {
	return emit.MCPEnvRefForms{
		Env:      spec.EnvRefDollar,
		Headers:  spec.EnvRefDollar,
		Args:     spec.EnvRefDollar,
		Defaults: true,
	}
}

// RewriteMCPReferences writes the CLI form and keeps each `$${NAME}`
// escaped, so emitMCP can still tell a literal from a reference when it
// writes `.vscode/mcp.json`. Every write site decodes the escapes.
func (a Adapter) RewriteMCPReferences(mcps []spec.Entry, collectors ...*emit.Notes) []spec.Entry {
	return a.MCPEnvRefForms().RewriteMCPEnvRefsKeepingEscapes(target, emit.MCPLaunchView{}, mcps, emit.FirstNotes(collectors))
}

// vscodeMCPEnvRefForms is the editor-managed form of `.vscode/mcp.json`:
// `${env:NAME}`, with no default.
var vscodeMCPEnvRefForms = emit.MCPEnvRefForms{
	Env:     spec.EnvRefDollarEnv,
	Headers: spec.EnvRefDollarEnv,
	Args:    spec.EnvRefDollarEnv,
}

// ReadVSCodeMCPEnvRefs turns the `${env:NAME}` references of a server
// read from `.vscode/mcp.json` into the spec's `${NAME}`.
func ReadVSCodeMCPEnvRefs(server map[string]any) {
	vscodeMCPEnvRefForms.EscapeMCPLiterals(server)
	vscodeMCPEnvRefForms.ReadMCPEnvRefs(server)
}
