package cli

import (
	"fmt"
	"strings"

	"github.com/chemaclass/agnostic-ai/internal/adapters"
	"github.com/chemaclass/agnostic-ai/internal/spec"
)

// objectMatcherUnread names targets whose handling of a non-string matcher
// is not "ignored": Kimi writes no project hook and sync fails on it, and
// Grok copies the value as is.
var objectMatcherUnread = map[string]bool{"kimi": true, "grok": true}

// lintObjectMatcher flags a hook whose matcher, as a target resolves it,
// is not a string, on a target that ignores it. Kiro reads only a
// `session_type` object on SessionStart and SessionEnd (LINT074, warn).
func lintObjectMatcher(targets []string, support kindSupport, hooks []spec.Entry) []lintFinding {
	var out []lintFinding
	for _, h := range hooks {
		var others []string
		for _, target := range targets {
			if _, writesHooks := support[spec.KindHook][target]; target == "kiro" || objectMatcherUnread[target] || !writesHooks || !syncHandsTo(h, target) {
				continue
			}
			native, reason := h.NativeHook(target)
			if reason != "" {
				continue
			}
			resolved := adapters.TargetHook(target, native).Meta
			event, _ := resolved["event"].(string)
			matcher, set := resolved["matcher"]
			if _, isString := matcher.(string); !set || matcher == nil || isString || !knownHookEvent([]string{target}, event) {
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
		advice := "no target reads it, since kiro takes only a session_type object on SessionStart or SessionEnd; use a string matcher"
		if kiroReadsMatcher(h) {
			advice = "only kiro reads it; move it to x-kiro.matcher or add targets: [kiro]"
		}
		out = append(out, lintFinding{
			Code: "LINT074", Severity: lintWarn, Path: h.Path,
			Message: fmt.Sprintf("hook %q sets a non-string matcher that %s %s, so the hook runs on every event there; %s",
				h.Name, commaList(others), verb, advice),
		})
	}
	return out
}

func kiroReadsMatcher(h spec.Entry) bool {
	native, reason := h.NativeHook("kiro")
	if reason != "" {
		return false
	}
	event, _ := adapters.TargetHook("kiro", native).Meta["event"].(string)
	if !strings.EqualFold(event, "SessionStart") && !strings.EqualFold(event, "SessionEnd") {
		return false
	}
	for _, meta := range []map[string]any{h.Meta, nativeKiro(h.Meta)} {
		if obj, ok := meta["matcher"].(map[string]any); ok {
			_, has := obj["session_type"]
			return has
		}
	}
	return false
}

func nativeKiro(meta map[string]any) map[string]any {
	native, _ := meta["x-kiro"].(map[string]any)
	return native
}
