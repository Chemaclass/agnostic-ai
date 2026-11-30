package emit

import (
	"fmt"
	"slices"

	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/spec"
)

// AcceptedNote is a buffered coverage note that a coverage.accept entry
// took out of the sync output.
type AcceptedNote struct {
	// Text is the note sentence sync would have printed.
	Text string
	// Reason is the accept entry's reason.
	Reason string
}

// AcceptCoverageNotes takes every buffered coverage note an entry of
// accept matches out of the buffers, so it no longer prints, feeds the
// digest, or fails coverage.fail-on-notes. An entry matches a note on one
// of its targets and its kind when its field equals the note's field (a
// field no-op note, whatever its reason), its via equals the note's hint
// (a gap note), or its surface equals the note's surface (a surface
// note). Project notes carry no target and stay. It returns one
// AcceptedNote per distinct note, and each entry that matched nothing on
// some of its targets, narrowed to those targets.
func (collector *Notes) AcceptCoverageNotes(accept []config.CoverageAccept) (accepted []AcceptedNote, unmatched []config.CoverageAccept) {
	coverage := &collector.buffer().coverage
	if len(accept) == 0 {
		return nil, nil
	}
	coverage.mu.Lock()
	defer coverage.mu.Unlock()
	coverage.pruneFieldNotesLocked()
	// The prune is final here. Run again once a note is accepted, it would
	// read the target as having noted nothing, and drop another target's
	// note on the same field.
	coverage.environmentFields = nil
	used := map[string]bool{}
	match := func(target string, kind spec.Kind, selects func(config.CoverageAccept) bool) (string, bool) {
		for i, a := range accept {
			if spec.Kind(a.SpecKind()) == kind && slices.Contains(a.Target, target) && selects(a) {
				used[fmt.Sprint(i, "\x00", target)] = true
				return a.Reason, true
			}
		}
		return "", false
	}
	seen := map[string]bool{}
	add := func(text, reason string) {
		if !seen[text] {
			seen[text] = true
			accepted = append(accepted, AcceptedNote{Text: text, Reason: reason})
		}
	}

	gaps := coverage.pending[:0]
	for _, p := range coverage.pending {
		if reason, ok := match(p.target, p.kind, func(a config.CoverageAccept) bool { return a.Via != "" && a.Via == p.via }); ok {
			add(gapNoteText(p.kind, p.count, p.via, []string{p.target}), reason)
			continue
		}
		gaps = append(gaps, p)
	}
	coverage.pending = gaps

	fields := coverage.pendingField[:0]
	for _, p := range coverage.pendingField {
		if reason, ok := match(p.target, p.kind, func(a config.CoverageAccept) bool { return a.Field != "" && a.Field == p.field }); ok {
			add(fieldNoteText(p.kind, p.field, p.count, []string{p.target})+" ("+p.reason+")", reason)
			continue
		}
		fields = append(fields, p)
	}
	coverage.pendingField = fields

	surfaces := coverage.pendingSurface[:0]
	for _, p := range coverage.pendingSurface {
		if reason, ok := match(p.target, p.kind, func(a config.CoverageAccept) bool { return a.Surface != "" && a.Surface == p.surface }); ok {
			add(surfaceNoteText(p.kind, p.count, p.surface, []string{p.target})+" ("+p.reason+")", reason)
			continue
		}
		surfaces = append(surfaces, p)
	}
	coverage.pendingSurface = surfaces

	for i, a := range accept {
		var stale config.CoverageTargets
		for _, t := range a.Target {
			if !used[fmt.Sprint(i, "\x00", t)] {
				stale = append(stale, t)
			}
		}
		if len(stale) > 0 {
			a.Target = stale
			unmatched = append(unmatched, a)
		}
	}
	return accepted, unmatched
}

func AcceptCoverageNotes(accept []config.CoverageAccept) (accepted []AcceptedNote, unmatched []config.CoverageAccept) {
	return (*Notes)(nil).AcceptCoverageNotes(accept)
}

// PrintAcceptedNotes prints one line per accepted note with the reason
// the project gave for it.
func (collector *Notes) PrintAcceptedNotes(accepted []AcceptedNote) {
	collector.buffer().writeMu.Lock()
	defer collector.buffer().writeMu.Unlock()
	w := collector.warner()
	for _, a := range accepted {
		printNoteLine(w, "  accepted: %s", a.Text)
		printNoteLine(w, "    reason: %s", a.Reason)
	}
}

func PrintAcceptedNotes(accepted []AcceptedNote) {
	(*Notes)(nil).PrintAcceptedNotes(accepted)
}

// PendingTargetCoverageNotesCount returns how many distinct coverage
// gap, field no-op, and surface gap notes are buffered. Project notes
// are left out: they name no target, so no coverage.accept entry can
// match them.
func (collector *Notes) PendingTargetCoverageNotesCount() int {
	coverage := &collector.buffer().coverage
	coverage.mu.Lock()
	defer coverage.mu.Unlock()
	coverage.pruneFieldNotesLocked()
	return len(coverage.targetNoteKeysLocked())
}

func PendingTargetCoverageNotesCount() int {
	return (*Notes)(nil).PendingTargetCoverageNotesCount()
}
