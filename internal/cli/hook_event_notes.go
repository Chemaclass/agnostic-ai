package cli

import (
	"fmt"
	"path/filepath"

	"github.com/chemaclass/agnostic-ai/internal/adapters"
	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/spec"
)

// hookEventsSettledByAdapter are the hook targets whose own writer
// already leaves out, or refuses, a hook whose event the target lacks,
// and says so. Zed writes every hook as a task its user runs, whatever
// the event.
var hookEventsSettledByAdapter = setOf(
	"antigravity", "augment", "cline", "codebuddy", "crush", "cursor",
	"grok", "kilo", "kimi", "opencode", "qwen", "vibe", "zed",
)

// noteHookEventsTargetLacks notes each hook sync writes to target under
// an event target does not know, when another target the hook reaches
// knows it. An event no target knows is validate's to report. Sync still
// writes the hook, but the target's summary does not count it as read.
func noteHookEventsTargetLacks(notes *adapters.Notes, target string, hooks []spec.Entry, cfg *config.Config) {
	if cfg == nil || !notes.Records() {
		return
	}
	if _, writes := hookEventsByTarget[target]; !writes {
		return
	}
	if _, settled := hookEventsSettledByAdapter[target]; settled {
		return
	}
	for _, h := range hooks {
		if !h.EmitsTo(target) || spec.IsPortableHook(h.Meta) {
			continue
		}
		event, _ := adapters.ResolveMeta(h.Meta, target)["event"].(string)
		if event == "" || targetKnowsHookEvent(target, event) {
			continue
		}
		if !knownHookEventFor(h, hookTargetsFor(h, cfg.Targets)) {
			continue
		}
		notes.EntryOmitted(target, spec.KindHook, h.Name)
		if cfg.OnUnsupported == "silent" {
			continue
		}
		file := filepath.ToSlash(adapters.HookFile(cfg, target, h.Name, event))
		if file == "" {
			file = "its config"
		}
		notes.FieldNoOp(target, spec.KindHook, "event", 1, fmt.Sprintf("%s has no %s event, so hook %q that sync writes to %s may never run; scope it with targets: or set x-%s.event", target, event, h.Name, file, target))
	}
}

func targetKnowsHookEvent(target, event string) bool {
	if knownHookEvent([]string{target}, event) {
		return true
	}
	_, alias := hookEventAliases[target][event]
	return alias
}
