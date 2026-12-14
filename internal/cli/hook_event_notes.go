package cli

import (
	"slices"

	"github.com/chemaclass/agnostic-ai/internal/adapters"
	"github.com/chemaclass/agnostic-ai/internal/adapters/cline"
	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/spec"
)

// hookTasksTarget writes every hook as a task its user runs, whatever
// the event, so no event is foreign to it.
const hookTasksTarget = "zed"

// hookEventsSettledByAdapter are the hook targets whose own writer
// already leaves out, or refuses, a hook whose event the target lacks,
// and says so.
var hookEventsSettledByAdapter = setOf(
	"antigravity", "augment", "cline", "codebuddy", "crush", "cursor",
	"grok", "kilo", "kimi", "opencode", "qwen", "vibe",
)

// noteHookEventsTargetLacks notes, per event, the hooks sync writes to
// target under an event target does not know, when another target of
// the project knows it. An event no target knows is validate's to report.
func noteHookEventsTargetLacks(notes *adapters.Notes, a adapters.Adapter, b spec.Bundle, cfg *config.Config) {
	target := a.Name()
	if cfg == nil || !notes.Records() || !foreignHookEventsNoted(cfg) {
		return
	}
	if _, settled := hookEventsSettledByAdapter[target]; settled {
		return
	}
	type group struct{ event, handler string }
	var groups []group
	byGroup := map[group][]spec.Entry{}
	for _, h := range b.Hooks {
		if !h.EmitsTo(target) || !hookEventForeign(h, target, cfg.Targets) {
			continue
		}
		g := group{hookEventFor(h, target), hookHandlerType(h, target)}
		if byGroup[g] == nil {
			groups = append(groups, g)
		}
		byGroup[g] = append(byGroup[g], h)
	}
	if len(groups) == 0 {
		return
	}
	full, err := predictedWrites(a, b, cfg)
	if err != nil {
		return
	}
	// A writer keeps or drops hooks by handler type, so each type of an
	// event is judged apart and the kept ones are summed per event.
	var events []string
	written := map[string]int{}
	for _, g := range groups {
		hooks := byGroup[g]
		without := b
		without.Hooks = slices.DeleteFunc(slices.Clone(b.Hooks), func(h spec.Entry) bool {
			return slices.ContainsFunc(hooks, func(foreign spec.Entry) bool { return foreign.Path == h.Path })
		})
		if !hooksWritten(a, full, without, cfg) {
			continue
		}
		if written[g.event] == 0 {
			events = append(events, g.event)
		}
		written[g.event] += len(hooks)
	}
	for _, event := range events {
		notes.HookEventLacked(target, event, written[event])
	}
}

// foreignHookEventsNoted reports whether sync notes a hook whose event
// its target lacks. Under on-unsupported: silent it does not, and the
// summary keeps listing the hook as written.
func foreignHookEventsNoted(cfg *config.Config) bool {
	return cfg.OnUnsupported != "silent"
}

// hookHandlerType is the handler type h reaches target with.
func hookHandlerType(h spec.Entry, target string) string {
	native, _ := h.NativeHook(target)
	if handler, _ := adapters.ResolveMeta(native.Meta, target)["type"].(string); handler != "" {
		return handler
	}
	return "command"
}

// hookEventForeign reports whether target lacks the event h reaches it
// under while another of targets knows the event h reaches it under.
func hookEventForeign(h spec.Entry, target string, targets []string) bool {
	event := hookEventFor(h, target)
	if event == "" || !targetLacksHookEvent(target, event) {
		return false
	}
	return slices.ContainsFunc(hookTargetsFor(h, targets), func(t string) bool {
		event := hookEventFor(h, t)
		return event != "" && targetKnowsHookEvent(t, event)
	})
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

// hooksWritten reports whether a's full output differs from its output
// for without, so a note never names hooks its writer left out, for
// their handler type or else. It renders through EmitWithProvenance, not
// emitAdapter, which calls back into this check.
func hooksWritten(a adapters.Adapter, full []adapters.CapturedFile, without spec.Bundle, cfg *config.Config) bool {
	rest, err := predictedWrites(a, without, cfg)
	if err != nil {
		return false
	}
	before := make(map[string]string, len(rest))
	for _, f := range rest {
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
// does not hold event.
func targetLacksHookEvent(target, event string) bool {
	if _, writes := hookEventsByTarget[target]; !writes || target == hookTasksTarget {
		return false
	}
	return !targetKnowsHookEvent(target, event)
}

func targetKnowsHookEvent(target, event string) bool {
	if knownHookEvent([]string{target}, event) {
		return true
	}
	if target == "cline" && cline.CanonicalHookEvent(event) != "" {
		return true
	}
	_, alias := hookEventAliases[target][event]
	return alias
}
