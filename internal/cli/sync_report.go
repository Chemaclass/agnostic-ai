package cli

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"time"

	"golang.org/x/text/unicode/norm"

	"github.com/chemaclass/agnostic-ai/internal/adapters"
	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/english"
	"github.com/chemaclass/agnostic-ai/internal/gitquery"
	"github.com/chemaclass/agnostic-ai/internal/projectfs"
	"github.com/chemaclass/agnostic-ai/internal/spec"
	"github.com/chemaclass/agnostic-ai/internal/term"
)

// configSpecKey fingerprints the merged config beside the spec entries, so
// an edit to agnostic-ai.yaml shows up as a source change too.
const configSpecKey = "config"

// reportPathsShown caps the paths listed per action at the default
// verbosity; -vv lists every path.
const reportPathsShown = 3

// syncReport collects what one sync run changed, for the closing summary.
type syncReport struct {
	created, updated, removed []string
	// deleted lists the outputs an adapter removed while it emitted. The
	// summary does not count them; the closing flush saves their folders.
	deleted []string
	// targets holds every target that created or updated a file.
	targets map[string]bool
	specs   []specChange
	// pending lists changed paths git still has to record: tracked files
	// sync modified or deleted, and new files no .gitignore rule covers.
	pending []string
	// trackedIgnored lists generated paths git both tracks and ignores: a
	// file the repo committed before it moved into the managed .gitignore
	// block. Never in pending, since re-adding it is the opposite of what
	// is needed (#1330). Untouched unless --untrack ran.
	trackedIgnored []string
	// untracked lists the paths --untrack removed from git's index this
	// run. Mutually exclusive with trackedIgnored: a path moves from one
	// to the other once removed.
	untracked []string
}

// specChange is one source spec that differs from the previous sync.
type specChange struct {
	mark  string // "+" added, "~" changed, "-" removed
	label string
}

func (r *syncReport) addWrites(target string, writes []adapters.WrittenFile) {
	for _, w := range writes {
		p := filepath.ToSlash(w.Path)
		switch w.Action {
		case "create":
			r.created = append(r.created, p)
		case "update":
			r.updated = append(r.updated, p)
		case "delete":
			r.deleted = append(r.deleted, p)
			continue
		default:
			continue
		}
		if target != "" {
			r.markTarget(target)
		}
	}
}

func (r *syncReport) markTarget(target string) {
	if r.targets == nil {
		r.targets = map[string]bool{}
	}
	r.targets[target] = true
}

// entryWritesRead returns the entry-point writes target reads. Sync writes a
// shared file such as AGENTS.md once and records it under no target, so each
// reader claims it here. Cursor writes no entry point but reads the root
// AGENTS.md another target writes.
func entryWritesRead(cfg *config.Config, target string, writes []adapters.WrittenFile, files []entryPointFile) []adapters.WrittenFile {
	root := adapters.RootInstructionsPath(cfg, target)
	var out []adapters.WrittenFile
	for _, w := range writes {
		for _, f := range files {
			if filepath.ToSlash(f.Path) == filepath.ToSlash(w.Path) && (slices.Contains(f.Readers, target) || f.Path == root) {
				out = append(out, w)
				break
			}
		}
	}
	return out
}

func (r *syncReport) changedPaths() []string {
	out := []string{}
	out = append(out, r.created...)
	out = append(out, r.updated...)
	out = append(out, r.removed...)
	return out
}

func (r *syncReport) filesChanged() int {
	return len(r.created) + len(r.updated) + len(r.removed)
}

