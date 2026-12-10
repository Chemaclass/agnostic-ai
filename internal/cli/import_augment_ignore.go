package cli

import (
	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/spec"
)

// importFromAugment restores the Augment surfaces sync can own safely:
// the agents, the workspace indexing exclusions, the committed tool
// permission policy, and the default model and effort. The rest of
// Augment's configuration has no native importer.
func (im importer) importFromAugment(root string, src config.Sources) error {
	if err := im.mkdirAllSources(root, src.Settings, src.Agents); err != nil {
		return err
	}
	agents, err := im.importAugmentAgents(root, src)
	if err != nil {
		return err
	}
	ignores, err := im.importIgnoreFile(root, "augment", src)
	if err != nil {
		return err
	}
	settings, err := im.importAugmentPermissions(root, im.importSourcePath(root, src.Settings))
	if err != nil {
		return err
	}
	im.printImportSummary(importKindCounts{spec.KindAgent: agents, spec.KindIgnore: ignores, spec.KindSettings: settings}, "other Augment configuration is not imported")
	return nil
}
