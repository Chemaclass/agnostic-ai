package cli

import (
	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/projectfs"
	"github.com/chemaclass/agnostic-ai/internal/spec"
)

const aiderMainFile = "CONVENTIONS.md"

// importFromAider reads an existing Aider project (CONVENTIONS.md plus
// optional .aider.conf.yml and a hand-authored .aiderignore) under root
// and writes specs into the configured source directories.
func importFromAider(root string, src config.Sources) error {
	return importFromAiderWithAccess(root, src, projectfs.Access{})
}

func importFromAiderWithAccess(root string, src config.Sources, files projectfs.Access) error {
	im := importer{files: files}
	if err := im.mkdirAllSources(root, src.Rules); err != nil {
		return err
	}
	n, err := sliceMirroredMainFileWithAccess(root, aiderMainFile, importSourcePath(root, src.Rules), files)
	if err != nil {
		return err
	}
	ignores, err := im.importIgnoreFile(root, "aider", src)
	if err != nil {
		return err
	}
	if _, err := mirrorMainFileWithAccess(root, aiderMainFile, files); err != nil {
		return err
	}
	printImportSummary(importKindCounts{spec.KindRule: n, spec.KindIgnore: ignores}, "")
	return nil
}
