package emit

import (
	"strings"

	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/spec"
)

// PathRuleEntryPointFor looks up the native entry point of a target that lazy-loads path rules.
func PathRuleEntryPointFor(target string) string {
	return declarationsFor(target).PathRuleEntryPoint
}

// PathRulePatterns returns the file patterns target loads r for from its
// rules directory. A moved entry point can have other readers, so rules stay inlined there.
func PathRulePatterns(cfg *config.Config, target, nativeEntryPoint string, r spec.Entry) []string {
	if nativeEntryPoint == "" || HasLegacyRulesFile(cfg, target) || cfg != nil && EntryPointPath(cfg, target) != nativeEntryPoint || r.EffectiveScope() != "" {
		return nil
	}
	m := ResolveMeta(r.Meta, target)
	if always, _ := m["alwaysApply"].(bool); always {
		return nil
	}
	raw, ok := m["paths"]
	if !ok {
		raw = m["globs"]
	}
	patterns := spec.GlobList(raw)
	if len(patterns) == 0 || spec.IsCatchAllGlobs(strings.Join(patterns, ",")) {
		return nil
	}
	return patterns
}
