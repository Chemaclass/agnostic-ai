package cli

import (
	"maps"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/chemaclass/agnostic-ai/internal/adapters"
	"github.com/chemaclass/agnostic-ai/internal/config"
)

// leftoverRowName names, in the plan and the check, the files sync no
// longer generates that no single configured target can claim. The user
// docs explain it; "ledger" is an internal word.
const leftoverRowName = "no longer generated"

// leftoverOwners maps each path to the one configured target that writes
// where it sits. The ledger does not record which target wrote a file, so
// the owner comes from where each target writes: the folders of the files
// its render holds now, and the folders and files its adapter declares. A
// path inside a tool folder (a top-level dot folder) belongs to the target
// that holds its deepest folder, when only one does. A root file belongs to
// the one target that declares it. A path no target holds, one several
// hold, and a scope document such as a nested AGENTS.md get no owner.
func leftoverOwners(cfg *config.Config, reports []driftReport, paths []string) map[string]string {
	if len(paths) == 0 {
		return nil
	}
	dirs := map[string][]string{}
	files := map[string][]string{}
	hold := func(set map[string][]string, key, target string) {
		if !slices.Contains(set[key], target) {
			set[key] = append(set[key], target)
		}
	}
	holdAncestors := func(p, target string) {
		for dir := path.Dir(p); dir != "." && dir != "/"; dir = path.Dir(dir) {
			hold(dirs, dir, target)
		}
	}
	var scopeDocs []string
	for _, r := range reports {
		if !slices.Contains(cfg.Targets, r.Target) {
			continue
		}
		for _, list := range [][]adapters.CapturedFile{r.Current, r.Missing, r.Stale, r.Edited} {
			for _, f := range list {
				holdAncestors(slashPath(f.Path), r.Target)
			}
		}
	}
	for _, t := range cfg.Targets {
		for _, a := range adapters.NativeArtifactsFor(t, cfg) {
			loc := slashPath(a.Location)
			if strings.HasSuffix(filepath.ToSlash(a.Location), "/") {
				hold(dirs, loc, t)
				holdAncestors(loc, t)
				continue
			}
			hold(files, loc, t)
			holdAncestors(loc, t)
		}
		for _, doc := range adapters.ScopedDocuments(cfg, t) {
			scopeDocs = append(scopeDocs, path.Base(slashPath(doc)))
		}
	}
	owners := map[string]string{}
	for _, p := range paths {
		key := slashPath(p)
		if slices.Contains(scopeDocs, path.Base(key)) {
			continue
		}
		if owner := files[key]; len(owner) == 1 {
			owners[p] = owner[0]
			continue
		}
		top, _, nested := strings.Cut(key, "/")
		if !nested || !strings.HasPrefix(top, ".") {
			continue
		}
		for dir := path.Dir(key); dir != "." && dir != "/"; dir = path.Dir(dir) {
			if held := dirs[dir]; len(held) > 0 {
				if len(held) == 1 {
					owners[p] = held[0]
				}
				break
			}
		}
	}
	return owners
}

// withPathFlag returns a copy of flags with path set, or flags itself when
// on is false, so the map of the report it came from stays as it was.
func withPathFlag(flags map[string]bool, path string, on bool) map[string]bool {
	if !on {
		return flags
	}
	out := maps.Clone(flags)
	if out == nil {
		out = map[string]bool{}
	}
	out[path] = true
	return out
}

func slashPath(p string) string {
	return strings.TrimPrefix(path.Clean(filepath.ToSlash(p)), "./")
}

// leftoversByOwner returns reports for printing, with each file of the
// ledger report counted on the target that wrote it (leftoverOwners), and
// the rest under leftoverRowName. JSON and --fix keep the reports as built.
func leftoversByOwner(reports []driftReport) []driftReport {
	out := slices.Clone(reports)
	for i := range out {
		if out[i].Target != ledgerReport || out[i].Unledgered {
			continue
		}
		rest := out[i]
		rest.Target = leftoverRowName
		owned := func(p string) int {
			owner, ok := rest.owners[p]
			if !ok {
				return -1
			}
			return slices.IndexFunc(out, func(r driftReport) bool { return r.Target == owner })
		}
		rest.Leftover = nil
		for _, p := range out[i].Leftover {
			if j := owned(p); j >= 0 {
				out[j].Leftover = append(slices.Clip(out[j].Leftover), p)
				continue
			}
			rest.Leftover = append(rest.Leftover, p)
		}
		rest.Stale = nil
		for _, f := range out[i].Stale {
			if j := owned(f.Path); j >= 0 {
				out[j].Stale = append(slices.Clip(out[j].Stale), f)
				// The notes printed beside the path move with it.
				out[j].releasedMerged = withPathFlag(out[j].releasedMerged, f.Path, rest.releasedMerged[f.Path])
				out[j].lineEndings = withPathFlag(out[j].lineEndings, f.Path, rest.lineEndings[f.Path])
				continue
			}
			rest.Stale = append(rest.Stale, f)
		}
		rest.Orphaned = nil
		for _, p := range out[i].Orphaned {
			if j := owned(p); j >= 0 {
				out[j].Orphaned = append(slices.Clip(out[j].Orphaned), p)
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
