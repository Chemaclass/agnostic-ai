// Package codebuddy emits Tencent CodeBuddy Code's native project files.
package codebuddy

import (
	"path/filepath"

	"github.com/chemaclass/agnostic-ai/internal/adapters/internal/emit"
	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/spec"
)

const (
	target             = "codebuddy"
	defaultSkillsDir   = ".codebuddy/skills"
	defaultAgentsDir   = ".codebuddy/agents"
	defaultCommandsDir = ".codebuddy/commands"
	defaultRulesDir    = ".codebuddy/rules"
)

var caps = emit.Capabilities{
	ClaudeSyntax: emit.ClaudeSyntaxSupport{
		Skills:   []spec.ClaudeSyntax{spec.ClaudeShell, spec.ClaudeArguments, spec.ClaudePositional},
		Commands: []spec.ClaudeSyntax{spec.ClaudeShell, spec.ClaudeArguments, spec.ClaudePositional},
	},
	Target:         target,
	Supports:       []spec.Kind{spec.KindRule, spec.KindAgent, spec.KindSkill, spec.KindCommand, spec.KindHook, spec.KindSettings, spec.KindMCP},
	AgentFields:    []string{"effort", "mcpServers", "maxTurns", "background", "hooks", "permissionMode", "disallowedTools"},
	SettingsFields: []string{"effort"},
	SkillFields:    emit.SkillFieldCoverage{Markdown: (Adapter{}).SkillMarkdown},
	Scope:          emit.ScopeCapabilities{Document: "CODEBUDDY.md"},
}

type Adapter struct{}

func New() *Adapter                       { return &Adapter{} }
func (Adapter) Name() string              { return target }
func (Adapter) NamespacedCommands() bool  { return true }
func (Adapter) Capabilities() []spec.Kind { return caps.Supports }

func (Adapter) DefaultEntryPointPath() string { return "CODEBUDDY.md" }

func (Adapter) ClaudeSyntaxSupport() emit.ClaudeSyntaxSupport { return caps.ClaudeSyntax }

var specVariablePaths = emit.VariablePaths{
	SkillsDir:   defaultSkillsDir,
	AgentsDir:   defaultAgentsDir,
	CommandsDir: defaultCommandsDir,
	RulesDir:    defaultRulesDir,
	Relative: map[string]string{
		emit.VarSkillsDir:   "skills",
		emit.VarAgentsDir:   "agents",
		emit.VarCommandsDir: "commands",
		emit.VarRulesDir:    "rules",
	},
}

func (Adapter) MCPTransports() emit.MCPTransports {
	return emit.MCPTransports{ReportsType: true}
}

func (Adapter) SpecVariablePaths() *emit.VariablePaths { return &specVariablePaths }

func (Adapter) InlinesRulesIntoEntryPoint() bool { return true }

func (Adapter) LoadsEntryPointRules(*config.Config) bool { return true }

func (Adapter) ScopeCapabilities() emit.ScopeCapabilities { return caps.Scope }
func (Adapter) SettingsEffortLevels() []string {
	return []string{"minimal", "low", "medium", "high", "xhigh", "max"}
}
func (Adapter) Emit(sess *emit.Session, b spec.Bundle, cfg *config.Config, dryRun bool) error {
	if err := emit.ReportUnsupported(caps, b, cfg.OnUnsupported, sess); err != nil {
		return err
	}
	if err := (Adapter{}).ValidateSkillTools(b.Skills); err != nil {
		return err
	}
	if err := (Adapter{}).ReportAgentWidening(b.Agents, cfg.OnUnsupported, sess.Notes()); err != nil {
		return err
	}
	rules, err := emitNativeInstructions(sess, b.Rules, cfg, dryRun)
	if err != nil {
		return err
	}
	if err := sess.RulesDirectory(spec.Bundle{Rules: rules}, emit.RulesDirOpts{Dir: emit.OutputRulesDir(cfg, target, emit.OutputSubDir(cfg, target, "rules", defaultRulesDir)), FormatRule: ruleMarkdown, SkipAgents: true, SkipSkills: true}, dryRun); err != nil {
		return err
	}
	if err := (Adapter{}).EmitAgents(sess, b.Agents, emit.OutputAgentsDir(cfg, target, emit.OutputSubDir(cfg, target, "agents", defaultAgentsDir)), dryRun); err != nil {
		return err
	}
	skillsDir := emit.OutputSkillsDir(cfg, target, emit.OutputSubDir(cfg, target, "skills", defaultSkillsDir))
	for _, s := range b.Skills {
		if err := sess.WriteSkillFolderWith(s, skillsDir, (Adapter{}).SkillMarkdown(s), dryRun); err != nil {
			return err
		}
	}
	commandsDir := emit.OutputCommandsDir(cfg, target, emit.OutputSubDir(cfg, target, "commands", defaultCommandsDir))
	for _, c := range b.Commands {
		rel, err := spec.NamespacedCommandFile(c.Name)
		if err != nil {
			return &emit.Refusal{Path: c.Path, Err: err}
		}
		if err := sess.WriteFile(filepath.Join(commandsDir, rel), emit.WithHeader(commandMarkdown(c), emit.FormatMarkdown), dryRun); err != nil {
			return err
		}
	}
	if err := writeSettings(sess, b.HooksFor(target), b.Settings, cfg, dryRun); err != nil {
		return err
	}
	path := emit.OutputRootMCPFile(cfg, target)
	if path == "" {
		if len(b.MCPs) > 0 {
			return sess.Notes().ReportWidening(target, "MCP servers", "set outputs.codebuddy.root-mcp-file: .mcp.json to emit project servers", cfg.OnUnsupported)
		}
		return nil
	}
	servers, err := mcpServers(b.MCPs)
	if err != nil {
		return err
	}
	if len(servers) == 0 {
		return nil
	}
	return sess.MergeJSONFile(path, map[string]any{"mcpServers": emit.MergeJSONEntries(servers)}, dryRun)
}

// AgentCoverage names the agent fields this target writes.
func (Adapter) AgentCoverage() emit.Capabilities { return caps }
