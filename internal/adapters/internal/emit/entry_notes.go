package emit

import (
	"slices"

	"github.com/chemaclass/agnostic-ai/internal/spec"
)

type entryNoteKey struct {
	kind   spec.Kind
	source string
	name   string
}

func noteKey(e spec.Entry) entryNoteKey {
	return entryNoteKey{kind: e.Kind, source: e.Path, name: e.Name}
}

type entryNotes struct {
	managed map[entryNoteKey]bool
	pending []func(func(spec.Entry) bool)
}

// TrackEntryNotes defers notes until the emitters report their destinations.
func (s *Session) TrackEntryNotes() func() {
	s.mu.Lock()
	notes := &entryNotes{managed: make(map[entryNoteKey]bool)}
	s.entryNotes = notes
	s.mu.Unlock()
	return func() {
		s.mu.Lock()
		s.entryNotes = nil
		s.mu.Unlock()
		visible := func(entry spec.Entry) bool {
			managed, known := notes.managed[noteKey(entry)]
			return !known || managed
		}
		for _, report := range notes.pending {
			report(visible)
		}
	}
}

// RecordEntryDestination records where the emitter would write the entry.
func (s *Session) RecordEntryDestination(path string, entries ...spec.Entry) {
	if s.unmanaged.Load() == nil {
		return
	}
	s.recordManaged(!s.IsUnmanaged(path), entries...)
}

// RecordSkippedEntry records that the emitter drops the entry, so no file manages it.
func (s *Session) RecordSkippedEntry(entry spec.Entry) {
	s.recordManaged(false, entry)
}

func (s *Session) recordManaged(managed bool, entries ...spec.Entry) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.entryNotes == nil {
		return
	}
	for _, entry := range entries {
		key := noteKey(entry)
		s.entryNotes.managed[key] = s.entryNotes.managed[key] || managed
	}
}

// DeferEntryNotes keeps notes for entries with a managed or unknown destination.
func (s *Session) DeferEntryNotes(report func(func(spec.Entry) bool)) {
	if s != nil {
		s.mu.Lock()
		if s.entryNotes != nil {
			s.entryNotes.pending = append(s.entryNotes.pending, report)
			s.mu.Unlock()
			return
		}
		s.mu.Unlock()
	}
	report(func(spec.Entry) bool { return true })
}

// ReportEntryNotes reports notes after filtering entries by destination.
func (s *Session) ReportEntryNotes(entries []spec.Entry, report func([]spec.Entry)) {
	s.DeferEntryNotes(func(visible func(spec.Entry) bool) {
		if slices.ContainsFunc(entries, func(entry spec.Entry) bool { return !visible(entry) }) {
			entries = slices.DeleteFunc(slices.Clone(entries), func(entry spec.Entry) bool { return !visible(entry) })
		}
		report(entries)
	})
}

func (s *Session) reportEntryCoverage(entries []spec.Entry, mode string, report func([]spec.Entry) error) error {
	if mode == OnUnsupportedError {
		return report(entries)
	}
	s.ReportEntryNotes(entries, func(entries []spec.Entry) {
		_ = report(entries)
	})
	return nil
}
