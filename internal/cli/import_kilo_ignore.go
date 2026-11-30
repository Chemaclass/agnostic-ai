package cli

import (
	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/spec"
)

func importKiloIgnore(root string, src config.Sources) error {
	if err := mkdirAllSources(root, src.Settings); err != nil {
		return err
	}
	ignores, err := importIgnoreFile(root, "kilo", src)
	if err != nil {
		return err
	}
	settings, err := importPortableSettings(root, "kilo.jsonc", importSourcePath(root, src.Settings), portableSettingsShape{target: "kilo"})
	if err != nil {
		return err
	}
	permissions, err := importKiloPermissions(root, importSourcePath(root, src.Settings))
	if err != nil {
		return err
	}
	printImportSummary(importKindCounts{spec.KindIgnore: ignores, spec.KindSettings: settings + permissions}, "other Kilo configuration is not imported")
	return nil
}
