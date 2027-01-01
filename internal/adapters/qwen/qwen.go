// Package qwen emits native Qwen Code configuration for released CLI v0.29.4.
//
// Unscoped rules are inlined into QWEN.md. A rule with file globs goes to
// `.qwen/rules/<name>.md` with `paths:` frontmatter, which Qwen keeps out of
// the prompt until a tool reads or edits a matching file
// (packages/core/src/config/rulesDiscovery.ts at v0.27.0).
//
// An agent with `readonly: true` gets `disallowedTools: [write_file, edit,
// notebook_edit]`, Qwen's agent blocklist (packages/core/src/subagents/types.ts
// at v0.27.3); an explicit `x-qwen.disallowedTools` wins. Import reads that
// exact list back as `readonly: true`.
package qwen

import (
	"github.com/chemaclass/agnostic-ai/internal/adapters/internal/emit"
	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/spec"
)

const (
	target              = "qwen"
	defaultOutFile      = "QWEN.md"
	defaultSettingsFile = ".qwen/settings.json"
	defaultAgentsDir    = ".qwen/agents"
	defaultSkillsDir    = ".qwen/skills"
	defaultCommandsDir  = ".qwen/commands"
	defaultRulesDir     = ".qwen/rules"
	defaultIgnoreFile   = ".qwenignore"
)

var caps = emit.Capabilities{
	CommandFields: emit.CommandFieldCoverage{Dropped: []string{"allowed-tools", "argument-hint", "model"}},
	Target:        target,
	Supports:      []spec.Kind{spec.KindRule, spec.KindAgent, spec.KindSkill, spec.KindCommand, spec.KindMCP, spec.KindHook, spec.KindSettings, spec.KindIgnore},
	// EmitAgents notes permissionMode itself, on the user-level path too.
	SettingsFields:    []string{"effort"},
	AgentFields:       []string{"maxTurns", "background", "hooks", "permissionMode"},
	AgentReadonly:     true,
	SkillFields:       emit.SkillFieldCoverage{Markdown: (Adapter{}).SkillMarkdown},
	AgentFieldReasons: map[string]string{"mcpServers": "Qwen requires inline server records; use x-qwen.mcpServers"},
	Scope:             emit.ScopeCapabilities{Document: "QWEN.md"},
}

type Adapter struct{}

func New() *Adapter          { return &Adapter{} }
func (Adapter) Name() string { return target }

func (Adapter) DefaultEntryPointPath() string { return defaultOutFile }

// NamespacedCommands reports that Qwen Code reads `git/commit.md` as the
// command `git:commit`.
func (Adapter) NamespacedCommands() bool  { return true }
func (Adapter) Capabilities() []spec.Kind { return caps.Supports }

func (Adapter) WritesRulesFile() bool { return true }

func (Adapter) InlinesRulesIntoEntryPoint() bool { return true }

func (Adapter) PathRuleEntryPoint() string { return defaultOutFile }

var specVariablePaths = emit.VariablePaths{
	SkillsDir:   defaultSkillsDir,
	AgentsDir:   defaultAgentsDir,
	CommandsDir: defaultCommandsDir,
	RulesDir:    defaultRulesDir,
	MCPFile:     defaultSettingsFile,
}

func (Adapter) MCPTransports() emit.MCPTransports {
	return emit.MCPTransports{ReportsType: true}
}

func (Adapter) SpecVariablePaths() *emit.VariablePaths { return &specVariablePaths }

func (Adapter) CommandFieldCoverage() emit.CommandFieldCoverage { return caps.CommandFields }

func (Adapter) ScopeCapabilities() emit.ScopeCapabilities { return caps.Scope }

func (Adapter) Emit(sess *emit.Session, b spec.Bundle, cfg *config.Config, dryRun bool) error {
	skillsDir := emit.OutputSkillsDir(cfg, target, defaultSkillsDir)
	renderSkill := (Adapter{}).SkillMarkdown
	if sess.SkillsDirWrittenByOthers(skillsDir, target) {
		renderSkill = sharedSkillMarkdown
	}
	coverage := caps
	coverage.SkillFields.Markdown = renderSkill
	if err := emit.ReportUnsupported(coverage, b, cfg.OnUnsupported, sess); err != nil {
		return err
	}
	if err := (Adapter{}).EmitAgents(sess, b.Agents, emit.OutputAgentsDir(cfg, target, defaultAgentsDir), dryRun); err != nil {
		return err
	}
	if err := sess.WriteScopedSkillFoldersWith(b.Skills, skillsDir, dryRun, renderSkill); err != nil {
		return err
	}
	if err := emitCommands(sess, b.Commands, emit.OutputCommandsDir(cfg, target, defaultCommandsDir), dryRun); err != nil {
		return err
	}
	if err := sess.EmitLegacyRulesFile(b, cfg, target, emit.MergedOpts{Title: defaultOutFile}, dryRun); err != nil {
		return err
	}
	if err := emitPathRules(sess, b.Rules, cfg, dryRun); err != nil {
		return err
	}
	if err := emitSettings(sess, b, cfg, dryRun); err != nil {
		return err
	}
	return sess.WriteIgnoreFile(b.Ignores, target, emit.OutputIgnoreFile(cfg, target, defaultIgnoreFile), dryRun)
}

func (Adapter) RendersSpecFile(e spec.Entry, _ *config.Config, _ string) bool {
	if e.Kind != spec.KindSettings {
		return true
	}
	keys := map[string]any{}
	emit.DiscardNotes.MergeSettingsCustomKeys(keys, []spec.Entry{e}, target, "mcpServers")
	emit.DiscardNotes.MergeSettingsCustomRecordMap(keys, []spec.Entry{e}, target, "mcpServers")
	return emit.DiscardNotes.SettingsModel([]spec.Entry{e}, target) != "" ||
		emit.DiscardNotes.SettingsEffortLevel([]spec.Entry{e}, target, (Adapter{}).SettingsEffortLevels()) != "" ||
		emit.SettingsPermissions([]spec.Entry{e}) != nil || len(keys) > 0
}

// AgentCoverage names the agent fields this target writes.
func (Adapter) AgentCoverage() emit.Capabilities { return caps }
