package cli

import (
	"maps"
	"slices"
	"strings"

	"github.com/chemaclass/agnostic-ai/internal/adapters"
	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/errs"
	"github.com/chemaclass/agnostic-ai/internal/suggest"
	"github.com/chemaclass/agnostic-ai/internal/term"
)

// watchTargets returns the list a watch keeps for every pass. Without target
// flags it is nil, which makes each pass read targets from the config.
func watchTargets(flagTargets, only, except, effective []string) []string {
	if len(flagTargets) == 0 && len(only) == 0 && len(except) == 0 {
		return nil
	}
	return effective
}

// filterTargets computes the effective target list from --only / --except.
// Exactly one of only or except should be non-empty; passing both is a caller
// error (the command layer enforces mutual exclusion before calling this).
// All names in only and except are validated against configured; unknown names
// return an error.
func filterTargets(configured, only, except []string) ([]string, error) {
	if len(only) > 0 {
		for _, name := range only {
			if !slices.Contains(configured, name) {
				return nil, notATargetError(name, configured)
			}
		}
		return onceEach(only), nil
	}
	if len(except) > 0 {
		for _, name := range except {
			if !slices.Contains(configured, name) {
				return nil, notATargetError(name, configured)
			}
		}
		result := make([]string, 0, len(configured))
		for _, t := range configured {
			if !slices.Contains(except, t) {
				result = append(result, t)
			}
		}
		return onceEach(result), nil
	}
	return onceEach(configured), nil
}

// onceEach keeps the first mention of each target: `-t claude,claude`
// names one tool, not two.
func onceEach(targets []string) []string {
	if len(targets) < 2 {
		return targets
	}
	out := make([]string, 0, len(targets))
	for _, name := range targets {
		if !slices.Contains(out, name) {
			out = append(out, name)
		}
	}
	return out
}

// validateConfigTargets fails on a config target that is a likely typo of
// a built-in one, before sync removes the real target's files. A name with
// no close match may be an external adapter missing from this PATH, which
// sync reports as a warning.
func validateConfigTargets(cfg *config.Config, source string) error {
	for _, t := range cfg.Targets {
		if slices.Contains(adapters.Names(), t) {
			continue
		}
		s := suggest.Name(t, adapters.Names())
		if s == "" {
			continue
		}
		if _, err := adapters.Resolve(t); err != nil {
			return errs.Coded(errs.CodeSyncTargetUnknown, "%s: targets: unknown target %q (did you mean %s?)", source, t, s)
		}
	}
	// An `outputs` block under a misspelling of a tool configured here
	// would be read by no adapter, so its paths would do nothing. A name
	// near no configured tool may belong to a tool someone adds with -t.
	for _, t := range slices.Sorted(maps.Keys(cfg.Outputs)) {
		if slices.Contains(adapters.Names(), t) || slices.Contains(cfg.Targets, t) || config.ClosedTarget(t) != "" {
			continue
		}
		s := suggest.Name(t, cfg.Targets)
		if s == "" {
			continue
		}
		if _, err := adapters.Resolve(t); err != nil {
			return errs.Coded(errs.CodeSyncTargetUnknown, "%s: outputs: unknown target %q (did you mean %s?)", source, t, s)
		}
	}
	return nil
}

// resolveRequestedTargets fails on the first -t name no adapter resolves.
func resolveRequestedTargets(targets []string) error {
	for _, t := range targets {
		if _, err := adapters.Resolve(t); err != nil {
			return err
		}
	}
	return nil
}

// validateAgentsOutput fails on an `outputs.<target>.agents` value sync
// cannot honor: one other than skill, or a target that has subagents of
// its own or writes no skills.
func validateAgentsOutput(cfg *config.Config, source string) error {
	targets := slices.Sorted(maps.Keys(cfg.Outputs))
	for _, t := range targets {
		v := cfg.Outputs[t].Agents
		if v == "" {
			continue
		}
		if v != adapters.AgentsAsSkills {
			return errs.Coded(errs.CodeConfigDecode, "%s: outputs.%s.agents: unknown value %q; the only value is %s", source, t, v, adapters.AgentsAsSkills)
		}
		if !adapters.AgentsAsSkillsTarget(t) {
			return errs.Coded(errs.CodeConfigDecode, "%s: outputs.%s.agents: skill applies to amp, crush, warp, and zed, which write skills and have no subagents", source, t)
		}
		if adapters.HasLegacyRulesFile(cfg, t) || cfg.Outputs[t].WorkflowsDir != "" {
			return errs.Coded(errs.CodeConfigDecode, "%s: outputs.%s.agents: skill cannot combine with rules-file or workflows-dir, which already carry the agents; keep one", source, t)
		}
	}
	return nil
}

// notATargetError explains why name is not among targets: a real adapter
// this run does not include, a likely typo of one of the targets, or no
// adapter. A real adapter is checked first, so kilo beside kiro is not
// taken for a typo. Callers differ in where their targets come from
// (config, -t, the global set), so the message states the fact and leaves
// the remedy out.
func notATargetError(name string, targets []string) error {
	if err := config.ClosedTargetError("", name, ""); err != nil {
		return err
	}
	if slices.Contains(adapters.Names(), name) {
		if len(targets) == 0 {
			return errs.Coded(errs.CodeSyncTargetUnknown, "%s is not in this run's targets", name)
		}
		return errs.Coded(errs.CodeSyncTargetUnknown, "%s is not in this run's targets (%s)", name, strings.Join(targets, ", "))
	}
	if s := suggest.Name(name, targets); s != "" {
		return errs.Coded(errs.CodeSyncTargetUnknown, "unknown target: %s (did you mean %s?)", term.Printable(name), s)
	}
	return errs.Coded(errs.CodeSyncTargetUnknown, "unknown target: %s", term.Printable(name))
}

// printableNames joins target names from the config for the terminal,
// each quoted when it holds a character a terminal would act on.
func printableNames(names []string) string {
	shown := make([]string, len(names))
	for i, n := range names {
		shown[i] = term.Printable(n)
	}
	return strings.Join(shown, ", ")
}
