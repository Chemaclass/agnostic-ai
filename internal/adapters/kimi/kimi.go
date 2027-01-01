// Package kimi emits native Kimi Code CLI 2.5.1 configuration.
package kimi

import (
	"fmt"
	"maps"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/chemaclass/agnostic-ai/internal/adapters/internal/emit"
	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/spec"
)

const (
	target           = "kimi"
	defaultAgentsDir = ".kimi-code/agents"
	defaultSkillsDir = ".kimi-code/skills"
	defaultMCPFile   = ".kimi-code/mcp.json"
)

var caps = emit.Capabilities{
	Target:         target,
	Supports:       []spec.Kind{spec.KindRule, spec.KindAgent, spec.KindSkill, spec.KindMCP, spec.KindHook, spec.KindSettings},
	SettingsFields: []string{"effort"},
	SkillFields:    emit.SkillFieldCoverage{Markdown: (Adapter{}).SkillMarkdown, Handled: []string{"disable-model-invocation"}},
	Scope:          emit.ScopeCapabilities{Document: ".kimi-code/AGENTS.md"},
}

type Adapter struct{}

func New() *Adapter                       { return &Adapter{} }
func (Adapter) Name() string              { return target }
func (Adapter) Capabilities() []spec.Kind { return caps.Supports }

func (Adapter) DefaultEntryPointPath() string { return ".kimi-code/AGENTS.md" }

func (Adapter) WritesRulesFile() bool { return true }

func (Adapter) InlinesRulesIntoEntryPoint() bool { return true }

var specVariablePaths = emit.VariablePaths{SkillsDir: defaultSkillsDir,
	AgentsDir: defaultAgentsDir,
	MCPFile:   defaultMCPFile}

func (Adapter) SpecVariablePaths() *emit.VariablePaths { return &specVariablePaths }

func (Adapter) ScopeCapabilities() emit.ScopeCapabilities { return caps.Scope }
func (Adapter) Emit(sess *emit.Session, b spec.Bundle, cfg *config.Config, dryRun bool) error {
	if err := emit.ReportUnsupported(caps, b, cfg.OnUnsupported, sess); err != nil {
		return err
	}
	if err := (Adapter{}).EmitAgents(sess, b.Agents, emit.OutputAgentsDir(cfg, target, defaultAgentsDir), dryRun); err != nil {
		return err
	}
	skillDir := emit.OutputSkillsDir(cfg, target, defaultSkillsDir)
	for _, s := range b.Skills {
		if err := validateSkill(s); err != nil {
			return err
		}
		if err := sess.WriteSkillFolderWith(s, skillDir, (Adapter{}).SkillMarkdown(s), dryRun); err != nil {
			return err
		}
	}
	if len(b.Skills) > 0 {
		noteNestedSkills(sess, skillDir, len(b.Skills))
	}
	if err := sess.EmitLegacyRulesFile(b, cfg, target, emit.MergedOpts{Title: "AGENTS.md"}, dryRun); err != nil {
		return err
	}
	servers, err := checkedMCPServers(b.MCPs)
	if err != nil {
		return err
	}
	omitUserOnlyMCPFields(servers, sess.Notes())
	if len(servers) > 0 {
		path := emit.OutputMCPFile(cfg, target, defaultMCPFile)
		if err := sess.MergeJSONFileNested(path, map[string]any{"mcpServers": servers}, []string{"mcpServers"}, dryRun); err != nil {
			return err
		}
		noteNestedMCP(sess, path, len(servers))
	}
	if root := emit.OutputRootMCPFile(cfg, target); root != "" && len(servers) > 0 {
		if err := sess.MergeJSONFileNested(root, map[string]any{"mcpServers": servers}, []string{"mcpServers"}, dryRun); err != nil {
			return err
		}
	}
	return emitConfig(sess, b, cfg, dryRun)
}

func (Adapter) MCPTransports() emit.MCPTransports {
	return emit.MCPTransports{ReportsType: true}
}

func noteNestedSkills(sess *emit.Session, path string, count int) {
	layout, err := sess.ProjectFileAccess().Git.LayoutAt(".")
	if err != nil || !layout.HasToplevel || layout.Prefix == "" {
		return
	}
	output, err := sess.ProjectAbs(path)
	if err != nil {
		return
	}
	sess.Notes().NoteTargetPreview(target, spec.KindSkill, count, fmt.Sprintf(
		"Kimi Code loads project skills from the Git root at %q by default. This project writes %q. Put skills in %s or .agents/skills at the Git root to use default discovery.",
		filepath.ToSlash(layout.Toplevel), filepath.ToSlash(output), defaultSkillsDir,
	))
}

var nativeName = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`)

func native(meta map[string]any) map[string]any {
	m, _ := meta["x-kimi"].(map[string]any)
	out := maps.Clone(m)
	if out == nil {
		out = map[string]any{}
	}
	return out
}
func list(v any) []string {
	switch v := v.(type) {
	case []string:
		return v
	case []any:
		out := make([]string, 0, len(v))
		for _, x := range v {
			if s, ok := x.(string); ok {
				out = append(out, s)
			}
		}
		return out
	case string:
		return spec.SplitToolList(v)
	}
	return nil
}
func (Adapter) SkillMarkdown(s spec.Entry) string {
	m := emit.ResolveMeta(s.Meta, target)
	d, _ := m["description"].(string)
	if d == "" {
		d = s.Name
	}
	out := native(s.Meta)
	out["name"] = s.Name
	out["description"] = d
	if v, ok := m["disable-model-invocation"]; ok {
		out["disableModelInvocation"] = v
	}
	for _, key := range []string{"type", "whenToUse", "arguments", "disableModelInvocation"} {
		if v, ok := m[key]; ok {
			out[key] = v
		}
	}
	return emit.Frontmatter(out) + "\n" + strings.TrimSpace(s.Body) + "\n"
}
func (Adapter) NativeArtifacts(cfg *config.Config) []emit.NativeArtifact {
	out := []emit.NativeArtifact{{Label: "Agents", Location: emit.OutputAgentsDir(cfg, target, defaultAgentsDir) + "/"}, {Label: "Skills", Location: emit.OutputSkillsDir(cfg, target, defaultSkillsDir) + "/"}, {Label: "MCP servers", Location: emit.OutputMCPFile(cfg, target, defaultMCPFile)}}
	if conf := emit.OutputConfFile(cfg, target, ""); conf != "" {
		out = append(out, emit.NativeArtifact{Label: "Settings and hooks", Location: conf, Note: "explicit KIMI_CODE_HOME profile"})
	}
	return out
}

func validateSkill(s spec.Entry) error {
	if s.Scope != "" {
		return fmt.Errorf("kimi: skill %s: skills must be at the project root", s.Name)
	}
	if err := spec.ValidateName(spec.KindSkill, s.Name); err != nil {
		return fmt.Errorf("kimi: skill %s: %w", s.Name, err)
	}
	meta := emit.ResolveMeta(s.Meta, target)
	if value, ok := meta["type"]; ok && value != "prompt" && value != "inline" && value != "flow" {
		return fmt.Errorf("kimi: skill %s type must be prompt, inline or flow", s.Name)
	}
	return nil
}
func (Adapter) SkillSidecars(s spec.Entry) (map[string]string, error) { return nil, validateSkill(s) }

// AgentCoverage names the agent fields this target writes.
func (Adapter) AgentCoverage() emit.Capabilities { return caps }