func renderTargetRows(w io.Writer, rows []emitRow, full bool) {
	if !full {
		changed := make([]emitRow, 0, len(rows))
		for _, row := range rows {
			if row.created+row.updated > 0 {
				changed = append(changed, row)
			}
		}
		if len(changed) > 0 {
			renderTargetRows(w, changed, true)
		}
		if n := len(rows) - len(changed); n > 0 {
			_, _ = fmt.Fprintf(w, "  %d target%s had no writes\n", n, english.Plural(n))
		}
		return
	}
	width := len("Target")
	for _, row := range rows {
		if len(row.target) > width {
			width = len(row.target)
		}
	}
	_, _ = fmt.Fprintf(w, "%-*s  %7s  %7s  %9s  %s\n", width, "Target", "Created", "Updated", "Unchanged", "Time")
	for _, row := range rows {
		_, _ = fmt.Fprintf(w, "%-*s  %7d  %7d  %9d  %dms\n", width, row.target, row.created, row.updated, row.skipped, row.dur.Milliseconds())
	}
}

const untrackPullAdvice = "other clones lose these files on their next pull after this deletion is committed; run `agnostic-ai install-hook --post-checkout` there before pulling, or `agnostic-ai sync` after pulling"

// render prints the change list and the closing summary line.
func (r *syncReport) render(w io.Writer, targets int, elapsed time.Duration, verbose bool) {
	r.renderDetails(w, verbose)
	r.renderSummary(w, targets, elapsed)
}

func (r *syncReport) renderCompact(w io.Writer, targets int, elapsed time.Duration) {
	r.renderSummary(w, targets, elapsed)
	r.renderDetails(w, false)
}

func (r *syncReport) renderDetails(w io.Writer, verbose bool) {
	if len(r.specs) > 0 {
		labels := make([]string, len(r.specs))
		for i, s := range r.specs {
			labels[i] = s.mark + " " + s.label
		}
		_, _ = fmt.Fprintf(w, "  %s → %s\n", capPaths(labels, verbose), r.fanOut())
	}
	r.renderPaths(w, term.Colorize(w, "+", term.Green), r.created, verbose)
	r.renderPaths(w, term.Colorize(w, "~", term.Yellow), r.updated, verbose)
	r.renderPaths(w, term.Colorize(w, "-", term.Red), r.removed, verbose)
	if n := len(r.pending); n > 0 {
		_, _ = fmt.Fprintf(w, "  %s %d file%s to commit: %s\n", term.Bang(w), n, english.Plural(n), capPaths(r.pending, verbose))
	}
	if n := len(r.untracked); n > 0 {
		_, _ = fmt.Fprintf(w, "  %s untracked %d file%s no longer covered by git: %s\n", term.Bang(w), n, english.Plural(n), strings.Join(r.untracked, " "))
		_, _ = fmt.Fprintf(w, "  %s %s\n", term.Bang(w), untrackPullAdvice)
	}
	if n := len(r.trackedIgnored); n > 0 {
		_, _ = fmt.Fprintf(w, "  %s %d file%s tracked despite being ignored: git rm --cached %s\n", term.Bang(w), n, english.Plural(n), strings.Join(r.trackedIgnored, " "))
	}
}

func (r *syncReport) renderSummary(w io.Writer, targets int, elapsed time.Duration) {
	if r.filesChanged() == 0 {
		_, _ = fmt.Fprintf(w, "%s %d target%s up to date · %s\n", term.Tick(w), targets, english.Plural(targets), shortDuration(elapsed))
		return
	}
	parts := []string{fmt.Sprintf("synced %d target%s", targets, english.Plural(targets))}
	for _, c := range []struct {
		n    int
		verb string
	}{{len(r.created), "created"}, {len(r.updated), "updated"}, {len(r.removed), "removed"}} {
		if c.n > 0 {
			parts = append(parts, fmt.Sprintf("%d %s", c.n, c.verb))
		}
	}
	parts = append(parts, shortDuration(elapsed))
	_, _ = fmt.Fprintf(w, "%s %s\n", term.Tick(w), strings.Join(parts, " · "))
}

func (r *syncReport) fanOut() string {
	n := r.filesChanged()
	if n == 0 {
		return "no output changed"
	}
	// Removed files come from the ledger, which records no target, so a
	// target count would leave out the targets that only lost files.
	if len(r.targets) == 0 || len(r.removed) > 0 {
		return fmt.Sprintf("%d file%s", n, english.Plural(n))
	}
	return fmt.Sprintf("%d file%s in %d target%s", n, english.Plural(n), len(r.targets), english.Plural(len(r.targets)))
}

