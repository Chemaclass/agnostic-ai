package cli

import (
	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/spec"
)

const aiderMainFile = "CONVENTIONS.md"

// importFromAider reads an existing Aider project (CONVENTIONS.md plus
// optional .aider.conf.yml and a hand-authored .aiderignore) under root
// and writes specs into the configured source directories.
func importFromAider(root string, src config.Sources) error {
	return importer{}.importFromAider(root, src)
}

func (im importer) importFromAider(root string, src config.Sources) error {
	if err := im.mkdirAllSources(root, src.Rules); err != nil {
		return err
	}
	n, err := im.sliceMirroredMainFile(root, aiderMainFile, im.importSourcePath(root, src.Rules))
	if err != nil {
		return err
	}
	ignores, err := im.importIgnoreFile(root, "aider", src)
	if err != nil {
		return err
	}
	if _, err := im.mirrorMainFile(root, aiderMainFile); err != nil {
		return err
	}
	im.printImportSummary(importKindCounts{spec.KindRule: n, spec.KindIgnore: ignores}, "")
	return nil
}
