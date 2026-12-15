package importer

import (
	"path/filepath"

	"github.com/chemaclass/agnostic-ai/internal/adapters/amp"
	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/spec"
)

const (
	ampMainFile    = "AGENTS.md"
	ampCommandsDir = ".agents/commands"
	ampSkillsDir   = ".agents/skills"
	ampSettingsKey = "amp.mcpServers"
)

// ImportFromAmp reads an existing Sourcegraph Amp project (AGENTS.md,
// `.agents/skills/`, the pre-migration `.agents/commands/`, and
// its workspace settings file) under root and writes specs to the configured source directories.
func (im Importer) ImportFromAmp(root string, src config.Sources, cfg *config.Config) error {
	if err := im.mkdirAllSources(root, src.Rules, src.Agents, src.Skills, src.MCPs); err != nil {
		return err
	}
	rules, err := im.sliceMirroredMainFile(root, ampMainFile, im.importSourcePath(root, src.Rules))
	if err != nil {
		return err
	}
	agents, err := im.importAmpCommands(root, im.importSourcePath(root, src.Agents))
	if err != nil {
		return err
	}
	skills, err := im.importSkillFolders(root, filepath.Join(root, ampSkillsDir), im.importSourcePath(root, src.Skills))
	if err != nil {
		return err
	}
	mcps, err := im.importAmpMCP(root, im.importSourcePath(root, src.MCPs), cfg)
	if err != nil {
		return err
	}
	if _, err := im.MirrorMainFile(root, ampMainFile); err != nil {
		return err
	}
	im.printImportSummary(importKindCounts{spec.KindRule: rules, spec.KindAgent: agents, spec.KindSkill: skills, spec.KindMCP: mcps}, "")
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
func (im Importer) importAmpCommands(root, dstDir string) (int, error) {
	return im.copyMarkdownDir(filepath.Join(root, ampCommandsDir), dstDir)
}

func (im Importer) importAmpMCP(root, dstDir string, cfg *config.Config) (int, error) {
	path := amp.WorkspaceSettingsPath(root, cfg, im.Files)
	path = config.ResolveSourcePath(root, path)
	if err := im.Files.CheckInsideRepository(root, path); err != nil {
		return 0, err
	}
	servers, err := im.ReadJSONCMapAt(path, ampSettingsKey)
	if err != nil || len(servers) == 0 {
		return 0, err
	}
	return im.writeMCPYAMLs("amp", servers, dstDir)
}

func ampImportInputFiles(cfg *config.Config) []string {
	paths := []string{amp.DefaultSettingsFile, amp.JSONCSettingsFile}
	if cfg != nil {
		if path := cfg.Outputs["amp"].MCPFile; path != "" {
			paths = append(paths, path)
		}
	}
	return paths
}
