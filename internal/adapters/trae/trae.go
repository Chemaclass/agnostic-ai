// Package trae emits .trae/rules/*.md, .trae/agents/<name>.md,
// .trae/skills/<name>/SKILL.md, .trae/commands/<name>.md,
// .trae/hooks.json, .trae/.ignore, and .trae/mcp.json for Trae,
// ByteDance's AI IDE.
//
// Trae reads project rules from `.trae/rules/*.md` as persistent
// behavioral constraints, and it also applies `.trae/rules/` folders
// found in subdirectories: "To configure rules for a specific module,
// you can directly place the rule files in that module's folder"
// (docs.trae.ai/ide/rules). This adapter emits both. A scoped rule
// routes to `<scope>/.trae/rules/<name>.md` through `ScopeAtRoot`
// below, which docs/site/content/docs/scoped-context.md already
// documents.
// `project_rules.md` is the older single-file location and is not
// emitted here. Every rule file carries `description` / `globs` /
// `alwaysApply` YAML frontmatter: docs.trae.ai/ide/rules documents all
// three but never states what activation mode a file with none of them
// gets (#607), so this adapter always emits them rather than leave the
// mode to guesswork. alwaysApply defaults to true, or false with globs; a true rule omits
// globs entirely; alwaysApply:false without an explicit globs falls
// back to the Claude spelling (`paths`, comma-joined). This is the same
// three-field matrix Cursor's `.mdc` files use off the same spec
// metadata (internal/adapters/cursor), ported here rather than shared,
// since the two targets emit different file shapes around it. Any
// `x-trae` custom key on a rule merges onto this same block, most
// notably `scene: git_message`, which docs.trae.ai/ide/rules documents
// as the field that marks a rule for AI-generated Git commit messages
// and states composes with the three fields above rather than
// replacing them (#635).
//
// Agents emit as native project subagents at `.trae/agents/<name>.md`:
// "Project subagents | ... | `{project_folder}/.trae/agents/{my_agent}.md`"
// (docs.trae.ai/ide/subagents). Frontmatter carries `name` and
// `description` (both required), plus optional `model`, `tools`,
// `disallowedTools`, and `mcpServers`; the body after the closing
// delimiter is the system prompt. This adapter previously flattened
// agents into `.trae/rules/agent-<name>.md`, which reached the rules
// loader instead of the subagent loader and dropped every field rule
// frontmatter has no key for (target-audit 2026-08-27, #638); a stale
// managed copy at the old name is swept for every current agent.
//
// Trae's tool vocabulary is Claude-style and covers agnostic-ai's set
// exactly (Bash, Edit, Glob, Grep, Read, Write, WebFetch, WebSearch,
// plus Skill, LSP, TodoWrite, and `mcp__<server>__<tool>`), so `tools`
// passes through with no translation table, comma-joined into the
// string spelling the vendor documents rather than a YAML list. `model`
// is the opposite case: Trae accepts "Only built-in models provided by
// TraeCode", a table of its own IDs (`gpt-5.4`, `minimax-m3`, ...) with
// zero overlap with a cross-target `model:` value, so a bare generic
// model never reaches the file. Name one for Trae with
// `model: {trae: <id>}` or `x-trae.model`, and the drop surfaces as a
// coverage note either way. `disallowedTools` and `mcpServers` have no
// generic spec field and reach the file through `x-trae`.
//
// Subagents sit behind a toggle: "Go to Settings > Beta > Subagents,
// ensure that the Enable Subagents Directory switch is toggled on."
// The page never states its default, so a project may need that switch
// before the emitted files load. The files are inert until then, which
// is why this ships anyway: the rule-form path it replaces was reaching
// the wrong loader in every case, toggle or not.
//
// Skills emit as one folder per skill under `.trae/skills/<name>/SKILL.md`
// (docs.trae.ai/ide/skills), frontmatter `name` + `description`; sibling
// assets (`examples/`, `templates/`, `resources/`) copy byte-for-byte
// alongside SKILL.md so a skill with bundled files keeps them instead of
// losing them to the flat rule-form Trae never loaded as a skill.
//
// Commands emit as one file per command under `.trae/commands/<name>.md`,
// `name` + `description` frontmatter and the body as the prompt. This
// shape is now vendor-confirmed rather than reverse-engineered:
// docs.trae.ai/ide/slash-commands tables the same two frontmatter
// fields, `Name` and `Description`, matching what this adapter already
// emitted from real `.trae/commands/*.md` files created through Trae's
// own chat flow (filtered from cross-tool-generated files sharing the
// same folder, identified by Claude Code's `argument-hint` /
// `$ARGUMENTS` convention, which never appears in a native Trae file).
// Only `name` and `description` are documented, so nothing else emits.
// Nesting under `.trae/commands/` is bounded at 3 levels, not merely
// organizational: the vendor's own example tree marks a file 3 levels
// deep as the "Deepest readable level" and a file 4 levels deep as
// "Exceeds limit" ("Support up to three levels of nested
// directories"), so a command placed deeper than that never loads.
// This adapter still writes every command flat rather than risk
// crossing that limit.
//
// MCP servers merge into `.trae/mcp.json` (override via
// outputs.trae.mcp-file) under a root `mcpServers` map, keyed by server
// name: docs.trae.ai/ide/add-mcp-servers documents "You can create an
// mcp.json file in the .trae/ directory under the project root and
// declare one or more MCP servers' configurations in it." Stdio carries
// `command` (required) plus optional `args` / `env`; HTTP carries `url`
// (required) plus optional `headers`. Neither transport carries a
// `type` discriminant: the vendor's own examples never key one in, and
// the doc tells stdio and HTTP apart purely by whether `command` or
// `url` is present, unlike claude, cursor, kilo, and qoder, whose
// schemas key an explicit `type` on every remote entry. `disabled` and
// `autoApprove` are equally undocumented (the vendor page covers only a
// project-level MCP toggle under Settings > MCP), so a spec's
// `disabled: true` is stripped with a coverage note rather than written
// dead; see mcp.go for the two vendor quirks (command must not contain
// spaces, and the timeout keys) this adapter deliberately leaves
// unhandled. `docs.trae.ai/ide/mcp`, the URL this repo pointed at
// before, 302s to a marketing page; add-mcp-servers is the live one.
//
// Hooks emit to `.trae/hooks.json` (override via
// outputs.trae.hooks-file): "Project Hook |
// `$PROJECT_FOLDER/.trae/hooks.json` | Applies only to the current
// project or workspace" (docs.trae.ai/ide/hook-configuration-reference,
// target-audit 2026-09-11). The file is an integer `version` envelope
// ("The default value is 1, and currently only 1 is supported") around
// a `hooks` map keyed by event, each event holding the same
// `{matcher, hooks: [{type, command, timeout}]}` groups claude, codex,
// openhands, and qoder already emit, so this reuses both that grouping
// and copilot's version wrapper rather than a third hand-rolled shape.
// Trae documents six events (SessionStart, UserPromptSubmit,
// PreToolUse, PostToolUse, Stop, Notification) and three fields per
// hook entry: `type` ("currently only command is supported"),
// `command`, and `timeout` (seconds, default 30). `loop_limit` is
// Trae's own group-level field, read on Stop only, capping how often a
// Stop hook may block the agent from stopping; it emits when a spec
// sets it and is otherwise left out so the vendor default of 5 applies.
//
// The one real trap is that a hook `matcher` is not read against the
// subagent `tools` vocabulary above. The hook reference tables its own
// `tool_name` set: `Read`, `Write`, `Edit`, `Glob`, `Grep`, `LS`,
// `RunCommand`, `WebSearch`, `WebFetch`, `AskUserQuestion`, `Skill`,
// and `mcp__<serverName>__<toolName>`. The terminal tool is
// `RunCommand`, not `Bash`, and there is no `TodoWrite`, so a
// Claude-style `matcher: Bash` carried over from another target parses
// as a valid regex and then matches nothing. That case earns a coverage
// note rather than a guessed rename, the same line crush and openhands
// hold for their own divergent vocabularies; see hooks.go. Trae also
// reads a matcher on Notification, where it selects a
// `notification_type` (`idle_prompt`, `permission_prompt`, ...) instead
// of a tool, so that event is left out of the check.
//
// Project hooks are enabled through Settings > Hooks behind a security
// consent panel ("In the pop-up security warning panel, read the
// warning message. After confirming there is no risk, click the Enable
// button"), the same shape as the project-level MCP toggle this adapter
// already emits past. The file is inert until then.
//
// Ignore specs emit as `.trae/.ignore` (override via
// outputs.trae.ignore-file), gitignore syntax under a `#` provenance
// header: "TraeCode automatically creates the `.ignore` file in the
// `.trae/` folder and opens this file in the editor"
// (docs.trae.ai/ide/ignore-files, target-audit 2026-09-11). It
// supplements `.gitignore`, which Trae already honors by default, and
// governs codebase indexing plus `@Folder` context
// ("any ignored files or folders will not be included as context").
// Unlike every other ignore target, it does not apply on save: "The
// `.ignore` file will take effect after re-indexing is complete", so a
// freshly synced pattern needs a Build under Settings > Indexing & Docs
// before it holds. That holds for clients released before 2026-10-22:
// Trae removes Indexing & Docs from later ones and does not say how
// `.trae/.ignore` applies there (#3044).
//
// Trae also reads the cross-tool root `AGENTS.md`, which is written
// centrally by `sync`, not by this adapter.
// Native agent names are validated against Trae's 50-character ASCII contract.
package trae