func (r *syncReport) renderPaths(w io.Writer, mark string, paths []string, verbose bool) {
	if len(paths) == 0 {
		return
	}
	if verbose {
		for _, p := range paths {
			_, _ = fmt.Fprintf(w, "  %s %s\n", mark, term.Printable(p))
		}
		return
	}
	_, _ = fmt.Fprintf(w, "  %s %s\n", mark, capPaths(paths, false))
}

// capPaths joins paths, keeping the first few at the default verbosity.
func capPaths(paths []string, verbose bool) string {
	paths = slices.Clone(paths)
	for i, p := range paths {
		paths[i] = term.Printable(p)
	}
	if verbose || len(paths) <= reportPathsShown {
		return strings.Join(paths, "  ")
	}
	return fmt.Sprintf("%s  (+%d more)", strings.Join(paths[:reportPathsShown], "  "), len(paths)-reportPathsShown)
}

// specBaseline is what a sync records of its sources: a fingerprint per
// spec, and the targets that emit it, so a spec moved to other tools reads
// as changed.
type specBaseline struct {
	sums    map[string]string
	targets map[string][]string
}

// writtenAsSkill reports whether target writes specs of kind as skills.
func writtenAsSkill(cfg *config.Config, target string, kind spec.Kind) bool {
	switch kind {
	case spec.KindAgent:
		return adapters.WritesAgentsAsSkills(cfg, target)
	case spec.KindCommand:
		return adapters.WritesCommandsAsSkills(cfg, target)
	}
	return false
}

// specSums fingerprints the merged config and each source spec a target in
// targets emits, keyed by a stable identity, so the next sync can name what
// changed since this one. A spec only other tools read, such as a built-in
// hook for a tool outside targets, is left out.
func specSums(cfg *config.Config, b spec.Bundle, targets []string) specBaseline {
	base := specBaseline{sums: map[string]string{}, targets: map[string][]string{}}
	if data, err := json.Marshal(cfg); err == nil {
		base.sums[configSpecKey] = adapters.ContentSum(string(data))
	}
	for _, target := range targets {
		adapter, err := adapters.Resolve(target)
		if err != nil {
			continue
		}
		caps := adapter.Capabilities()
		for _, e := range b.For(target).All() {
			if len(caps) > 0 && !slices.Contains(caps, e.Kind) && !writtenAsSkill(cfg, target, e.Kind) {
				continue
			}
			key := specKey(e)
			if !slices.Contains(base.targets[key], target) {
				base.targets[key] = append(base.targets[key], target)
			}
		}
	}
	for _, e := range b.All() {
		key := specKey(e)
		if _, ok := base.targets[key]; ok {
			base.sums[key] = entrySum(e)
			slices.Sort(base.targets[key])
		}
	}
	return base
}

// bundleSpecKeys lists the key of every spec in b, emitted or not.
func bundleSpecKeys(b spec.Bundle) map[string]bool {
	keys := map[string]bool{}
	for _, e := range b.All() {
		keys[specKey(e)] = true
	}
	return keys
}

func specKey(e spec.Entry) string {
	name := e.Name
	if e.Scope != "" {
		name = e.Scope + "/" + e.Name
	}
	return string(e.Kind) + " " + name
}

func entrySum(e spec.Entry) string {
	h := sha256.New()
	meta, err := json.Marshal(e.Meta)
	if err != nil {
		meta = []byte(fmt.Sprint(e.Meta))
	}
	// Key order and quoting style reach the output, so they count too.
	styles, err := json.Marshal(e.MetaStyles)
	if err != nil {
		styles = []byte(fmt.Sprint(e.MetaStyles))
	}
	_, _ = fmt.Fprintf(h, "%s\x00%s\x00%s\x00%s\x00", meta, strings.Join(e.MetaKeys, "\x01"), styles, e.Body)
	if dir := e.SkillAssetDir(); dir != "" {
		_ = spec.WalkSourceRoot(dir, func(p string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return nil
			}
			data, err := projectfs.ReadWhole(p)
			if err != nil {
				return nil
			}
			rel, _ := filepath.Rel(dir, p)
			_, _ = fmt.Fprintf(h, "%s\x00%s\x00", filepath.ToSlash(rel), data)
			return nil
		})
	}
	return hex.EncodeToString(h.Sum(nil))
}

