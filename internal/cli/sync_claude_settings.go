package cli

import (
	"io"
	"slices"

	"github.com/chemaclass/agnostic-ai/internal/adapters"
	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/spec"
)

// preflightClaudeSettings reads only the settings layers so a refusal
// does not create a command lock or change .gitignore.
func preflightClaudeSettings(f syncFlags, requirements requirementOptions) error {
	quiet := runOutput{Verbosity: levelQuiet, Out: io.Discard, Err: io.Discard}
	cfg, _, err := loadValidConfigWarning(".", io.Discard, requirements, quiet)
	if err != nil || noTargetsKept(cfg) && !f.allowEmptyTargets {
		return nil
	}
	base := f.targets
	if len(base) == 0 {
		base = cfg.Targets
	}
	targets, err := filterTargets(base, f.only, f.except)
	const claude = "claude"
	if err != nil || !slices.Contains(targets, claude) {
		return nil
	}
	if !f.allTargets && !f.filtered() && targetsMatchDefault(base) && shouldPromptTargetSelection(".", cfg) {
		return nil
	}
	layers, err := resolveLayersWithBuiltins(".", cfg, nil, io.Discard)
	if err != nil {
		return nil
	}
	for i := range layers {
		layers[i].Sources = config.Sources{Settings: layers[i].Sources.Settings}
	}
	b, err := spec.LoadLayered(layers)
	if err != nil {
		return nil
	}
	// The full render decides which local settings reach a file shared
	// with a committed spec kind.
	if len(cfg.Gitignore.Commit) > 0 && len(b.LocalEntries([]string{"settings"})) > 0 {
		return nil
	}
	return adapters.TargetError(claude, quoteRefusalPath(adapters.RefuseSpecs(claude, b, cfg)))
}
