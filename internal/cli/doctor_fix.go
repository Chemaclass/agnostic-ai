package cli

import (
	"errors"
	"fmt"
	"os"
	"slices"

	"github.com/chemaclass/agnostic-ai/internal/adapters"
	"github.com/chemaclass/agnostic-ai/internal/english"
	"github.com/chemaclass/agnostic-ai/internal/ledger"
	"github.com/chemaclass/agnostic-ai/internal/projectfs"
)

// fixDrift writes the captured content for every missing, stale, or
// edited file in reports, after the removals that stand in their way, and
// removes the leftovers the next sync would sweep. Files in sync are left
// untouched. The sums of the files it writes go into the ledger, as a
// sync records them. Returns the number of files written or removed.
func fixDrift(reports []driftReport, backup bool, outputs ...runOutput) (int, error) {
	out := selectOutput(outputs)
	sess := newProjectSession(out.Notes)
	if backup {
		sess.SetBackup(true)
		defer sess.SetBackup(false)
	}
	// Save hand edits as <path>.bak, as sync does, so --fix loses none.
	// Merged files keep the user's keys by merging, so sync backs none of
	// them up; they go through a session without the guard.
	prior := readStateFile(".")
	editGuardFor(false, prior).apply(sess)
	merged := newProjectSession(out.Notes)
	if backup {
		merged.SetBackup(true)
		defer merged.SetBackup(false)
	}
	fixed := map[string]string{}
	releasedMerged := map[string]*ledger.MergedOutput{}
	fixedMerged := map[string]ledger.MergedOutput{}
	defer func() {
		if err := errors.Join(recordOutputSums(".", fixed), recordBackups(".", syncBackups(prior.Backups, append(sess.Backups(), merged.Backups()...))), recordMergedFixes(".", fixedMerged, fixed), recordMergedRelease(".", releasedMerged)); err != nil {
			_, _ = fmt.Fprintf(out.Err, "! state file: %v\n", err)
		}
	}()
	written := 0
	for i := range reports {
		r := reports[i]
		if !r.hasDrift() {
			continue
		}
		for _, rm := range r.Blocking {
			if _, err := sess.RemoveOwned(rm.Path, rm.Sum, false); err != nil {
				return written, err
			}
		}
		for _, f := range append(append([]adapters.CapturedFile{}, r.Missing...), r.changed()...) {
			created := !projectfs.FileExists(f.Path)
			writer := sess
			if f.Merged {
				writer = merged
			}
			write := writer.WriteFile
			if f.GeneratedOnly {
				write = writer.WriteGeneratedFile
			}
			if err := write(f.Path, f.Content, false); err != nil {
				return written, err
			}
			if slices.Contains(sess.BackupBlockedEdits(), f.Path) {
				continue
			}
			fixed[f.Path] = adapters.ContentSum(f.Content)
			if f.Merged {
				fixedMerged[f.Path] = ledger.MergedOutput{Keys: f.Keys, Released: f.Released, Created: created, WroteMerge: true}
			} else {
				fixedMerged[f.Path] = ledger.MergedOutput{WroteWhole: true}
			}
			written++
		}
		if len(r.Leftover) == 0 {
			continue
		}
		// The same ownership guard as the orphan sweep in sync. With no
		// ledger, a mention of the marker is no proof: RemoveOwned would
		// take one, so the header must still open the file.
		state := readStateFile(".")
		sums := state.OutputSums
		unledgered := r.Unledgered || ledgerMissing(".")
		pruned := map[string]bool{}
		for _, p := range r.Leftover {
			m, merged := state.Merged[p]
			// A merged file sync cannot fully release stays, and the run
			// reports it, so doctor does not pass while check still fails.
			if !unledgered && (m.Unrecorded || !merged && unrecordedMergedCandidate(state, p)) {
				reports[i].Orphaned = append(reports[i].Orphaned, p)
				continue
			}
			if merged && !unledgered {
				result, edited, err := sess.ReleaseMerged(p, m.Keys, m.Created, false, false)
				if err != nil {
					return written, err
				}
				switch result {
				case adapters.MergedRemoved:
					pruneAncestorDirs(p, pruned)
					written++
					releasedMerged[p] = nil
				case adapters.MergedStripped:
					written++
					releasedMerged[p] = nil
				case adapters.MergedUnchanged:
					releasedMerged[p] = nil
				case adapters.MergedEdited:
					written++
					releasedMerged[p] = &ledger.MergedOutput{Keys: edited, Created: m.Created}
					reports[i].Orphaned = append(reports[i].Orphaned, p)
				case adapters.MergedKept:
					reports[i].Orphaned = append(reports[i].Orphaned, p)
				}
				continue
			}
			sum := sums[p]
			if unledgered && !ledger.OwnedWithoutLedger(p) {
				if sum = r.proven[p]; sum == "" {
					continue
				}
			}
			removed, err := sess.RemoveOwned(p, sum, false)
			if err != nil {
				return written, err
			}
			if removed {
				pruneAncestorDirs(p, pruned)
				written++
			}
		}
	}
	for _, p := range sessionPaths([]*adapters.Session{sess}, (*adapters.Session).RemovedEdits) {
		out.Summaryf("%s removed a hand edit to %s (saved as %s.bak); move the edit into .agnostic-ai/\n", out.Bang(), p, p)
	}
	for _, p := range sessionPaths([]*adapters.Session{sess}, (*adapters.Session).OverwroteEdits) {
		out.Summaryf("%s overwrote a hand edit to %s (saved as %s.bak); move the edit into .agnostic-ai/\n", out.Bang(), p, p)
	}
	if blocked := sessionPaths([]*adapters.Session{sess}, (*adapters.Session).BackupBlockedEdits); len(blocked) > 0 {
		for _, p := range blocked {
			_, _ = fmt.Fprintf(out.Err, "%s kept a hand edit to %s: %s.bak already holds an earlier one; move both into .agnostic-ai/, then delete the .bak\n", out.Bang(), p, p)
		}
		return written, fmt.Errorf("kept %d hand-edited file%s whose .bak already exists", len(blocked), english.Plural(len(blocked)))
	}
	return written, nil
}

// recordBackups stores the backups in the state file, so import can tell
// a backup doctor --fix made from a skill's own asset, as for sync.
func recordBackups(projectRoot string, backups map[string]string) error {
	if len(backups) == 0 {
		return nil
	}
	p := ledger.StateFilePath(projectRoot)
	data, err := os.ReadFile(p)
	if err != nil {
		return nil
	}
	s, err := ledgerReader().DecodeLedger(projectRoot, p, data)
	if newer := new(ledger.NewerLedgerError); errors.As(err, &newer) {
		return err
	}
	if err != nil {
		return nil
	}
	s.Backups = backups
	return replaceStateFile(projectRoot, s)
}
