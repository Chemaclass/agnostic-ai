package cli

import (
	"github.com/chemaclass/agnostic-ai/internal/config"
)

func importAll(root string, cfg *config.Config) error {
	return importAllWithImporter(newCLIImporter(defaultOutput()), root, cfg)
}

func importFromKimi(root string, src config.Sources, cfg *config.Config) error {
	return newCLIImporter(defaultOutput()).importFromKimi(root, src, cfg)
}

func importFromQoder(root string, cfg *config.Config) error {
	return newCLIImporter(defaultOutput()).importFromQoder(root, cfg)
}

func importInlinedEntryPointRules(root, source string, cfg *config.Config) error {
	return newCLIImporter(defaultOutput()).importInlinedEntryPointRules(root, source, cfg)
}

func readGrokConfig(path string) (map[string]any, error) {
	return newCLIImporter(defaultOutput()).readGrokConfig(path)
}

func readJSONMapAt(srcPath, mapKey string) (map[string]any, error) {
	return newCLIImporter(defaultOutput()).readJSONMapAt(srcPath, mapKey)
}

func readVibeTOML(path string) (map[string]any, error) {
	return newCLIImporter(defaultOutput()).readVibeTOML(path)
}

func runImport(root, source string, cfg *config.Config) error {
	return runImportWithImporter(newCLIImporter(defaultOutput()), root, source, cfg)
}

func uncapturedInstructions(cfg *config.Config, target string) bool {
	return newCLIImporter(defaultOutput()).uncapturedInstructions(cfg, target)
}

func cmdImportFromAider(root string, src config.Sources) error {
	return newCLIImporter(defaultOutput()).importFromAider(root, src, nil)
}

func cmdImportFromClaude(root string, src config.Sources) error {
	return newCLIImporter(defaultOutput()).importFromClaude(root, src, claudeLayoutFor(nil))
}

func cmdImportFromCline(root string, src config.Sources) error {
	return newCLIImporter(defaultOutput()).importFromCline(root, src)
}

func cmdImportFromCodex(root string, src config.Sources) error {
	return cmdImportFromCodexWithOpts(root, src, importCodexOpts{})
}

func cmdImportFromCodexWithOpts(root string, src config.Sources, opts importCodexOpts) error {
	return newCLIImporter(defaultOutput()).importFromCodex(root, src, opts)
}

func cmdImportFromContinue(root string, src config.Sources) error {
	return newCLIImporter(defaultOutput()).importFromContinue(root, src)
}

func cmdImportFromGemini(root string, src config.Sources) error {
	return newCLIImporter(defaultOutput()).importFromGemini(root, src)
}

func cmdImportFromOpencode(root string, src config.Sources) error {
	return newCLIImporter(defaultOutput()).importFromOpencode(root, src)
}
