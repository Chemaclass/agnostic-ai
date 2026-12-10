package cli

import (
	"path/filepath"

	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/projectfs"
	"github.com/chemaclass/agnostic-ai/internal/spec"
)

const (
	ampMainFile     = "AGENTS.md"
	ampCommandsDir  = ".agents/commands"
	ampSkillsDir    = ".agents/skills"
	ampSettingsKey  = "amp.mcpServers"
	ampSettingsFile = ".amp/settings.json"
)

// importFromAmp reads an existing Sourcegraph Amp project (AGENTS.md,
// `.agents/skills/`, the pre-migration `.agents/commands/`, and
// `.amp/settings.json`) under
// root and writes specs into the configured source directories.
func importFromAmp(root string, src config.Sources) error {
	return importFromAmpWithAccess(root, src, projectfs.Access{})
}

func importFromAmpWithAccess(root string, src config.Sources, files projectfs.Access) error {
	im := importer{files: files}
	if err := im.mkdirAllSources(root, src.Rules, src.Agents, src.Skills, src.MCPs); err != nil {
		return err
	}
	rules, err := sliceMirroredMainFileWithAccess(root, ampMainFile, importSourcePath(root, src.Rules), files)
	if err != nil {
		return err
	}
	agents, err := im.importAmpCommands(root, importSourcePath(root, src.Agents))
	if err != nil {
		return err
	}
	skills, err := im.importSkillFolders(root, filepath.Join(root, ampSkillsDir), importSourcePath(root, src.Skills))
	if err != nil {
		return err
	}
	mcps, err := im.importAmpMCP(root, importSourcePath(root, src.MCPs))
	if err != nil {
		return err
	}
	if _, err := mirrorMainFileWithAccess(root, ampMainFile, files); err != nil {
		return err
	}
	printImportSummary(importKindCounts{spec.KindRule: rules, spec.KindAgent: agents, spec.KindSkill: skills, spec.KindMCP: mcps}, "")
	return nil
}

// importAmpCommands copies `.agents/commands/*.md` byte-for-byte into
// the agents source dir. Each command file becomes one agent.
//
// Amp removed custom commands and sync no longer writes this directory
// (#727), so the read is a one-way rescue: a project that never
// migrated still has those files on disk, and lifting them into the
// specs is how they reach every other target. On a migrated project the
// directory is absent and this is a no-op.
func (im importer) importAmpCommands(root, dstDir string) (int, error) {
	return im.copyMarkdownDir(filepath.Join(root, ampCommandsDir), dstDir)
}

// importAmpMCP reads `.amp/settings.json` and writes one yaml per
// `amp.mcpServers.<name>` entry into <dstDir>/<name>.yaml.
func (im importer) importAmpMCP(root, dstDir string) (int, error) {
	return im.importJSONMCPMap("amp", filepath.Join(root, ampSettingsFile), ampSettingsKey, dstDir)
}