import (
	"fmt"
	"path/filepath"
	"strings"

	"go.yaml.in/yaml/v3"

	"github.com/chemaclass/agnostic-ai/internal/adapters/internal/emit"
	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/spec"
)

var hookPaths = emit.HookPaths{ProjectRootVariable: "CLAUDE_PROJECT_DIR"}

func (Adapter) HookPaths() emit.HookPaths { return hookPaths }

const (
	target             = "trae"
	defaultDir         = ".trae/rules"
	defaultSkillsDir   = ".trae/skills"
	defaultCommandsDir = ".trae/commands"
	defaultMCPFile     = ".trae/mcp.json"
	// defaultIgnoreFile is the path Trae's own Settings > Indexing &
	// Docs flow creates: "TraeCode automatically creates the `.ignore`
	// file in the `.trae/` folder" (docs.trae.ai/ide/ignore-files). The
	// filename is bare `.ignore`, scoped by the directory rather than a
	// tool-specific prefix.
	defaultIgnoreFile = ".trae/.ignore"
	// defaultAgentsDir is Trae's project subagent path:
	// "`{project_folder}/.trae/agents/{my_agent}.md`"
	// (docs.trae.ai/ide/subagents).
	defaultAgentsDir = ".trae/agents"
	// legacyAgentPrefix is the filename prefix agents carried while they
	// flattened into the rules directory. Emit sweeps a stale managed
	// copy for every current agent name.
	legacyAgentPrefix = "agent-"
)

