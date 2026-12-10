package cli

import (
	"path/filepath"
	"strings"

	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/spec"
)

const (
	// qoderRulesDir is the native per-rule directory the qoder adapter
	// writes. Activation frontmatter survives through the generic walker.
	qoderRulesDir = ".qoder/rules"
	// qoderAgentsDir is the native per-agent directory the qoder adapter
	// writes (docs.qoder.com/extensions/subagent).
	qoderAgentsDir = ".qoder/agents"
	// qoderSkillsDir is Qoder's native Agent Skills folder tree
	// (docs.qoder.com/extensions/skills, target-audit 2026-08-08, #558):
	// a folder per skill holding a SKILL.md, the layout the qoder
	// adapter writes today. Project scope only; this importer has no
	// reach into the doc's user-level `~/.qoder/skills/` tier.
	qoderSkillsDir = ".qoder/skills"
	// qoderCommandsDir is the project-level custom-command path
	// docs.qoder.com/cli/commands tables: `.qoder/commands/<command_name>.md`.
	// Project scope only; this importer has no reach into the doc's
	// user-level `~/.qoder/commands/` tier, and the CLI page states
	// that tier takes precedence over this one for a same-named
	// command (#630).
	qoderCommandsDir  = ".qoder/commands"
	qoderSettingsFile = ".qoder/settings.json"
)

func importFromQoder(root string, cfg *config.Config) error {
	return importer{}.importFromQoder(root, cfg)
}

func (im importer) importFromQoder(root string, cfg *config.Config) error {
	src := cfg.Sources
	if err := im.mkdirAllSources(root, src.Rules, src.Agents, src.Skills, src.Commands, src.Settings, src.MCPs); err != nil {
		return err
	}
	c, err := im.importRulesDirectoryWith(root, qoderRulesDir, src, rulesDirImportOpts{
		NativeTarget: "qoder", NativeKeys: []string{"trigger", "glob", "paths"},
	})
	if err != nil {
		return err
	}
	agents, err := im.importQoderAgents(root, im.importSourcePath(root, src.Agents))
	if err != nil {
		return err
	}
	skills, err := im.importSkillFolders(root, filepath.Join(root, qoderSkillsDir), im.importSourcePath(root, src.Skills))
	if err != nil {
		return err
	}
	commandsDir := cfg.Outputs["qoder"].CommandsDir
	if commandsDir == "" {
		commandsDir = qoderCommandsDir
	}
	commands, err := im.importNamespacedMarkdownCommands(filepath.Join(root, commandsDir), im.importSourcePath(root, src.Commands), "qoder", qoderCommandFields, im.importQoderCommand)
	if err != nil {
		return err
	}
	mcps, err := im.importQoderMCP(root, im.importSourcePath(root, src.MCPs))
	if err != nil {
		return err
	}
	settings, err := im.importPortableSettings(root, qoderSettingsFile, im.importSourcePath(root, src.Settings), portableSettingsShape{target: "qoder", nestedModel: true, permissions: true})
	if err != nil {
		return err
	}
	im.printImportSummary(importKindCounts{spec.KindRule: c.rules, spec.KindAgent: agents, spec.KindSkill: skills, spec.KindCommand: commands, spec.KindMCP: mcps, spec.KindSettings: settings}, "")
	return nil
}

var qoderCommandFields = specFields{all: true, scopedReconciled: true, omitted: map[string]bool{"model": true}}

func (im importer) importQoderCommand(data []byte, dst, name string) ([]byte, error) {
	out, err := importScopedAgentValue(repairLooseFrontmatter(data), "qoder", "name", "name", "name", nil, nil)
	if err != nil {
		return nil, err
	}
	out, err = im.importScopedTargetKeys(out, dst, "qoder", "name")
	if err != nil {
		return nil, err
	}
	if name != strings.TrimSuffix(filepath.Base(dst), ".md") {
		out = withSpecName(out, name)
	}
	return out, nil
}

