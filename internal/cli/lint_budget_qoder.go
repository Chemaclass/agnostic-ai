package cli

import (
	"fmt"
	"slices"

	"github.com/chemaclass/agnostic-ai/internal/adapters"
	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/spec"
)

// Qoder CLI loads project and user Rules up to these UTF-8 byte limits
// (docs.qoder.com/cli/memory): "8 KiB per file and 16 KiB combined".
const (
	qoderRuleFileBytes     = 8 * 1024
	qoderRuleCombinedBytes = 16 * 1024
)

// lintQoderRuleCaps reports a rule file past Qoder CLI's per-file cap and
// the always-on rule files together past its combined cap (LINT011, warn).
// Sizes are the rule bodies; a rule the entry point already carries has no
// rule file.
func lintQoderRuleCaps(cfg *config.Config, b spec.Bundle) []lintFinding {
	if cfg == nil || !slices.Contains(cfg.Targets, "qoder") {
		return nil
	}
	var out []lintFinding
	inEntryPoint := adapters.RulesInEntryPoint(cfg, b, "qoder")
	for _, r := range b.For("qoder").Rules {
		if inEntryPoint[r.Name] || len(r.Body) <= qoderRuleFileBytes {
			continue
		}
		out = append(out, lintFinding{
			Code: "LINT011", Severity: lintWarn, Path: r.Path,
			Message: fmt.Sprintf("qoder truncates a rule file past %d bytes (docs.qoder.com/cli/memory); rule %q is %d bytes. Split it or move detail into a skill.", qoderRuleFileBytes, r.Name, len(r.Body)),
		})
	}
	total := 0
	for _, r := range alwaysOnRules(cfg, b, "qoder") {
		total += len(r.Body)
	}
	if total > qoderRuleCombinedBytes {
		out = append(out, lintFinding{
			Code: "LINT011", Severity: lintWarn, Path: cfg.Sources.Rules,
			Message: fmt.Sprintf("qoder loads at most %d bytes of rules combined (docs.qoder.com/cli/memory); the always-on rule files are %d bytes, and scoped rules add to that when they load.", qoderRuleCombinedBytes, total),
		})
	}
	return out
}