// commandFrontmatterKeys names the only frontmatter keys confirmed
// native to Trae's command loader. See the package doc for how these
// were confirmed.
var commandFrontmatterKeys = []string{"name", "description"}

var caps = emit.Capabilities{
	CommandFields: emit.CommandFieldCoverage{Dropped: []string{"allowed-tools", "argument-hint", "model"}},
	Target:        target,
	Supports:      []spec.Kind{spec.KindAgent, spec.KindSkill, spec.KindRule, spec.KindCommand, spec.KindMCP, spec.KindHook, spec.KindIgnore},
	AgentFieldReasons: map[string]string{
		"mcpServers": "Trae writes an agent MCP list only from x-trae.mcpServers",
	},
	Scope: emit.ScopeCapabilities{Filters: true},
}

// Adapter emits Trae configs.
type Adapter struct{}

// New returns a Trae adapter.
func New() *Adapter { return &Adapter{} }

// Name returns the target identifier.
func (Adapter) Name() string { return target }

func (Adapter) DefaultEntryPointPath() string { return "AGENTS.md" }

func (Adapter) Capabilities() []spec.Kind { return caps.Supports }

var specVariablePaths = emit.VariablePaths{
	SkillsDir:   defaultSkillsDir,
	CommandsDir: defaultCommandsDir,
	RulesDir:    defaultDir,
	MCPFile:     defaultMCPFile,
}

func (Adapter) MCPTransports() emit.MCPTransports {
	return emit.MCPTransports{CommandWins: true}
}

func (Adapter) SpecVariablePaths() *emit.VariablePaths { return &specVariablePaths }

// The setting records Trae's "Include AGENTS.md in the context" switch.
func (Adapter) LoadsEntryPointRules(cfg *config.Config) bool {
	return cfg != nil && cfg.Outputs[target].RulesMode == "entry-point"
}

