package cli

import (
	"maps"
	"slices"

	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/ledger"
)

// leftoverRowName names, in the plan and the check, the files sync no
// longer generates that no single configured target can claim. The user
// docs explain it; "ledger" is an internal word.
const leftoverRowName = "no longer generated"

// leftoverOwners maps each path to the target that wrote it, as the last
// sync recorded (syncStateFile.OutputTargets), when that is exactly one
// target still configured. A shared file, one whose writer left targets,
// and one a ledger from before the record lists get no owner.
func leftoverOwners(cfg *config.Config, state ledger.SyncStateFile, paths []string) map[string]string {
	owners := map[string]string{}
	for _, p := range paths {
		if writers := state.OutputTargets[p]; len(writers) == 1 && slices.Contains(cfg.Targets, writers[0]) {
			owners[p] = writers[0]
		}
	}
	return owners
}

// leftoversByOwner returns reports for printing, with each file of the
// ledger report counted on the target that wrote it (leftoverOwners), and
// the rest under leftoverRowName. JSON and --fix keep the reports as built:
// a report gets copies of its lists before its first change.
func leftoversByOwner(reports []driftReport) []driftReport {
	out := slices.Clone(reports)
	copied := map[int]bool{}
	// dest returns the report owner's files move to, with its lists and
	// path notes copied the first time, or nil for no owner.
	dest := func(owners map[string]string, p string) *driftReport {
		owner, ok := owners[p]
		if !ok {
			return nil
		}
		j := slices.IndexFunc(out, func(r driftReport) bool { return r.Target == owner })
		if j < 0 {
			return nil
		}
		if !copied[j] {
			copied[j] = true
			r := &out[j]
			r.Leftover, r.Stale, r.Orphaned = slices.Clone(r.Leftover), slices.Clone(r.Stale), slices.Clone(r.Orphaned)
			r.releasedMerged, r.lineEndings = maps.Clone(r.releasedMerged), maps.Clone(r.lineEndings)
		}
		return &out[j]
	}
	for i := range out {
		if out[i].Target != ledgerReport || out[i].Unledgered {
			continue
		}
		src := out[i]
		rest := src
		rest.Target = leftoverRowName
		rest.Leftover, rest.Stale, rest.Orphaned = nil, nil, nil
		for _, p := range src.Leftover {
			if d := dest(src.owners, p); d != nil {
				d.Leftover = append(d.Leftover, p)
				continue
			}
			rest.Leftover = append(rest.Leftover, p)
		}
		for _, f := range src.Stale {
			d := dest(src.owners, f.Path)
			if d == nil {
				rest.Stale = append(rest.Stale, f)
				continue
			}
			d.Stale = append(d.Stale, f)
			// The notes printed beside the path move with it.
			if src.releasedMerged[f.Path] {
				d.releasedMerged = setPathFlag(d.releasedMerged, f.Path)
			}
			if src.lineEndings[f.Path] {
				d.lineEndings = setPathFlag(d.lineEndings, f.Path)
			}
		}
		for _, p := range src.Orphaned {
			if d := dest(src.owners, p); d != nil {
				d.Orphaned = append(d.Orphaned, p)
				continue
			}
			rest.Orphaned = append(rest.Orphaned, p)
		}
		out[i] = rest
	}
	return slices.DeleteFunc(out, func(r driftReport) bool {
		return r.Target == leftoverRowName && !r.hasDrift()
	})
}

// setPathFlag sets path in flags, a map the caller owns, making it when
// nil.
func setPathFlag(flags map[string]bool, path string) map[string]bool {
	if flags == nil {
		flags = map[string]bool{}
	}
	flags[path] = true
	return flags
}
