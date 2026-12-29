package cli

import (
	"fmt"
	"io"
	"maps"
	"slices"

	"github.com/spf13/cobra"

	"github.com/chemaclass/agnostic-ai/internal/adapters"
	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/english"
	"github.com/chemaclass/agnostic-ai/internal/errs"
	"github.com/chemaclass/agnostic-ai/internal/spec"
	"github.com/chemaclass/agnostic-ai/internal/suggest"
	"github.com/chemaclass/agnostic-ai/internal/term"
)

// applyCoverageAccept takes the notes coverage.accept matches out of the
// buffers and returns them. With coverage.fail-on-notes it also returns
// an error when a note that names a target is still buffered.
func applyCoverageAccept(cfg *config.Config, targets []string, outputs ...runOutput) ([]adapters.AcceptedNote, error) {
	notes := selectOutput(outputs).Notes
	notes.OrderBufferedDropsByTarget(targets)
	accepted, _ := notes.AcceptCoverageNotes(cfg.Coverage.Accept)
	if !cfg.Coverage.FailOnNotes {
		return accepted, nil
	}
	if n := notes.PendingTargetCoverageNotesCount(); n > 0 {
		return accepted, fmt.Errorf("coverage.fail-on-notes: %d coverage note%s not accepted; fix the spec, or list the note under coverage.accept in agnostic-ai.yaml with a reason", n, english.Plural(n))
	}
	return accepted, nil
}

// flushFailedCoverageNotes prints the notes that failed
// coverage.fail-on-notes. Under -q they still go to stderr, so the
// failure names them.
func flushFailedCoverageNotes(outputs ...runOutput) {
	out := selectOutput(outputs)
	switch {
	case out.Verbosity < levelDefault:
		out.Notes.FlushCoverageNotesTo(out.Err)
	case out.Warn != nil:
		out.Notes.FlushCoverageNotesTo(out.Warn)
	default:
		out.Notes.FlushCoverageNotes()
	}
}

// checkCoverageNotes applies coverage.fail-on-notes to the notes a
// capture-only run (check, plan, dry-run JSON) buffered, and returns the
// warnings and notes left for its JSON output. On failure it prints all
// notes. Human-readable plans and checks show notes marked for previews.
func checkCoverageNotes(cfg *config.Config, targets []string, showPreviewNotes bool, outputs ...runOutput) (syncDrops, error) {
	out := selectOutput(outputs)
	_, err := applyCoverageAccept(cfg, targets, out)
	drops := pendingSyncDrops(out.Notes)
	if err != nil {
		flushFailedCoverageNotes(out)
	} else if showPreviewNotes {
		for _, note := range out.Notes.PendingCoverageNotes() {
			if note.ShowInPreview {
				out.Notes.Warnf("  note: %s\n", term.Printable(note.Message))
			}
		}
	}
	resetDrops(out)
	return drops, err
}

func resetDrops(out runOutput) {
	notes := out.Notes
	notes.ResetCoverageNotes()
	notes.ResetCapabilityWarnings()
}

// validateCoverageTargets rejects a coverage.accept target that is neither
// a built-in adapter nor listed in targets, where an external adapter
// would be named.
func validateCoverageTargets(cfg *config.Config) error {
	known := adapters.Names()
	for i, a := range cfg.Coverage.Accept {
		for _, t := range a.Target {
			if slices.Contains(known, t) || slices.Contains(cfg.Targets, t) {
				continue
			}
			if err := config.ClosedTargetError(fmt.Sprintf("%s: coverage.accept[%d]", config.ConfigFileName, i), t, "remove "+t+" from this entry"); err != nil {
				return err
			}
			if s := suggest.Name(t, known); s != "" {
				return errs.Coded(errs.CodeConfigDecode, "%s: coverage.accept[%d]: unknown target %q (did you mean %s?)", config.ConfigFileName, i, t, s)
			}
			return errs.Coded(errs.CodeConfigDecode, "%s: coverage.accept[%d]: unknown target %q", config.ConfigFileName, i, t)
		}
	}
	return nil
}

// coverageMatch is what emitting every target in memory says about
// coverage.accept.
type coverageMatch struct {
	accepted  int
	unmatched []config.CoverageAccept
	// failed names each target whose emission failed, so its entries
	// cannot be checked.
	failed map[string]error
}

// matchCoverageAccept emits every target in memory and matches the notes
// they raise against coverage.accept. An entry's targets outside targets
// are not emitted, so they never count as unmatched. The policy is forced to warn so a
// note that on-unsupported: error turns into a failure is still raised.
// A target that fails to resolve or emit is recorded and skipped.
func matchCoverageAccept(cfg *config.Config, b spec.Bundle, targets []string) coverageMatch {
	var m coverageMatch
	if len(cfg.Coverage.Accept) == 0 {
		return m
	}
	notes := adapters.NewNotes(io.Discard)
	view := *cfg
	view.OnUnsupported = "warn"
	sess := newProjectSession(notes)
	for _, t := range targets {
		adapter, err := adapters.Resolve(t)
		if err == nil {
			_, err = captureAdapterFiles(sess, adapter, b, &view)
		}
		if err != nil {
			if m.failed == nil {
				m.failed = map[string]error{}
			}
			m.failed[t] = err
		}
	}
	notes.OrderBufferedDropsByTarget(targets)
	accepted, unmatched := notes.AcceptCoverageNotes(cfg.Coverage.Accept)
	m.accepted = len(accepted)
	for _, a := range unmatched {
		a.Target = slices.DeleteFunc(a.Target, func(t string) bool { return m.failed[t] != nil || !slices.Contains(targets, t) })
		if len(a.Target) > 0 {
			m.unmatched = append(m.unmatched, a)
		}
	}
	return m
}

// lintCoverageAccept flags a coverage.accept entry that matches no note
// (LINT024, warn), so an entry goes stale visibly once a target starts
// supporting the field. A target that fails to emit gets a finding of
// its own instead.
func lintCoverageAccept(m coverageMatch) []lintFinding {
	var findings []lintFinding
	for _, a := range m.unmatched {
		findings = append(findings, lintFinding{
			Code:     "LINT024",
			Severity: lintWarn,
			Path:     config.ConfigFileName,
			Message:  fmt.Sprintf("coverage.accept entry %s matches no coverage note; remove it", a),
		})
	}
	failed := slices.Sorted(maps.Keys(m.failed))
	for _, t := range failed {
		if linkRefused(m.failed[t]) {
			// LINT053 reports the refused file.
			continue
		}
		findings = append(findings, lintFinding{
			Code:     "LINT024",
			Severity: lintWarn,
			Path:     config.ConfigFileName,
			Message:  fmt.Sprintf("coverage.accept entries for %s were not checked: %v", t, m.failed[t]),
		})
	}
	return findings
}

// reportAcceptedCoverageNotes prints how many coverage notes
// coverage.accept hides from sync. Silent when the project accepts none.
func reportAcceptedCoverageNotes(cmd *cobra.Command, cfg *config.Config, accepted int) {
	if len(cfg.Coverage.Accept) == 0 {
		return
	}
	cmd.Println()
	cmd.Println("Coverage notes:")
	cmd.Printf("  %d accepted (sync -vv lists them)\n", accepted)
}