func (Adapter) CommandFieldCoverage() emit.CommandFieldCoverage { return caps.CommandFields }

func (Adapter) ScopeCapabilities() emit.ScopeCapabilities { return caps.Scope }

// Emit writes one .md per rule into the rules directory (default
// `.trae/rules`), one .md per agent into the agents directory (default
// `.trae/agents`, Trae's native project-subagent path), one folder per
// skill into the skills directory (default `.trae/skills`), one file
// per command into the commands directory (default `.trae/commands`),
// the project hook file (default `.trae/hooks.json`), the ignore file
// (default `.trae/.ignore`), and the MCP server registry (default
// `.trae/mcp.json`).
func (Adapter) Emit(sess *emit.Session, b spec.Bundle, cfg *config.Config, dryRun bool) error {
	if err := emit.ReportUnsupported(caps, b, cfg.OnUnsupported, sess); err != nil {
		return err
	}
	rulesDir := RulesDir(cfg)
	if err := sess.RulesDirectory(b, emit.RulesDirOpts{
		Dir:         rulesDir,
		ScopeAtRoot: true,
		SkipAgents:  true,
		SkipSkills:  true,
		FormatRule:  func(e spec.Entry) string { return emit.WithHeader(ruleForm(e), emit.FormatMarkdown) },
	}, dryRun); err != nil {
		return err
	}
	agentsDir := emit.OutputAgentsDir(cfg, target, defaultAgentsDir)
	if err := emitAgents(sess, b.Agents, agentsDir, rulesDir, dryRun); err != nil {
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
	if err := emitHooks(sess, b.HooksFor(target), cfg, dryRun); err != nil {
		return err
	}
	if err := sess.WriteIgnoreFile(b.Ignores, target, emit.OutputIgnoreFile(cfg, target, defaultIgnoreFile), dryRun); err != nil {
		return err
	}
	return emitMCP(sess, b.MCPs, emit.OutputMCPFile(cfg, target, defaultMCPFile), dryRun)
}

// EmitCommands writes native command files without other project outputs.
func (Adapter) EmitCommands(sess *emit.Session, commands []spec.Entry, dir string, dryRun bool) error {
	return emitCommands(sess, commands, dir, dryRun)
}

const (
	CommandPathKey           = "command-file"
	MaxCommandSubdirectories = 3
)

// emitCommands writes one Markdown file per command spec: `name` +
// `description` frontmatter, then the body as the prompt.
func emitCommands(sess *emit.Session, commands []spec.Entry, dir string, dryRun bool) error {
	for _, c := range commands {
		file, err := commandOutputFile(c)
		if err != nil {
			return err
		}
		path := filepath.Join(dir, file)
		body := emit.WithHeader(commandFile(c), emit.FormatMarkdown)
		if err := sess.WriteFile(path, body, dryRun); err != nil {
			return err
		}
	}
	return nil
}

func commandOutputFile(e spec.Entry) (string, error) {
	native, _ := emit.CustomTargetMeta(e.Meta, target)
	raw, exists := native[CommandPathKey]
	if !exists {
		return e.Name + ".md", nil
	}
	path, ok := raw.(string)
	local := filepath.FromSlash(path)
	if !ok || !filepath.IsLocal(local) || filepath.ToSlash(filepath.Clean(local)) != path ||
		strings.ContainsAny(path, "\\:") || config.UnsafeProjectPath(path) ||
		filepath.Ext(path) != ".md" || strings.Count(path, "/") > MaxCommandSubdirectories {
		return "", fmt.Errorf("%s: trae: x-trae.%s must be a relative Markdown file within three command subdirectories", e.Path, CommandPathKey)
	}
	return local, nil
}

// commandFile renders a single command markdown file: `name` +
// `description` (description falls back to the command's name when the
// spec has none), plus any x-trae custom keys the author explicitly
// declares on their own spec (an opt-in escape hatch, not an inferred
// vendor key), then the body.
func commandFile(e spec.Entry) string {
	resolved := emit.ResolveMeta(e.Meta, target)
	desc, _ := resolved["description"].(string)
	if desc == "" {
		desc = e.Name
	}
	front := map[string]any{
		"name":        e.Name,
		"description": desc,
	}
	keys := append([]string{}, commandFrontmatterKeys...)
	emit.MergeCustomTargetMeta(front, &keys, e.Meta, target, append(keys, CommandPathKey)...)
	var sb strings.Builder
	sb.WriteString(emit.FrontmatterOrdered(front, keys))
	sb.WriteString("\n")
	sb.WriteString(e.Body)
	return sb.String()
}

// RulesDir returns the folder sync writes Trae's rule files to.
func RulesDir(cfg *config.Config) string {
	return emit.OutputRulesDir(cfg, target, defaultDir)
}

// AlwaysOnRule reports whether Trae applies r to every chat: the
// `alwaysApply` value activationFrontmatter writes.
func (Adapter) AlwaysOnRule(r spec.Entry) bool {
	return alwaysApplies(emit.ResolveMeta(r.Meta, target))
}

// alwaysApplies reads `alwaysApply`; see emit.RuleAlwaysApplies.
func alwaysApplies(m map[string]any) bool {
	return emit.RuleAlwaysApplies(m)
}

// ruleForm renders one rule as a `.md` file: the
// description/globs/alwaysApply activation frontmatter (see the
// package doc), then a `# <name>` heading and the body.
func ruleForm(e spec.Entry) string {
	var b strings.Builder
	b.WriteString(activationFrontmatter(e))
	b.WriteString("# " + e.Name + "\n\n")
	b.WriteString(e.Body)
	return b.String()
}

// activationFrontmatter renders the description/globs/alwaysApply block
// docs.trae.ai/ide/rules documents, ported from Cursor's identical
// three-field matrix (internal/adapters/cursor's mdc, off the same spec
// metadata): alwaysApply defaults to true, or false with globs; an alwaysApply:true rule
// ignores globs entirely, so none is synthesized; alwaysApply:false
// without an explicit globs falls back to the Claude spelling (`paths`,
// a scalar or list, comma-joined). An empty description still emits a
// bare `description:` key so every file carries all three keys
// regardless of what the spec sets, per the package doc.
//
// Any `x-trae` custom key merges onto the same block, most notably
// `scene: git_message`: docs.trae.ai/ide/rules states the field "is
// compatible with existing fields such as alwaysApply, description,
// and globs", so it composes onto the activation matrix rather than
// replacing it. Until #635 this function never called
// MergeCustomTargetMeta at all, unlike the identical call commands
// already make (see commandFile), so no rule-scoped x-trae key ever
// reached a rule file.
func activationFrontmatter(e spec.Entry) string {
	m := emit.ResolveMeta(e.Meta, target)
	desc, _ := m["description"].(string)
	globs := spec.JoinGlobs(m["globs"])
	always := alwaysApplies(m)
	if globs == "" && !always {
		globs = strings.Join(emit.PathList(m["paths"]), ",")
	}
	var b strings.Builder
	b.WriteString("---\n")
	if desc != "" {
		b.WriteString("description: " + emit.YAMLScalar(desc) + "\n")
	} else {
		b.WriteString("description:\n")
	}
	if globs != "" {
		b.WriteString("globs: " + emit.YAMLScalar(globs) + "\n")
	}
	fmt.Fprintf(&b, "alwaysApply: %t\n", always)
	writeCustomTraeLines(&b, e.Meta)
	b.WriteString("---\n\n")
	return b.String()
}

// writeCustomTraeLines appends every `x-trae` custom key as an
// additional frontmatter line, sorted for deterministic output. String
// values write as a plain (minimally-quoted) scalar; any other value
// type falls back to yaml.Marshal so the block always parses. The three
// activation keys activationFrontmatter already wrote from the resolved
// meta are skipped, so an `x-trae.globs` never writes a second `globs`.
func writeCustomTraeLines(b *strings.Builder, meta map[string]any) {
	custom, keys := emit.CustomTargetMeta(meta, target, "description", "globs", "alwaysApply")
	for _, k := range keys {
		if s, ok := custom[k].(string); ok {
			b.WriteString(k + ": " + emit.YAMLScalar(s) + "\n")
			continue
		}
		out, err := yaml.Marshal(map[string]any{k: custom[k]})
		if err != nil {
			continue
		}
		b.WriteString(strings.TrimRight(string(out), "\n") + "\n")
	}
}

// AgentCoverage names the agent fields this target writes.
func (Adapter) AgentCoverage() emit.Capabilities { return caps }
