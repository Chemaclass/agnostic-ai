// Package pi emits native configuration for @earendil-works/pi-coding-agent 1.4.0.
package pi

import (
	"fmt"
	"path/filepath"

	"github.com/chemaclass/agnostic-ai/internal/adapters/internal/emit"
	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/filealias"
	"github.com/chemaclass/agnostic-ai/internal/projectfs"
	"github.com/chemaclass/agnostic-ai/internal/spec"
)

const (
	target             = "pi"
	skillsSubdir       = "skills"
	commandsSubdir     = "prompts"
	mcpFilename        = "mcp.json"
	defaultSkillsDir   = ".pi/skills"
	defaultCommandsDir = ".pi/prompts"
	defaultMCPFile     = ".pi/mcp.json"
)

var caps = emit.Capabilities{
	ClaudeSyntax: emit.ClaudeSyntaxSupport{
		Commands: []spec.ClaudeSyntax{spec.ClaudeArguments, spec.ClaudePositional},
	},
	CommandFields:  emit.CommandFieldCoverage{Dropped: []string{"allowed-tools", "model"}, FiltersOverrides: true},
	Target:         target,
	Supports:       []spec.Kind{spec.KindRule, spec.KindSkill, spec.KindCommand, spec.KindMCP, spec.KindSettings},
	SettingsFields: []string{"effort"},
	SkillFields:    emit.SkillFieldCoverage{Markdown: (Adapter{}).SkillMarkdown},
	Scope:          emit.ScopeCapabilities{Document: "AGENTS.md"},
}

type Adapter struct{}

func New() *Adapter                       { return &Adapter{} }
func (Adapter) Name() string              { return target }
func (Adapter) Capabilities() []spec.Kind { return caps.Supports }

func (Adapter) DefaultEntryPointPath() string { return "AGENTS.md" }

func (Adapter) ClaudeSyntaxSupport() emit.ClaudeSyntaxSupport { return caps.ClaudeSyntax }

func (Adapter) WritesRulesFile() bool { return true }

func (Adapter) InlinesRulesIntoEntryPoint() bool { return true }

var specVariablePaths = emit.VariablePaths{
	SkillsDir:   defaultSkillsDir,
	CommandsDir: defaultCommandsDir,
	MCPFile:     defaultMCPFile,
	Relative: map[string]string{
		emit.VarSkillsDir:   skillsSubdir,
		emit.VarCommandsDir: commandsSubdir,
		emit.VarMCPFile:     mcpFilename,
	},
}

func (Adapter) MCPTransports() emit.MCPTransports {
	return emit.MCPTransports{ReportsType: true}
}

func (Adapter) SpecVariablePaths() *emit.VariablePaths { return &specVariablePaths }

func skillsDir(cfg *config.Config) string {
	return emit.OutputSkillsDir(cfg, target, emit.OutputSubDir(cfg, target, skillsSubdir, defaultSkillsDir))
}

func commandsDir(cfg *config.Config) string {
	return emit.OutputCommandsDir(cfg, target, emit.OutputSubDir(cfg, target, commandsSubdir, defaultCommandsDir))
}

func mcpPath(cfg *config.Config) string {
	return emit.OutputMCPFile(cfg, target, emit.OutputSubDir(cfg, target, mcpFilename, defaultMCPFile))
}

func (Adapter) CommandFieldCoverage() emit.CommandFieldCoverage { return caps.CommandFields }

func (Adapter) ScopeCapabilities() emit.ScopeCapabilities { return caps.Scope }
func (Adapter) SettingsEffortLevels() []string {
	return []string{"off", "minimal", "low", "medium", "high", "xhigh", "max"}
}

func InstructionOverride(path string, files projectfs.Access) string {
	path = config.ProjectPathKey(".", path)
	if filepath.Base(path) != "AGENTS.md" {
		return ""
	}
	override := filepath.Join(filepath.Dir(path), "AGENTS.override.md")
	if !projectfs.RegularFileInsideWithAccess(".", override, files) || filealias.ResolvedPath(override) == filealias.ResolvedPath(path) {
		return ""
	}
	return fmt.Sprintf("Pi reads %s instead of %s. Move the override to let Pi read synced instructions.", filepath.ToSlash(override), filepath.ToSlash(path))
}

func (Adapter) Emit(sess *emit.Session, b spec.Bundle, cfg *config.Config, dryRun bool) error {
	if err := emit.ReportUnsupported(caps, b, cfg.OnUnsupported, sess); err != nil {
		return err
	}
	path := emit.EntryPointPath(cfg, target)
	if !sess.IsCapturing() && !sess.IsUnmanaged(path) {
		if note := InstructionOverride(path, sess.ProjectFileAccess()); note != "" {
			sess.Notes().Warnf("! %s\n", note)
		}
	}
	servers, err := buildMCPServers(b.MCPs, sess.Notes())
	if err != nil {
		return err
	}
	if err := writeSkills(sess, b.Skills, skillsDir(cfg), dryRun); err != nil {
		return err
	}
	if err := emitCommands(sess, b.Commands, commandsDir(cfg), dryRun); err != nil {
		return err
	}
	if err := sess.EmitLegacyRulesFile(b, cfg, target, emit.MergedOpts{Title: "AGENTS.md"}, dryRun); err != nil {
		return err
	}
	if len(servers) > 0 {
		projectServers := make(map[string]any, len(servers))
		for name, server := range servers {
			projectServers[name] = emit.OrderSensitiveJSON(server)
		}
		if err := sess.MergeJSONFileNested(mcpPath(cfg), map[string]any{"mcpServers": projectServers}, []string{"mcpServers"}, dryRun); err != nil {
			return err
		}
	}
	return emitSettings(sess, b.Settings, emit.OutputConfFile(cfg, target, emit.OutputSubDir(cfg, target, "settings.json", ".pi/settings.json")), dryRun)
}