// importQoderAgents copies every `.qoder/agents/<name>.md` file into
// the agents source dir, rewriting `tools:` from Qoder's comma-
// separated string (`tools: Read, Grep, Bash`) into agnostic-ai's
// generic list form (`tools: [Read, Grep, Bash]`) along the way. Every
// other frontmatter key (name, description, model, skills, mcpServers,
// x-qoder, ...) copies through unchanged. A missing directory imports
// nothing.
//
// The rewrite matters: without it, a re-synced spec's `tools` would be
// a single string everywhere, not just qoder, silently breaking every
// other target's generic tools passthrough on the very next sync.
func (im importer) importQoderAgents(root, dstDir string) (int, error) {
	return im.importFlatMarkdownFilesAt(filepath.Join(root, qoderAgentsDir), dstDir, qoderAgentFields, func(data []byte, dst string) ([]byte, error) {
		scoped, err := im.importScopedTargetKeys(data, dst, "qoder")
		if err != nil {
			return nil, err
		}
		return []byte(rewriteQoderAgentTools(string(scoped))), nil
	})
}

// rewriteQoderAgentTools rewrites the `tools:` line in body's leading
// YAML frontmatter, if present, from Qoder's documented comma-separated
// string into agnostic-ai's generic list form. A value that is already
// bracketed, quoted, or a block sequence (multi-line `- item` form) is
// left untouched: it is already list form. A body with no frontmatter
// or no `tools:` key returns unchanged.
func rewriteQoderAgentTools(body string) string {
	if !strings.HasPrefix(body, "---\n") {
		return body
	}
	rest := body[len("---\n"):]
	before, after, ok := strings.Cut(rest, "\n---")
	if !ok {
		return body
	}
	front := before
	afterMarker := after
	lines := strings.Split(front, "\n")
	changed := false
	for i, line := range lines {
		value := strings.TrimPrefix(line, "tools:")
		if value == line {
			continue // line does not start with "tools:"
		}
		value = strings.TrimSpace(value)
		if value == "" || strings.HasPrefix(value, "[") ||
			strings.HasPrefix(value, "\"") || strings.HasPrefix(value, "'") {
			continue // empty (block sequence follows), or already list/quoted form
		}
		items := splitAndTrimQoderTools(value)
		if len(items) == 0 {
			continue
		}
		lines[i] = "tools: [" + strings.Join(items, ", ") + "]"
		changed = true
	}
	if !changed {
		return body
	}
	return "---\n" + strings.Join(lines, "\n") + "\n---" + afterMarker
}

// splitAndTrimQoderTools splits Qoder's comma-separated tools value
// (`Read, Grep, Bash`) into trimmed, non-empty items.
func splitAndTrimQoderTools(value string) []string {
	parts := strings.Split(value, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if t := strings.TrimSpace(p); t != "" {
			out = append(out, t)
		}
	}
	return out
}

func importQoderMCP(root, dstDir string) (int, error) {
	return importer{}.importQoderMCP(root, dstDir)
}

func (im importer) importQoderMCP(root, dstDir string) (int, error) {
	path := filepath.Join(root, qoderSettingsFile)
	native, found, err := readNativeJSONWithImporter[map[string]any](im, path, true)
	if err != nil || !found {
		return 0, err
	}
	servers, _ := native["mcpServers"].(map[string]any)
	if len(servers) == 0 {
		return 0, nil
	}
	clean, skipped := withoutMCPOAuthCredentials(servers)
	for _, raw := range clean {
		server, _ := raw.(map[string]any)
		normalizeQoderMCP(server)
	}
	count, err := im.writeMCPYAMLs("qoder", clean, dstDir)
	if err != nil {
		return count, err
	}
	reportMCPLiteralRefs(skipped, im.output())
	return count, nil
}

// qoderNativeMCPKeys are server keys only Qoder reads. Import moves them
// under x-qoder, the one place the next sync writes them back from: left
// at the top level they were dropped. `qoder_url` routes the server
// through a Qoder-managed MCP gateway and wins over `url`.
var qoderNativeMCPKeys = []string{"protocolVersion", "qoder_url"}

func normalizeQoderMCP(server map[string]any) {
	for _, key := range qoderNativeMCPKeys {
		value, ok := server[key].(string)
		if !ok {
			continue
		}
		native, _ := server["x-qoder"].(map[string]any)
		if native == nil {
			native = map[string]any{}
		}
		native[key] = value
		server["x-qoder"] = native
		delete(server, key)
	}
}
