package cli

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"

	"github.com/chemaclass/agnostic-ai/internal/adapters"
	"github.com/chemaclass/agnostic-ai/internal/atomicfile"
	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/filealias"
	"github.com/chemaclass/agnostic-ai/internal/ledger"
	"github.com/chemaclass/agnostic-ai/internal/projectfs"
)

// recordLedgerWrites appends every create/update/skip path from writes
// into session in the order they were emitted, and records each path's
// content sum in written (an empty sum still marks the path as written
// this run). A hand edit --keep-edits left in place stays with the sum
// the last sync recorded, so it still reads as edited. Delete actions
// are skipped because the file no longer belongs to this sync's output
// set. Callers feed session and written to
// writeStateFile at end-of-sync so the next run knows the full prior
// output footprint and can prove ownership of header-less files.
func recordLedgerWrites(writes []adapters.WrittenFile, session *[]string, written map[string]string) {
	for _, w := range writes {
		switch w.Action {
		case "create", "update", "skip", "edited":
			if w.Sum == unledgeredMCPSum {
				continue
			}
			*session = append(*session, w.Path)
			written[w.Path] = w.Sum
		}
	}
}

// recordLedgerWriters adds target to the writers of every path writes
// ledgers (recordLedgerWrites), so the next plan and check can count a
// removal on the target that wrote it. A shared file gets every target
// whose emit wrote it.
func recordLedgerWriters(writes []adapters.WrittenFile, target string, writers map[string][]string) {
	for _, w := range writes {
		switch w.Action {
		case "create", "update", "skip", "edited":
			if w.Sum == unledgeredMCPSum || slices.Contains(writers[w.Path], target) {
				continue
			}
			writers[w.Path] = append(writers[w.Path], target)
		}
	}
}

// recordEntryPointWriters records, for each entry point writes ledgers,
// the targets that read it as its writers: the entry point pass writes
// each file once for all of them.
func recordEntryPointWriters(writes []adapters.WrittenFile, files []entryPointFile, writers map[string][]string) {
	for _, f := range files {
		i := slices.IndexFunc(writes, func(w adapters.WrittenFile) bool {
			return filepath.Clean(w.Path) == filepath.Clean(f.Path)
		})
		if i < 0 {
			continue
		}
		for _, target := range f.Readers {
			recordLedgerWriters(writes[i:i+1], target, writers)
		}
	}
}

