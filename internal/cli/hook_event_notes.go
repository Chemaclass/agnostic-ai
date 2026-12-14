package cli

import (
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

// noteHookEventsTargetLacks notes, per event, the hooks sync writes to
// target under an event target does not know, when another target the
// hook reaches knows it. An event no target knows is validate's to report.
func noteHookEventsTargetLacks(notes *adapters.Notes, a adapters.Adapter, b spec.Bundle, cfg *config.Config) {
	target := a.Name()
	if cfg == nil || !notes.Records() || cfg.OnUnsupported == "silent" {
		return
	}
	if _, writes := hookEventsByTarget[target]; !writes {
		return
	}
	if _, settled := hookEventsSettledByAdapter[target]; settled {
		return
	}
	var order []string
	counts := map[string]int{}
	var full []adapters.CapturedFile
	for _, h := range b.Hooks {
		if !h.EmitsTo(target) {
			continue
		}
		event := hookEventFor(h, target)
		if event == "" || targetKnowsHookEvent(target, event) || !knownByAnotherTarget(h, cfg.Targets) {
			continue
		}
		if full == nil {
			var err error
			if full, err = predictedWrites(a, b, cfg); err != nil {
				return
			}
		}
		if !hookWritten(a, h, b, full, cfg) {
			continue
		}
		if counts[event] == 0 {
			order = append(order, event)
		}
		counts[event]++
	}
	for _, event := range order {
		notes.HookEventLacked(target, event, counts[event])
	}
}

// hookEventFor is the event sync writes h under for target, after its
// portable mapping and its `x-<target>` override; "" when it writes none.
func hookEventFor(h spec.Entry, target string) string {
	native, reason := h.NativeHook(target)
	if reason != "" {
		return ""
	}
	event, _ := adapters.ResolveMeta(native.Meta, target)["event"].(string)
	return event
}

func knownByAnotherTarget(h spec.Entry, targets []string) bool {
	for _, t := range hookTargetsFor(h, targets) {
		if event := hookEventFor(h, t); event != "" && targetKnowsHookEvent(t, event) {
			return true
		}
	}
	return false
}

// hookWritten reports whether a's full output differs without h, so a note
// never names a hook its writer left out, for its handler type or else.
// It renders through EmitWithProvenance, not emitAdapter, which calls
// back into this check.
func hookWritten(a adapters.Adapter, h spec.Entry, b spec.Bundle, full []adapters.CapturedFile, cfg *config.Config) bool {
	without, err := predictedWrites(a, bundleWithout(b, h), cfg)
	if err != nil {
		return false
	}
	before := make(map[string]string, len(without))
	for _, f := range without {
		before[f.Path] = f.Content
	}
	for _, f := range full {
		if content, present := before[f.Path]; !present || content != f.Content {
			return true
		}
	}
	return false
}

func predictedWrites(a adapters.Adapter, b spec.Bundle, cfg *config.Config) ([]adapters.CapturedFile, error) {
	sess := newProjectPredictingSession()
	sess.StartWritesOnlyCapture()
	err := adapters.EmitWithProvenance(sess, a, b, cfg, false)
	return sess.StopCapture(), err
}

// targetLacksHookEvent reports whether target has an event table that
// does not hold event. Zed writes every hook as a task, whatever its
// event.
func targetLacksHookEvent(target, event string) bool {
	if _, writes := hookEventsByTarget[target]; !writes || target == "zed" {
		return false
	}
	return !targetKnowsHookEvent(target, event)
}

func targetKnowsHookEvent(target, event string) bool {
	if knownHookEvent([]string{target}, event) {
		return true
	}
	_, alias := hookEventAliases[target][event]
	return alias
}
