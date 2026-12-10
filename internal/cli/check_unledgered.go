package cli

import (
	"io"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/chemaclass/agnostic-ai/internal/adapters"
	"github.com/chemaclass/agnostic-ai/internal/adapters/header"
	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/projectfs"
)

// headerProbeBytes bounds how much of a tracked file the ledger-less scan
// reads. The header sits on the first lines, below frontmatter at most.
const headerProbeBytes = 8 << 10

// ledgerMissing reports whether no sync has written `.sync-state`. A
// ledger that cannot be read is still a record of what sync wrote, so it
// does not send the leftover scan to git-tracked files (#1334). One that
// does not parse, as a full disk or a stop mid-write leaves it, records
// nothing, so it counts as missing. `import` and `use` write the
// file too, with no sync time, to keep their own records; that is no
// ledger either.
func ledgerMissing(root string) bool {
	return readLedger(root).missing()
}

// unledgeredReport lists the leftovers no ledger proves sync wrote. With
// no `.sync-state` (deleted, or a fresh checkout of a repo that commits
// its generated files), the candidates are the git-tracked files (#1334);
// otherwise, the ones a sync run without a ledger recorded (#1354). A
// candidate counts while it is stranded, sits where a configured target
// writes, and has proof sync wrote it: the provenance header, its sum in
// the output manifest, or, with no ledger, the bytes the last commit's
// specs render. One in a tool directory or a root dotfile goes to
// Leftover, which `doctor --fix` removes; a headerless one carries its
// sum in proven for that removal. A scope document such as a nested
// AGENTS.md may be a copy or a vendored file, so it goes to Orphaned for
// the user to delete, and so does a headerless JSON file only an older
// commit's render proves. Sync removes neither. Outside a git work tree
// the scan finds nothing.
func unledgeredReport(cfg *config.Config, emitted map[string]bool, state syncStateFile, missing bool, stranded func(string) bool) driftReport {
	rep := driftReport{Target: unledgeredReportTarget}
	candidates := state.Unledgered
	if missing {
		tracked, ok := trackedFiles(".")
		if !ok {
			rep.Unledgered = true
			return rep
		}
		candidates = tracked
	}
	loc := newOutputLocations(cfg, emitted)
	history := &historyRenderer{sources: configuredSources(cfg)}
	manifest := readOutputManifest()
	headRendered := func(p string) bool {
		return missing && history.provesAtHEAD(p)
	}

	for _, p := range candidates {
		where := loc.holds(filepath.ToSlash(p))
		if where == noLocation || !stranded(p) {
			continue
		}
		if !ownedWithoutLedger(p) {
			data, err := projectfs.ReadWhole(p)
			if err != nil {
				continue
			}
			sum := adapters.ContentSum(string(data))
			if listed := manifest[filepath.ToSlash(p)]; listed == "" || listed != sum {
				if !headRendered(p) {
					if missing && history.proves(p) {
						rep.Orphaned = append(rep.Orphaned, p)
					}
					continue
				}
			}
			if rep.proven == nil {
				rep.proven = map[string]string{}
			}
			rep.proven[p] = sum
		}
		if where == toolLocation {
			rep.Leftover = append(rep.Leftover, p)
		} else {
			rep.Orphaned = append(rep.Orphaned, p)
		}
	}
	rep.Unledgered = missing || rep.hasDrift()
	return rep
}

// strandedOutput reports whether a path is a regular file that sync no
// longer emits and no other rule claims: not an entry point, not a kept
// orphan, not user-owned, and not under a linked folder.
func strandedOutput(cfg *config.Config, emitted map[string]bool, state syncStateFile) func(string) bool {
	if noTargetsKept(cfg) {
		return func(string) bool { return false }
	}
	return strandedFile(cfg, emitted, state)
}

