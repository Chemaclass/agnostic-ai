package cli

import (
	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/importer"
)

func importAll(root string, cfg *config.Config) error {
	return importAllWithImporter(newCLIImporter(defaultOutput()), root, cfg)
}

func importFromKimi(root string, src config.Sources, cfg *config.Config) error {
	return newCLIImporter(defaultOutput()).ImportFromKimi(root, src, cfg)
}

func importFromQoder(root string, cfg *config.Config) error {
	return newCLIImporter(defaultOutput()).ImportFromQoder(root, cfg)
}

func importInlinedEntryPointRules(root, source string, cfg *config.Config) error {
	return newCLIImporter(defaultOutput()).ImportInlinedEntryPointRules(root, source, cfg)
}

func readGrokConfig(path string) (map[string]any, error) {
	return newCLIImporter(defaultOutput()).ReadGrokConfig(path)
}

func readJSONMapAt(srcPath, mapKey string) (map[string]any, error) {
	return newCLIImporter(defaultOutput()).ReadJSONMapAt(srcPath, mapKey)
}

func readVibeTOML(path string) (map[string]any, error) {
	return newCLIImporter(defaultOutput()).ReadVibeTOML(path)
}

func runImport(root, source string, cfg *config.Config) error {
	return runImportWithImporter(newCLIImporter(defaultOutput()), root, source, cfg)
}

func uncapturedInstructions(cfg *config.Config, target string) bool {
	return newCLIImporter(defaultOutput()).UncapturedInstructions(cfg, target)
}

func cmdImportFromAider(root string, src config.Sources) error {
	return newCLIImporter(defaultOutput()).ImportFromAider(root, src, nil)
}

func cmdImportFromClaude(root string, src config.Sources) error {
	return newCLIImporter(defaultOutput()).ImportFromClaude(root, src, importer.ClaudeLayoutFor(nil))
}

func cmdImportFromCline(root string, src config.Sources) error {
	return newCLIImporter(defaultOutput()).ImportFromCline(root, src)
}

func cmdImportFromCodex(root string, src config.Sources) error {
	return cmdImportFromCodexWithOpts(root, src, importer.ImportCodexOpts{})
}

func cmdImportFromCodexWithOpts(root string, src config.Sources, opts importer.ImportCodexOpts) error {
	return newCLIImporter(defaultOutput()).ImportFromCodex(root, src, opts)
}

func cmdImportFromContinue(root string, src config.Sources) error {
	return newCLIImporter(defaultOutput()).ImportFromContinue(root, src)
}

func cmdImportFromGemini(root string, src config.Sources) error {
	return newCLIImporter(defaultOutput()).ImportFromGemini(root, src)
}

func cmdImportFromOpencode(root string, src config.Sources) error {
	return newCLIImporter(defaultOutput()).ImportFromOpencode(root, src)
}
