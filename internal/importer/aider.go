package importer

import (
	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/spec"
)

const aiderMainFile = "CONVENTIONS.md"

// ImportFromAider reads an existing Aider project (CONVENTIONS.md plus
// optional .aider.conf.yml and a hand-authored .aiderignore) under root
// and writes specs into the configured source directories.
func (im Importer) ImportFromAider(root string, src config.Sources, cfg *config.Config) error {
	if err := im.mkdirAllSources(root, src.Rules); err != nil {
		return err
	}
	n, err := im.sliceMirroredMainFile(root, aiderMainFile, im.importSourcePath(root, src.Rules))
	if err != nil {
		return err
	}
	ignoreFiles := aiderImportInputFiles(cfg)
	path := config.ResolveSourcePath(root, ignoreFiles[0])
	if err := im.Files.CheckInsideRepository(root, path); err != nil {
		return err
	}
	ignores, err := im.importIgnoreFiles(root, "aider", src, ignoreFiles)
	if err != nil {
		return err
	}
	if _, err := im.MirrorMainFile(root, aiderMainFile); err != nil {
		return err
	}
	im.printImportSummary(importKindCounts{spec.KindRule: n, spec.KindIgnore: ignores}, "")
	return nil
}

func aiderImportInputFiles(cfg *config.Config) []string {
	if cfg != nil {
		if path := cfg.Outputs["aider"].IgnoreFile; path != "" {
			return []string{path}
		}
	}
	return []string{ignoreFileByTarget["aider"]}
}