// diffSpecSums names the specs added, changed, or removed between two
// syncs. A missing baseline (first sync, older state file) yields nothing:
// every spec would read as added, which says nothing the file list does not.
// A spec in prev.sums that no configured target emits now but still exists
// changed which tools read it, so it reads as changed. An older state file
// recorded no targets and kept every spec, so there it is not a removal.
func diffSpecSums(prev, cur specBaseline, existing map[string]bool) []specChange {
	if len(prev.sums) == 0 {
		return nil
	}
	// A changed config explains a move between targets; `~ config` says so.
	sameConfig := prev.sums[configSpecKey] == cur.sums[configSpecKey]
	var out []specChange
	for k, sum := range cur.sums {
		old, ok := prev.sums[k]
		switch {
		case !ok:
			out = append(out, specChange{mark: "+", label: k})
		case old != sum:
			out = append(out, specChange{mark: "~", label: k})
		case sameConfig && prev.targets[k] != nil && !slices.Equal(prev.targets[k], cur.targets[k]):
			out = append(out, specChange{mark: "~", label: k})
		}
	}
	for k := range prev.sums {
		if _, ok := cur.sums[k]; ok {
			continue
		}
		switch {
		case !existing[k]:
			out = append(out, specChange{mark: "-", label: k})
		case sameConfig && prev.targets[k] != nil:
			out = append(out, specChange{mark: "~", label: k})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].label < out[j].label })
	return out
}

// gitPending returns the paths among changed that git reports as modified,
// deleted, or untracked. Ignored outputs never appear, so what is left is
// what the user has to commit. Outside a git work tree, or when git is
// missing or slow, it returns nothing: the hint is a convenience.
func gitPending(root string, changed []string) []string {
	return gitPendingWithQueries(root, changed, nil)
}

func gitPendingWithQueries(root string, changed []string, queries *gitquery.Query) []string {
	if len(changed) == 0 {
		return nil
	}
	// Porcelain paths are relative to the repository root; strip the
	// project's own prefix so they match the lists above.
	prefix, ok := runGitWithQueries(root, queries, "rev-parse", "--show-prefix")
	if !ok {
		return nil
	}
	prefix = strings.TrimSpace(prefix)
	var pending []string
	for start := 0; start < len(changed); start += gitPathsPerCall {
		end := min(start+gitPathsPerCall, len(changed))
		got, ok := gitStatusPaths(root, prefix, changed[start:end], queries)
		if !ok {
			return nil
		}
		for _, p := range got {
			pending = append(pending, strings.TrimPrefix(p, prefix))
		}
	}
	slices.Sort(pending)
	return pending
}

// removeMatching returns paths without any entry also in exclude. Used to
// keep a tracked-and-ignored file out of the "files to commit" hint:
// re-adding it is the opposite of what sync --untrack is for (#1330).
func removeMatching(paths, exclude []string) []string {
	if len(exclude) == 0 {
		return paths
	}
	skip := make(map[string]struct{}, len(exclude))
	for _, p := range exclude {
		skip[p] = struct{}{}
	}
	out := make([]string, 0, len(paths))
	for _, p := range paths {
		if _, ok := skip[p]; !ok {
			out = append(out, p)
		}
	}
	return out
}

// gitPathsPerCall keeps each git invocation under the OS argument limit.
const gitPathsPerCall = 500

