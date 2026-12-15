package importer

import (
	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/spec"
)

func (im Importer) ImportKiloIgnore(root string, src config.Sources) error {
	if err := im.mkdirAllSources(root, src.Settings); err != nil {
		return err
	}
	ignores, err := im.importIgnoreFile(root, "kilo", src)
	if err != nil {
		return err
	}
	settings, err := im.importPortableSettings(root, "kilo.jsonc", im.importSourcePath(root, src.Settings), portableSettingsShape{target: "kilo"})
	if err != nil {
		return err
	}
	permissions, err := im.importKiloPermissions(root, im.importSourcePath(root, src.Settings))
	if err != nil {
		return err
	}
	im.printImportSummary(importKindCounts{spec.KindIgnore: ignores, spec.KindSettings: settings + permissions}, "other Kilo configuration is not imported")
	return nil
}
