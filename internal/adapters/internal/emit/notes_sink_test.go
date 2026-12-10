package emit

import (
	"bytes"
	"io"
	"strings"
	"sync"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/spec"
)

func TestNotes_SessionsKeepOperationDiagnosticsSeparate(t *testing.T) {
	t.Parallel()
	var output bytes.Buffer
	visible := NewNotes(&output)
	quiet := NewNotes(io.Discard)
	entries := spec.Bundle{Rules: []spec.Entry{{Kind: spec.KindRule, Name: "example"}}}

	var wg sync.WaitGroup
	for _, operation := range []struct {
		target string
		notes  *Notes
	}{
		{target: "first", notes: visible},
		{target: "second", notes: visible},
		{target: "quiet", notes: quiet},
	} {
		wg.Go(func() {
			sess := NewSession(operation.notes)
			if err := ReportUnsupported(Capabilities{Target: operation.target}, entries, OnUnsupportedWarn, sess); err != nil {
				t.Errorf("%s: %v", operation.target, err)
			}
			sess.Notes().Warnf("direct warning for %s\n", operation.target)
			sess.Notes().Project("project for " + operation.target)
			sess.Notes().EntryOmitted(operation.target, spec.KindRule, "example")
		})
	}
	wg.Wait()

	visible.OrderBufferedDropsByTarget([]string{"second", "first"})
	warnings := visible.PendingCapabilityWarnings()
	if len(warnings) != 2 || warnings[0].Target != "second" || warnings[1].Target != "first" {
		t.Errorf("visible warnings = %+v", warnings)
	}
	if warnings := quiet.PendingCapabilityWarnings(); len(warnings) != 1 || warnings[0].Target != "quiet" {
		t.Errorf("quiet warnings = %+v", warnings)
	}
	if !quiet.OmittedEntry("quiet", spec.KindRule, "example") || visible.OmittedEntry("quiet", spec.KindRule, "example") {
		t.Error("omissions did not stay with the operation")
	}

	quiet.FlushCapabilityWarnings()
	quiet.FlushCoverageNotes()
	visible.FlushCapabilityWarnings()
	visible.FlushCoverageNotes()
	if got := output.String(); !strings.Contains(got, "unsupported by second, first") ||
		!strings.Contains(got, "project for first") ||
		!strings.Contains(got, "project for second") ||
		!strings.Contains(got, "direct warning for first") ||
		!strings.Contains(got, "direct warning for second") ||
		strings.Contains(got, "for quiet") {
		t.Errorf("visible output = %q", got)
	}
}

func newTestNotes() (*Notes, *bytes.Buffer) {
	buf := &bytes.Buffer{}
	return NewNotes(buf), buf
}
