package cli

import (
	"path/filepath"

	"github.com/chemaclass/agnostic-ai/internal/config"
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
	if err := mkdirAllSources(root, src.Rules, src.Agents, src.Skills, src.MCPs); err != nil {
		return err
	}
	rules, err := importAmpRules(root, importSourcePath(root, src.Rules))
	if err != nil {
		return err
	}
	agents, err := importAmpCommands(root, importSourcePath(root, src.Agents))
	if err != nil {
		return err
	}
	skills, err := importSkillFolders(root, filepath.Join(root, ampSkillsDir), importSourcePath(root, src.Skills))
	if err != nil {
		return err
	}
	mcps, err := importAmpMCP(root, importSourcePath(root, src.MCPs))
	if err != nil {
		return err
	}
	if _, err := mirrorMainFile(root, ampMainFile); err != nil {
		return err
	}
	printImportSummary(importKindCounts{spec.KindRule: rules, spec.KindAgent: agents, spec.KindSkill: skills, spec.KindMCP: mcps}, "")
	return nil
}

// importAmpRules slices AGENTS.md by `## ` headings. Amp has no native
// rules directory, so the main file is always the source.
func importAmpRules(root, dstDir string) (int, error) {
	return sliceMirroredMainFile(root, ampMainFile, dstDir)
}

// importAmpCommands copies `.agents/commands/*.md` byte-for-byte into
// the agents source dir. Each command file becomes one agent.
//
// Amp removed custom commands and sync no longer writes this directory
// (#727), so the read is a one-way rescue: a project that never
// migrated still has those files on disk, and lifting them into the
// specs is how they reach every other target. On a migrated project the
// directory is absent and this is a no-op.
func importAmpCommands(root, dstDir string) (int, error) {
	return copyMarkdownDir(filepath.Join(root, ampCommandsDir), dstDir)
}

// importAmpMCP reads `.amp/settings.json` and writes one yaml per
// `amp.mcpServers.<name>` entry into <dstDir>/<name>.yaml.
func importAmpMCP(root, dstDir string) (int, error) {
	return importJSONMCPMap("amp", filepath.Join(root, ampSettingsFile), ampSettingsKey, dstDir)
}
