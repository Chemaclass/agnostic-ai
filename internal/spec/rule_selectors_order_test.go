package spec

import "testing"

// The order of a rule's patterns changes nothing about what it matches,
// so the same patterns in another order are no conflict.
func TestPathsConflictGlobs_IgnoresOrderAndRepeats(t *testing.T) {
	t.Parallel()
	rule := func(paths, globs any) Entry {
		return Entry{Kind: KindRule, Meta: map[string]any{"paths": paths, "globs": globs}}
	}
	if rule([]any{"*.go", "*.mod"}, []any{"*.mod", "*.go", "*.go"}).PathsConflictGlobs() {
		t.Error("the same patterns in another order were reported as a conflict")
	}
	if !rule([]any{"*.go"}, []any{"*.go", "*.mod"}).PathsConflictGlobs() {
		t.Error("different patterns were not reported")
	}
}
