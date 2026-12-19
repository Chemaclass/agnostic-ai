package cli

import (
	"fmt"

	"github.com/chemaclass/agnostic-ai/internal/adapters"
	"github.com/chemaclass/agnostic-ai/internal/spec"
)

// lintObjectMatcher flags a hook whose top-level `matcher` is not a string
// and that reaches a target other than Kiro, where no `x-<target>` string
// matcher replaces it. Only Kiro reads a non-string matcher (LINT074, warn).
func lintObjectMatcher(targets []string, support kindSupport, hooks []spec.Entry) []lintFinding {
	var out []lintFinding
	for _, h := range hooks {
		matcher, set := h.Meta["matcher"]
		if _, isString := matcher.(string); !set || matcher == nil || isString {
			continue
		}
		var others []string
		for _, target := range targets {
			if _, writesHooks := support[spec.KindHook][target]; target == "kiro" || !writesHooks || !syncHandsTo(h, target) {
				continue
			}
			native, reason := h.NativeHook(target)
			if reason != "" {
				continue
			}
			resolved := adapters.TargetHook(target, native).Meta
			event, _ := resolved["event"].(string)
			if _, isString := resolved["matcher"].(string); isString || !knownHookEvent([]string{target}, event) {
				continue
			}
			others = append(others, target)
		}
		if len(others) == 0 {
			continue
		}
		verb := "do not read"
		if len(others) == 1 {
			verb = "does not read"
		}
		out = append(out, lintFinding{
			Code: "LINT074", Severity: lintWarn, Path: h.Path,
			Message: fmt.Sprintf("hook %q sets a non-string matcher that only kiro reads, so %s %s it and the hook runs on every event there; move it to x-kiro.matcher or add targets: [kiro]",
				h.Name, commaList(others), verb),
		})
	}
	return out
}
