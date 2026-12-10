package cli

import (
	"path/filepath"

	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/spec"
)

const (
	// traeRulesDir is where Trae reads always-on rules and agents
	// (reclassified by filename prefix; see classifyRulesDirFile).
	traeRulesDir = ".trae/rules"
	// traeAgentsDir is Trae's native project-subagent path
	// (docs.trae.ai/ide/subagents): flat `<name>.md` files, not the
	// pre-#638 `agent-<name>.md` rule-form.
	traeAgentsDir = ".trae/agents"
	// traeSkillsDir is Trae's native skills path
	// (docs.trae.ai/ide/skills): a folder per skill holding a SKILL.md,
	// the layout `sync` writes today.
	traeSkillsDir = ".trae/skills"
	// traeCommandsDir is where Trae reads custom commands: one markdown
	// file per command, `name` + `description` frontmatter and the body
	// as the prompt.
	traeCommandsDir = ".trae/commands"
	// traeMCPFile is the project-root MCP server registry Trae reads
	// (docs.trae.ai/ide/add-mcp-servers).
	traeMCPFile = ".trae/mcp.json"
	// traeMCPKey is the top-level JSON object holding the server map.
	traeMCPKey = "mcpServers"
)

// importFromTrae reads an existing Trae project and writes specs into
// the configured source directories, reversing the trae emit:
//
//   - `.trae/rules/*.md` reclassifies by filename prefix into rules and
//     agents (`agent-<name>.md`); a `skill-<name>.md` there still
//     imports as a skill too, and an `agent-<name>.md` covers projects
//     synced before agents moved to their own directory (#638).
//   - `.trae/agents/*.md` (the native subagent directory) reconstructs
//     agents, byte-for-byte minus the provenance header, so `model`,
//     `tools`, and any `x-trae` key round-trip untouched. The generic
//     spec spells `tools` as a list and Trae as a comma-separated
//     string, so that one field re-imports in Trae's spelling.
//   - `.trae/skills/` then `.agents/skills/` reconstruct skills with
//     bundled assets. Trae's own folder wins for duplicate names.
//   - `.trae/commands/*.md` copies byte-for-byte into the commands
//     source dir.
//   - `.trae/hooks.json` reconstructs one hook spec per matcher group,
//     carrying Trae's group-level `loop_limit`. See
//     import_trae_hooks.go.
//   - a hand-authored `.trae/.ignore` reconstructs an ignore spec (#754).
//   - `.trae/mcp.json`'s `mcpServers` map writes one yaml per server.
//     Trae's schema has no `type` key, so a `url`-only entry infers
//     `type: http` on the way in (see importJSONMCPMap) the same way a
//     freshly emitted file would round-trip.
func (im importer) importFromTrae(root string, src config.Sources) error {
	if err := im.mkdirAllSources(root, src.Rules, src.Agents, src.Skills, src.Commands, src.Hooks, src.MCPs); err != nil {
		return err
	}
	c, err := im.importRulesDirectory(root, traeRulesDir, src)
	if err != nil {
		return err
	}
	nativeAgents, err := im.importFlatMarkdownFiles(filepath.Join(root, traeAgentsDir), im.importSourcePath(root, src.Agents), traeAgentFields)
	if err != nil {
		return err
	}
	c.agents += nativeAgents
	seenSkills := map[string]bool{}
	for _, dir := range []string{traeSkillsDir, ".agents/skills"} {
		folderSkills, err := im.importSkillFoldersWith(root, filepath.Join(root, dir), im.importSourcePath(root, src.Skills), skillFolderImportOpts{SkipNames: seenSkills, ReserveSourceNames: dir == traeSkillsDir})
		if err != nil {
			return err
		}
		c.skills += folderSkills
	}
	commands, err := im.importTraeCommands(root, im.importSourcePath(root, src.Commands))
	if err != nil {
		return err
	}
	hooks, err := im.importTraeHooks(root, im.importSourcePath(root, src.Hooks))
	if err != nil {
		return err
	}
	mcps, err := im.importTraeMCP(root, im.importSourcePath(root, src.MCPs))
	if err != nil {
		return err
	}
	ignores, err := im.importIgnoreFile(root, "trae", src)
	if err != nil {
		return err
	}
	im.printImportSummary(importKindCounts{spec.KindRule: c.rules, spec.KindAgent: c.agents, spec.KindSkill: c.skills, spec.KindCommand: commands, spec.KindHook: hooks, spec.KindMCP: mcps, spec.KindIgnore: ignores}, "")
	return nil
}

// importTraeCommands copies `.trae/commands/*.md` byte-for-byte into the
// commands source dir. Each command file becomes one command spec.
func (im importer) importTraeCommands(root, dstDir string) (int, error) {
	return im.copyMarkdownDir(filepath.Join(root, traeCommandsDir), dstDir)
}

// importTraeMCP reads `.trae/mcp.json` and writes one yaml per
// `mcpServers.<name>` entry into dstDir. No-op when the file is absent.
func (im importer) importTraeMCP(root, dstDir string) (int, error) {
	return im.importJSONMCPMap("trae", filepath.Join(root, traeMCPFile), traeMCPKey, dstDir)
}
