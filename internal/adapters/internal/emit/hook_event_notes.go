package emit

import "github.com/chemaclass/agnostic-ai/internal/spec"

const hookEventLackedFix = "scope the hook with `targets:`, set `x-<tool>.event` to an event that tool has, or accept the note under `coverage.accept` with `kind: hooks` and `field: event`"

// HookEventLacked records that sync writes count hooks to target under
// event, which target has no event of that name.
func (collector *Notes) HookEventLacked(target, event string, count int) {
	written := "it"
	if count > 1 {
		written = "them"
	}
	reason := "no " + event + " event there, though sync still writes " + written
	collector.recordFieldNote(target, spec.KindHook, "event", count, reason, hookEventLackedFix)
}