// ledgerWriters returns the writers to store for ledger. A path a target
// wrote this run takes this run's writers. On a partial run, which
// emitted only the targets in run, the prior writers outside run stay
// too: the run cannot tell whether they still write the path. Any other
// path (another target's on a partial sync, or a kept orphan) carries its
// prior record, so it is not lost. A path with neither has no entry.
func ledgerWriters(ledger []string, writers, prior map[string][]string, run []string, coversAll bool) map[string][]string {
	out := map[string][]string{}
	for _, p := range ledger {
		targets, ok := writers[p]
		switch {
		case !ok:
			targets = prior[p]
		case !coversAll:
			targets = slices.Clone(targets)
			for _, t := range prior[p] {
				if !slices.Contains(run, t) && !slices.Contains(targets, t) {
					targets = append(targets, t)
				}
			}
		}
		if len(targets) > 0 {
			targets = slices.Clone(targets)
			slices.Sort(targets)
			out[p] = targets
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

// ledgerSums returns the content sums to store for ledger. A path written
// this run takes its fresh sum. A path not written this run (another
// target's on a partial sync, or a kept orphan) carries its prior sum so
// ownership proof is not lost.
func ledgerSums(ledger []string, written, prior map[string]string) map[string]string {
	out := map[string]string{}
	for _, p := range ledger {
		sum, ok := written[p]
		if !ok {
			sum = prior[p]
		}
		if sum != "" {
			out[p] = sum
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

// ledgerOrphans returns the orphan list to store. A full run records what
// the sweep kept. A partial run sweeps nothing, so it carries the prior
// orphans forward, minus any path this run wrote again.
func ledgerOrphans(kept, prior []string, written map[string]string, coversAll bool) []string {
	if coversAll {
		return kept
	}
	var out []string
	for _, p := range prior {
		if _, ok := written[p]; !ok {
			out = append(out, p)
		}
	}
	return out
}

// finalizeLedger returns the deterministic, deduplicated path set used
// as the new sync ledger. Callers pass the in-order session list
// collected via recordLedgerWrites.
func finalizeLedger(session []string) []string {
	seen := make(map[string]struct{}, len(session))
	out := make([]string, 0, len(session))
	for _, p := range session {
		if _, ok := seen[p]; ok {
			continue
		}
		seen[p] = struct{}{}
		out = append(out, p)
	}
	slices.Sort(out)
	return out
}

// coversAllConfiguredTargets reports whether emitted includes every
// target in configured. A sync that emits only a subset (via --only or
// --except) must not sweep the un-emitted targets' files as orphans.
func coversAllConfiguredTargets(emitted, configured []string) bool {
	set := make(map[string]struct{}, len(emitted))
	for _, t := range emitted {
		set[t] = struct{}{}
	}
	for _, t := range configured {
		if _, ok := set[t]; !ok {
			return false
		}
	}
	return true
}

// reconcilePartialLedger guards the orphan sweep against partial syncs.
// When a run emits only a subset of the configured targets, the files
// owned by the un-emitted targets are absent from the current ledger and
// sweepLedgerOrphans would delete them. Folding the prior ledger into the
// current set keeps those files on disk and turns the sweep into a no-op
// for paths this run did not own. A later full sync (one that covers
// every configured target) reconciles any genuine orphans.
//
// On a full run the ledger is returned unchanged so removed targets and
// deleted specs are still swept.
func reconcilePartialLedger(ledger, priorOutputs []string, coversAll bool) []string {
	if coversAll {
		return ledger
	}
	return finalizeLedger(slices.Concat(ledger, priorOutputs))
}

// sweepAndFinalizeLedger builds this sync's ledger from the recorded
// writes, sweeps prior outputs the run no longer emits, and returns the
// footprint to persist. Paths the sweep kept stay in the ledger with
// their prior sums so the next sync retries them and check can report
// them. Shared by the text and JSON sync paths.
//
// coversAll says the run wrote every output it would write, so a prior
// output it did not write is an orphan. A partial run keeps the prior
// outputs instead.
//
// A dry run records no writes, so the current output set is unknown and
// every prior output would look orphaned. It sweeps nothing and returns
// an empty ledger, which callers never persist on a dry run.
func sweepAndFinalizeLedger(sess *adapters.Session, prev ledger.SyncStateFile, session []string, written map[string]string, writers map[string][]string, merged map[string]ledger.MergedOutput, emitted []string, coversAll, dryRun bool) (ledger syncLedger, kept, removed, stripped []string, err error) {
	if dryRun {
		return syncLedger{}, nil, nil, nil, nil
	}
	outputs := reconcilePartialLedger(finalizeLedger(session), prev.Outputs, coversAll)
	released, removed, stripped, kept, records, err := releaseMergedOrphans(sess, prev, outputs)
	if err == nil {
		var sweptRemoved, sweptKept []string
		sweptRemoved, sweptKept, err = sweepLedgerOrphans(sess, removeMatching(prev.Outputs, released), prev.OutputSums, outputs)
		removed = append(removed, sweptRemoved...)
		kept = append(kept, sweptKept...)
	}
	orphans := ledgerOrphans(kept, prev.Orphans, written, coversAll)
	if err != nil {
		for _, path := range prev.Outputs {
			if !slices.Contains(released, path) && !slices.Contains(removed, path) && !sess.IsUnmanaged(path) {
				outputs = append(outputs, path)
			}
		}
		for _, path := range ledgerOrphans(nil, prev.Orphans, written, false) {
			if !slices.Contains(removed, path) && !sess.IsUnmanaged(path) {
				orphans = append(orphans, path)
			}
		}
	}
	outputs = finalizeLedger(append(outputs, kept...))
	return syncLedger{
		outputs: outputs,
		sums:    ledgerSums(outputs, written, prev.OutputSums),
		writers: ledgerWriters(outputs, writers, prev.OutputTargets, emitted, coversAll),
		orphans: finalizeLedger(orphans),
		merged:  ledgerMerged(outputs, merged, written, prev, records),
	}, kept, removed, stripped, err
}

// keepUnledgered records in ledger the leftovers no ledger proves sync
// wrote (unledgeredReport) and returns them for the caller to report.
// Without the record, the ledger this sync writes would hide them from
// every later check (#1354). A run that did not emit every configured
// target cannot tell another target's file from a leftover. With a prior
// ledger it carries that ledger's list forward, minus what it wrote.
// With none, it records every candidate it did not write and names none:
// a later check or full sync drops the ones a full render emits.
func keepUnledgered(cfg *config.Config, prev ledger.SyncStateFile, missing bool, ledger *syncLedger, written map[string]string, complete bool) driftReport {
	if !complete && !missing {
		for _, p := range prev.Unledgered {
			if _, ok := written[p]; !ok {
				ledger.unledgered = append(ledger.unledgered, p)
			}
		}
		return driftReport{}
	}
	emitted := make(map[string]bool, len(ledger.outputs))
	for _, p := range ledger.outputs {
		emitted[p] = true
	}
	rep := unledgeredReport(cfg, emitted, prev, missing, strandedOutput(cfg, emitted, prev))
	ledger.unledgered = finalizeLedger(append(append([]string{}, rep.Leftover...), rep.Orphaned...))
	if !complete {
		return driftReport{Target: unledgeredReportTarget}
	}
	return rep
}

// sweepLedgerOrphans removes every path the previous sync wrote but
// the current sync did not. Each candidate flows through the emit
// session's RemoveOwned: a file with the provenance header, or one whose
// bytes still match the sum recorded in priorSums, is removed. Returns
// the paths removed, and the paths kept because ownership could not be proven (a
// header-less file edited since, or one synced before sums existed).
// Kept paths are still on disk and not user-owned; callers carry them
// in the ledger and report them so the leftover never goes silent.
//
// After each successful removal, empty parent directories are pruned
// bottom-up until a non-empty ancestor (or the project root) blocks
// the walk. The project root itself is never removed.
func sweepLedgerOrphans(sess *adapters.Session, prior []string, priorSums map[string]string, current []string) (removed, kept []string, err error) {
	if len(prior) == 0 {
		return nil, nil, nil
	}
	currentSet := make(map[string]struct{}, len(current))
	var aliases filealias.Cache
	for _, p := range current {
		currentSet[p] = struct{}{}
	}
	prunedDirs := make(map[string]bool)
	for _, p := range prior {
		if _, inCurrent := currentSet[p]; inCurrent {
			continue
		}
		// Ledgered symlinks (shared-skills links) are removed as links:
		// reading through them would either hit the canonical file (and
		// delete it through the link) or dangle forever when the target
		// is already gone.
		fi, err := os.Lstat(p)
		if err == nil {
			same, matchErr := aliases.Match(p, fi, current)
			if matchErr != nil {
				return removed, kept, matchErr
			}
			if same != "" {
				continue
			}
		}
		// A ledgered link that is now a real directory (shared-skills
		// turned off, or the folder holds a user-owned file) is not an
		// orphan: its files carry their own ledger entries.
		if err == nil && fi.IsDir() {
			continue
		}
		if err == nil && fi.Mode()&os.ModeSymlink != 0 {
			if ok, err := sess.RemoveLink(p, false); err == nil && ok {
				removed = append(removed, p)
				pruneAncestorDirsWithWriter(p, prunedDirs, sess.ProjectFileAccess().Writer)
			}
			continue
		}
		// A file whose folder became a shared-skills link is not an
		// orphan: the link replaced it and carries its own ledger entry,
		// and removing through it would delete the canonical copy.
		if underSymlinkedDir(p) {
			continue
		}
		if sess.KeepsEdits() && editedSince(p, priorSums[p]) && !sess.IsUnmanaged(p) {
			kept = append(kept, p)
			continue
		}
		ok, err := sess.RemoveOwnedOrphan(p, priorSums[p])
		if err != nil {
			return removed, kept, err
		}
		switch {
		case ok:
			removed = append(removed, p)
			pruneAncestorDirsWithWriter(p, prunedDirs, sess.ProjectFileAccess().Writer)
		case projectfs.FileExists(p) && !sess.IsUnmanaged(p):
			kept = append(kept, p)
		}
	}
	return removed, kept, nil
}

// editedSince reports whether the file at path no longer holds the bytes
// whose sum the last sync recorded. No recorded sum proves no edit.
func editedSince(path, sum string) bool {
	if sum == "" {
		return false
	}
	data, err := os.ReadFile(path)
	return err == nil && !adapters.MatchesSum(data, sum)
}

// underSymlinkedDir reports whether any directory between path and the
// working directory is a link or a Windows junction.
func underSymlinkedDir(path string) bool {
	for dir := filepath.Dir(path); dir != "." && dir != "/" && dir != ""; dir = filepath.Dir(dir) {
		if projectfs.IsLink(dir) {
			return true
		}
	}
	return false
}

// pruneAncestorDirs walks from path's parent upward, removing each
// directory that is empty. Stops at the first non-empty directory and
// refuses to climb above the current working directory. Memoizes only
// the directories it removed: a directory found non-empty may empty out
// once the sweep removes its last sibling, so it must be scanned again
// (a skill folder with bundled references, #785).
func pruneAncestorDirs(path string, removed map[string]bool) {
	pruneAncestorDirsWithWriter(path, removed, atomicfile.Writer{})
}

func pruneAncestorDirsWithWriter(path string, removed map[string]bool, writer atomicfile.Writer) {
	dir := filepath.Dir(path)
	for {
		if dir == "." || dir == "/" || dir == "" {
			return
		}
		if removed[dir] {
			return
		}
		entries, err := os.ReadDir(dir)
		if err != nil {
			if errors.Is(err, fs.ErrNotExist) {
				dir = filepath.Dir(dir)
				continue
			}
			return
		}
		if len(entries) > 0 {
			return
		}
		if adapters.RefuseRemoveOutsideCopyWithWriter(dir, writer) != nil {
			return
		}
		if err := writer.Remove(dir); err != nil {
			return
		}
		removed[dir] = true
		dir = filepath.Dir(dir)
	}
}
