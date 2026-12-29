package cli

import (
	"fmt"
	"maps"
	"slices"

	"github.com/chemaclass/agnostic-ai/internal/adapters"
	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/errs"
	"github.com/chemaclass/agnostic-ai/internal/suggest"
)

// validateTierTargets rejects a tier key that is neither a target, nor
// `default`, which reads as a typo that would leave the target on its
// tool default. source leads the message.
func validateTierTargets(tiers map[string]config.ModelTier, source string) error {
	for _, name := range sortedTierNames(tiers) {
		keys := slices.Sorted(maps.Keys(tiers[name].Models))
		for _, key := range keys {
			if key == "default" || slices.Contains(adapters.Names(), key) {
				continue
			}
			if err := config.ClosedTargetError(fmt.Sprintf("%s: models.%s", source, name), key, "remove "+key+" from the tier"); err != nil {
				return err
			}
			if s := suggest.Name(key, adapters.Names()); s != "" {
				return errs.Coded(errs.CodeConfigDecode, "%s: models.%s: unknown target %q (did you mean %s?)", source, name, key, s)
			}
			return errs.Coded(errs.CodeConfigDecode, "%s: models.%s: unknown target %q", source, name, key)
		}
	}
	return nil
}

// tierNameShadowsClaudeModel explains why a tier named like a Claude
// model is risky: `model: opus` then names the tier on every target.
func tierNameShadowsClaudeModel(name string) string {
	return fmt.Sprintf("models.%s: the tier name is a Claude model name, so model: %s names the tier on every target; rename the tier", name, name)
}