// strandedFile is strandedOutput without the empty targets guard, for
// a run that removes every generated file.
func strandedFile(cfg *config.Config, emitted map[string]bool, state syncStateFile) func(string) bool {
	skip := map[string]bool{}
	for _, p := range entryPointPaths(cfg, cfg.Targets) {
		skip[p] = true
	}
	// An orphan the sweep kept for an edit is removed once it again
	// holds what sync wrote.
	for _, p := range state.Orphans {
		if !provenGenerated(p, state.OutputSums[p]) {
			skip[p] = true
		}
	}
	return func(p string) bool {
		if emitted[p] || skip[p] || cfg.IsUnmanaged(p) || underSymlinkedDir(p) {
			return false
		}
		fi, err := os.Lstat(p)
		return err == nil && fi.Mode().IsRegular()
	}
}

// outputLocation is where a configured target could have written a file.
type outputLocation int

const (
	noLocation outputLocation = iota
	toolLocation
	scopeLocation
)

// ownedWithoutLedger reports whether path opens with the provenance header
// where the emitters write it. With no ledger there is no recorded sum, so
// this header is the only proof sync wrote the file. Only a bounded prefix
// is read.
func ownedWithoutLedger(path string) bool {
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	defer func() { _ = f.Close() }()
	head, err := io.ReadAll(io.LimitReader(f, headerProbeBytes))
	return err == nil && header.Leads(path, string(head))
}

// outputLocations are the places the configured targets write: tool
// directories and files, and the documents a scoped rule or review puts
// inside a project directory.
type outputLocations struct {
	dirs   []string
	files  map[string]bool
	scoped []string
	// nested caches whether a directory holds its own agnostic-ai project.
	nested map[string]bool
}

func newOutputLocations(cfg *config.Config, emitted map[string]bool) *outputLocations {
	l := &outputLocations{files: map[string]bool{}, nested: map[string]bool{}}
	for p := range emitted {
		// Every default tool dir is a dot-dir; a first segment without the
		// dot is a scope, a project directory holding the user's files.
		if top, _, nested := strings.Cut(filepath.ToSlash(p), "/"); nested && strings.HasPrefix(top, ".") {
			l.addDir(top)
		}
	}
	for _, t := range cfg.Targets {
		for _, a := range adapters.NativeArtifactsFor(t, cfg) {
			loc := strings.TrimPrefix(filepath.ToSlash(a.Location), "./")
			if strings.HasSuffix(loc, "/") {
				l.addDir(loc)
				continue
			}
			l.files[loc] = true
			l.addDir(path.Dir(loc))
		}
		l.scoped = append(l.scoped, adapters.ScopedDocuments(cfg, t)...)
	}
	dirs := configuredOutputDirs(cfg)
	for _, d := range append(dirs.roots, dirs.leaves...) {
		l.addDir(d)
	}
	return l
}

func (l *outputLocations) addDir(dir string) {
	dir = strings.Trim(dir, "/")
	if dir == "" || dir == "." || dir == defaultBaseDir {
		return
	}
	if slices.Contains(l.dirs, dir) {
		return
	}
	l.dirs = append(l.dirs, dir)
}

// holds reports where a configured target could have written p, a
// slash-separated path from the project root. Sources and fixture trees
// are never outputs: a Go `testdata` tree or a nested project's own tree
// copies real outputs byte for byte, so their paths are left out.
func (l *outputLocations) holds(p string) outputLocation {
	if strings.HasPrefix(p, defaultBaseDir+"/") || p == config.ConfigFileName || p == config.LegacyConfigFileName {
		return noLocation
	}
	if slices.Contains(strings.Split(path.Dir(p), "/"), "testdata") {
		return noLocation
	}
	if l.inNestedProject(p) {
		return noLocation
	}
	if !strings.Contains(p, "/") && strings.HasPrefix(p, ".") || l.files[p] {
		return toolLocation
	}
	for _, d := range l.dirs {
		if strings.HasPrefix(p, d+"/") {
			return toolLocation
		}
	}
	for _, doc := range l.scoped {
		if p == doc || strings.HasSuffix(p, "/"+doc) {
			return scopeLocation
		}
	}
	return noLocation
}

