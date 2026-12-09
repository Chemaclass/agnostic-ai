package adapters

import (
	"slices"

	"github.com/chemaclass/agnostic-ai/internal/adapters/antigravity"
	"github.com/chemaclass/agnostic-ai/internal/adapters/augment"
	"github.com/chemaclass/agnostic-ai/internal/adapters/cline"
	"github.com/chemaclass/agnostic-ai/internal/adapters/goose"
	"github.com/chemaclass/agnostic-ai/internal/adapters/internal/emit"
	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/spec"
)

// HookScriptSiblings names, sorted, the other specs in hooks that sync
// writes into the same script as h on target: Cline joins every spec on
// an event in one script, with one stdout.
func HookScriptSiblings(cfg *config.Config, target string, hooks []spec.Entry, h spec.Entry) []string {
	if target != "cline" {
		return nil
	}
	event, _ := h.Meta["event"].(string)
	path := cline.HookScriptPath(cfg, event)
	if path == "" {
		return nil
	}
	var names []string
	for _, other := range hooks {
		other = emit.TargetHook(target, other)
		otherEvent, _ := other.Meta["event"].(string)
		if (other.Name == h.Name && other.Path == h.Path) || !other.EmitsTo(target) ||
			cline.HookScriptPath(cfg, otherEvent) != path || cline.HookScript(other) == "" {
			continue
		}
		names = append(names, other.Name)
	}
	slices.Sort(names)
	return names
}

// HookNativeMatcher is the matcher sync writes for a spec's matcher on
// event: Augment and Antigravity drop it on the events that take none,
// and Cline, whose event scripts have no matcher, on every event.
func HookNativeMatcher(target, event, matcher string) string {
	if target == "cline" {
		return ""
	}
	if target == "augment" && augment.SessionOnlyEvent(event) {
		return ""
	}
	if target == "antigravity" && !antigravity.MatcherEvent(event) {
		return ""
	}
	return matcher
}

// HookPluginRoot is the plugin directory a target sets PLUGIN_ROOT to,
// or "" when it has none.
func HookPluginRoot(cfg *config.Config, target string) string {
	if target == "goose" {
		return goose.PluginRoot(cfg)
	}
	return ""
}