// gitTrackedAndIgnored returns the exact candidates Git both tracks and
// ignores. A repository can commit a file before it moves into a gitignore rule,
// typically the managed block, so the ignore has no effect until the
// index entry is removed (#1330). Outside a git work tree, or when git is
// missing or slow, it returns nothing, the same convenience contract as
// gitPending.
//
// One git call per batch of output paths made git rescan the index for
// each batch. Asking once for the top-level entries that hold outputs
// keeps one scan and keeps git out of unrelated trees such as vendor
// folders, where matching every file against every ignore rule is slow.
func gitTrackedAndIgnored(root string, candidates []string) []string {
	return gitTrackedAndIgnoredWithQueries(root, candidates, nil)
}

func gitTrackedAndIgnoredWithQueries(root string, candidates []string, queries *gitquery.Query) []string {
	want := make(map[string]struct{}, len(candidates))
	tops := map[string]struct{}{}
	for _, c := range candidates {
		// Git composes Unicode in the names it prints on macOS.
		c = norm.NFC.String(path.Clean(filepath.ToSlash(c)))
		if c == "." || c == ".." || strings.HasPrefix(c, "../") || path.IsAbs(c) {
			continue
		}
		want[c] = struct{}{}
		top, _, _ := strings.Cut(c, "/")
		tops[top] = struct{}{}
	}
	if len(want) == 0 {
		return nil
	}
	var out []string
	pathspecs := slices.Sorted(maps.Keys(tops))
	for start := 0; start < len(pathspecs); start += gitPathsPerCall {
		end := min(start+gitPathsPerCall, len(pathspecs))
		got, ok := runGitWithQueries(root, queries, append([]string{"ls-files", "-ci", "--exclude-standard", "-z", "--"}, pathspecs[start:end]...)...)
		if !ok {
			return nil
		}
		for _, p := range strings.Split(strings.TrimRight(got, "\x00"), "\x00") {
			if _, ok := want[norm.NFC.String(p)]; ok {
				out = append(out, p)
			}
		}
	}
	slices.Sort(out)
	return out
}

// gitRmCached removes paths from git's index without touching the
// working tree, batched under the OS argument limit, and returns the
// paths actually removed. `sync --untrack` uses it to stop tracking a
// file its gitignore rule already covers.
//
// `git rm --cached` validates every pathspec in one invocation before
// touching the index: a single path it cannot remove (already
// untracked, a race, a permission error) fails the whole batch with
// nothing removed. A failed batch is retried one path at a time so a
// real partial failure still removes what it can; the returned error
// names exactly the paths that could not be removed, and every path
// not in that error is in removed.
func gitRmCached(root string, paths []string) (removed []string, err error) {
	var failed []string
	for start := 0; start < len(paths); start += gitPathsPerCall {
		end := min(start+gitPathsPerCall, len(paths))
		batch := paths[start:end]
		if rmCached(root, batch) == nil {
			removed = append(removed, batch...)
			continue
		}
		for _, p := range batch {
			if rmCached(root, []string{p}) == nil {
				removed = append(removed, p)
			} else {
				failed = append(failed, p)
			}
		}
	}
	if len(failed) > 0 {
		return removed, fmt.Errorf("git rm --cached in %s: %d of %d path%s could not be untracked: %s", root, len(failed), len(paths), english.Plural(len(paths)), strings.Join(failed, " "))
	}
	return removed, nil
}

// rmCached runs one `git rm --cached` invocation over paths.
// --literal-pathspecs keeps a path holding `*`, `?`, `[`, or a leading
// `:` from being read as a glob or a magic pathspec.
func rmCached(root string, paths []string) error {
	args := append([]string{"--no-optional-locks", "--literal-pathspecs", "rm", "--cached", "--quiet", "--"}, paths...)
	cmd := exec.Command("git", gitquery.Args(args...)...)
	cmd.Dir = root
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("%w: %s", err, strings.TrimSpace(string(out)))
	}
	return nil
}