// inNestedProject reports whether a directory between the project root
// and p holds its own agnostic-ai config or source dir.
func (l *outputLocations) inNestedProject(p string) bool {
	for dir := path.Dir(p); dir != "." && dir != "/"; dir = path.Dir(dir) {
		nested, seen := l.nested[dir]
		if !seen {
			nested = projectfs.FileExists(filepath.Join(filepath.FromSlash(dir), config.ConfigFileName)) ||
				projectfs.FileExists(filepath.Join(filepath.FromSlash(dir), config.LegacyConfigFileName)) ||
				projectfs.FileExists(filepath.Join(filepath.FromSlash(dir), defaultBaseDir))
			l.nested[dir] = nested
		}
		if nested {
			return true
		}
	}
	return false
}

// maxHistoryRenders bounds how many past commits one ledger-free scan
// renders to prove headerless JSON outputs.
const maxHistoryRenders = 8

// historyRenderer proves a headerless JSON file sync wrote by rendering
// the specs at the last commit that changed it: a file that still holds
// exactly what that commit rendered is generated, even after the spec
// behind it was deleted in a later commit. Renders are cached per commit
// and historical admissions are bounded by maxHistoryRenders.
type historyRenderer struct {
	sources              []string
	toplevel             string
	prefix               string
	ready                bool
	head                 string
	renders              map[string]map[string]string
	admitted             map[string]bool
	absentDefaultOutputs map[string]bool
}

func (h *historyRenderer) prepare() bool {
	if !h.ready {
		h.ready = true
		h.renders = map[string]map[string]string{}
		h.admitted = map[string]bool{}
		top, err := gitOutput(".", nil, "rev-parse", "--show-toplevel")
		if err != nil {
			return false
		}
		prefix, err := gitOutput(".", nil, "rev-parse", "--show-prefix")
		if err != nil {
			return false
		}
		head, err := gitOutput(".", nil, "rev-parse", "--verify", "--quiet", "HEAD^{commit}")
		if err != nil {
			return false
		}
		h.toplevel, h.prefix, h.head = strings.TrimSpace(top), strings.TrimSpace(prefix), strings.TrimSpace(head)
	}
	return h.toplevel != "" && h.head != ""
}

func (h *historyRenderer) provesAtHEAD(p string) bool {
	return h.prepare() && h.pathMatches(h.head, p)
}

func (h *historyRenderer) proves(p string) bool {
	if filepath.Ext(p) != ".json" || !h.prepare() {
		return false
	}
	commit, ok := runGit(".", "log", "-1", "--format=%H", h.head, "--", p)
	if commit = strings.TrimSpace(commit); !ok || commit == "" {
		return false
	}
	if !h.admitted[commit] {
		if len(h.admitted) >= maxHistoryRenders {
			return false
		}
		h.admitted[commit] = true
	}
	return h.pathMatches(commit, p)
}

func (h *historyRenderer) rendered(commit string) map[string]string {
	rendered, seen := h.renders[commit]
	if !seen {
		rendered = h.render(commit)
		h.renders[commit] = rendered
	}
	return rendered
}

func renderedContentMatches(rendered map[string]string, p string) bool {
	content, ok := rendered[filepath.ToSlash(p)]
	if !ok {
		return false
	}
	data, err := projectfs.ReadWhole(p)
	return err == nil && string(data) == content
}

func (h *historyRenderer) render(commit string) map[string]string {
	scratch, err := os.MkdirTemp("", "agnostic-ai-history-")
	if err != nil {
		return nil
	}
	defer func() { _ = os.RemoveAll(scratch) }()
	out, err := renderRef(h.toplevel, h.prefix, commit, filepath.Join(scratch, "tree"), h.sources)
	if err != nil {
		return nil
	}
	return out
}

// provenGenerated reports whether the file at path still carries the
// provenance header or the bytes whose sum the ledger recorded.
func provenGenerated(path, sum string) bool {
	data, err := projectfs.ReadWhole(path)
	if err != nil {
		return false
	}
	return header.Has(string(data)) || sum != "" && adapters.MatchesSum(data, sum)
}
