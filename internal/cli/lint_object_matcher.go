package cli

import (
	"fmt"

	"github.com/chemaclass/agnostic-ai/internal/spec"
)

// lintObjectMatcher flags a hook whose top-level `matcher` is not a string
// and that reaches a target other than Kiro. Only Kiro reads an object
// matcher, so the others write the hook without one (LINT074, warn).
func lintObjectMatcher(targets []string, support kindSupport, hooks []spec.Entry) []lintFinding {
	var out []lintFinding
	for _, h := range hooks {
		matcher, set := h.Meta["matcher"]
		if _, isString := matcher.(string); !set || matcher == nil || isString {
			continue
		}
		var others []string
		for _, target := range targets {
			if _, writesHooks := support[spec.KindHook][target]; target != "kiro" && writesHooks && syncHandsTo(h, target) {
				others = append(others, target)
			}
		}
		if len(others) == 0 {
			continue
		}
		out = append(out, lintFinding{
			Code: "LINT074", Severity: lintWarn, Path: h.Path,
			Message: fmt.Sprintf("hook %q sets an object matcher that only kiro reads, so %s write it with no matcher and run it on every event; move it to x-kiro.matcher or add targets: [kiro]",
				h.Name, commaList(others)),
		})
	}
	return out
}