// trackedFiles lists every git-tracked file under root, relative to it:
// `git ls-files` defaults to the working directory's own subtree, so no
// prefix-stripping is needed the way gitPending needs it for `status`.
// Used as the leftover-output scan's candidate set when no ledger names
// one (#1334). Outside a git work tree, or when git is missing or slow,
// it reports not ok, the same convenience contract as gitPending.
func trackedFiles(root string) ([]string, bool) {
	out, ok := runGit(root, "ls-files", "-z")
	if !ok {
		return nil, false
	}
	var files []string
	for _, p := range strings.Split(out, "\x00") {
		if p != "" {
			files = append(files, filepath.FromSlash(p))
		}
	}
	return files, true
}

func gitStatusPaths(root, prefix string, paths []string, queries *gitquery.Query) ([]string, bool) {
	out, ok := runGitWithQueries(root, queries, append([]string{"status", "--porcelain=v1", "-z", "--untracked-files=all", "--"}, paths...)...)
	if !ok {
		return nil, false
	}
	var pending []string
	recs := strings.Split(out, "\x00")
	for i := 0; i < len(recs); i++ {
		rec := recs[i]
		if len(rec) <= 3 {
			continue
		}
		// A staged deletion of a file still on disk is `git rm --cached`
		// untracking an output the gitignore block now covers. Committing
		// that deletion is the user's own step, not sync's output to add.
		if rel, ok := strings.CutPrefix(rec[3:], prefix); ok && rec[0] == 'D' && rec[1] == ' ' && projectfs.FileExists(filepath.Join(root, filepath.FromSlash(rel))) {
			continue
		}
		pending = append(pending, rec[3:])
		// A staged rename or copy carries its source path as the next record.
		if rec[0] == 'R' || rec[0] == 'C' {
			i++
		}
	}
	return pending, true
}

// runGit runs a read-only git command in root. --no-optional-locks keeps
// status from rewriting the index, so a sync (or --watch loop) never makes
// a concurrent git add or commit fail on index.lock.
func runGit(root string, args ...string) (string, bool) {
	return runGitWithQueries(root, nil, args...)
}

func runGitWithQueries(root string, queries *gitquery.Query, args ...string) (string, bool) {
	return runGitWithinWithQueries(root, 2*time.Second, queries, args...)
}

// skipGitOutsideRepository is off only in the benchmark that measures the
// earlier behavior, which started Git even outside a repository.
var skipGitOutsideRepository = true

// runGitWithin is runGit with its own time limit. When Git already said
// there is no repository at root, it starts no Git, unless the environment
// points Git at one.
func runGitWithin(root string, timeout time.Duration, args ...string) (string, bool) {
	return runGitWithinWithQueries(root, timeout, nil, args...)
}

func runGitWithinWithQueries(root string, timeout time.Duration, queries *gitquery.Query, args ...string) (string, bool) {
	if skipGitOutsideRepository && !gitEnvNamesRepository() {
		var exit *exec.ExitError
		if _, err := queries.LayoutAt(root); errors.As(err, &exit) {
			return "", false
		}
	}
	// Git reads the ignore files itself and waits on a pipe there. Only the
	// commands that read ignore rules ask, and not where the environment
	// names the repository, which the check does not see.
	if len(args) > 0 && (args[0] == "ls-files" || args[0] == "status") && !gitEnvNamesRepository() && queries.ExcludeFileProblem(root) != nil {
		return "", false
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, "git", gitquery.Args(append([]string{"--no-optional-locks", "--literal-pathspecs"}, args...)...)...)
	cmd.Dir = root
	out, err := cmd.Output()
	if err != nil {
		return "", false
	}
	return string(out), true
}

// gitEnvNamesRepository reports whether the environment points Git at a
// repository. gitquery drops these variables, so its layout would not
// describe the repository this Git process reads.
func gitEnvNamesRepository() bool {
	for _, name := range []string{"GIT_DIR", "GIT_WORK_TREE", "GIT_INDEX_FILE", "GIT_COMMON_DIR"} {
		if _, set := os.LookupEnv(name); set {
			return true
		}
	}
	return false
}
