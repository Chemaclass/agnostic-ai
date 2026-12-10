package cli

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/fsnotify/fsnotify"

	"github.com/chemaclass/agnostic-ai/internal/adapters"
	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/filealias"
	"github.com/chemaclass/agnostic-ai/internal/projectfs"
	"github.com/chemaclass/agnostic-ai/internal/spec"
)

// debounceWindow coalesces editor save flurries (write-then-truncate,
// rename-into-place, multi-file save) into a single re-sync.
const debounceWindow = 50 * time.Millisecond

// agnosticOverlayDir is the project-relative directory where importers
// stash captured per-target settings so they survive a wipe of the
// native config tree between `import` and `sync`. Watched by `sync
// --watch` so hand-edits to the overlay trigger a re-emit.
const agnosticOverlayDir = ".agnostic-ai/overlays"

// watchOptions are the sync flags every pass of a watch reuses.
type watchOptions struct {
	requirements      requirementOptions
	output            runOutput
	dryRun            bool
	backup            bool
	gitignoreFlag     string
	jobs              int
	quietWhenClean    bool
	hideRepeatedDrops bool
}

func (o watchOptions) sync(root string, targets []string) error {
	return runSyncOnceWithOptions(root, targets, syncRunOptions{
		requirements:      o.requirements,
		output:            o.output,
		dryRun:            o.dryRun,
		backup:            o.backup,
		gitignoreFlag:     o.gitignoreFlag,
		jobs:              o.jobs,
		quietWhenClean:    o.quietWhenClean,
		hideRepeatedDrops: o.hideRepeatedDrops,
	})
}

// watchSync runs an initial sync, then re-runs whenever a watched path
// changes. When forcePoll is false it tries fsnotify and falls back to
// polling if the watcher cannot be created.
func watchSync(ctx context.Context, pollInterval time.Duration, root string, targets []string, opts watchOptions, forcePoll bool) error {
	if err := watchPass(root, targets, opts); err != nil {
		return err
	}
	// -v showed every warning on the first pass; each save after it
	// reports only what changed.
	opts.output = opts.output.OrDefault(defaultOutput)
	opts.hideRepeatedDrops = true
	reconcile := false
	if !forcePoll {
		err := watchSyncFsnotify(ctx, root, targets, opts)
		if err == nil || ctx.Err() != nil {
			return err
		}
		fmt.Fprintf(os.Stderr, "! fsnotify unavailable (%v); falling back to polling\n", err)
		reconcile = errors.Is(err, errWatchLost)
	}
	return watchSyncPoll(ctx, pollInterval, root, targets, opts, reconcile)
}

// errWatchLost marks a watch that stopped seeing every change mid-session:
// a registration failed, for example on an exhausted inotify limit, or
// the OS dropped events. The changes it missed would never raise an
// event, so the caller switches to polling instead of keeping a watch
// that only looks alive.
var errWatchLost = errors.New("watch lost mid-session")

// watchSyncFsnotify watches via OS file events. Returns the first
// unrecoverable setup error so the caller can fall back to polling.
// A watcher error that means lost events ends the loop with errWatchLost;
// any other is logged and the loop continues.
func watchSyncFsnotify(ctx context.Context, root string, targets []string, opts watchOptions) error {
	cfg, err := config.Load(root)
	if err != nil {
		return err
	}
	w, err := fsnotify.NewWatcher()
	if err != nil {
		return err
	}
	defer func() { _ = w.Close() }()

	watched := watchDirs(root, cfg)
	if err := armWatches(w, root, watched); err != nil {
		return err
	}

	localRoot, err := filepath.Abs(filepath.Join(root, defaultProjectUser))
	if err != nil {
		return fmt.Errorf("watch local files %s: %w", root, err)
	}
	localSnapshot := collectMtimes([]string{localRoot})
	// Reconcile edits made after the initial sync while watches were
	// armed. It reports only what it changed: the first pass already
	// printed the summary.
	reconcileOpts := opts
	reconcileOpts.quietWhenClean = true
	if err := watchPass(root, targets, reconcileOpts); err != nil {
		fmt.Fprintf(os.Stderr, "! sync: %v\n", err)
	}

	printWatchBanner(len(w.WatchList()), "fsnotify", opts.output.OrDefault(defaultOutput))

	var (
		debounce  *time.Timer
		fire      = make(chan struct{}, 1)
		changed   = map[string]struct{}{}
		lastEvent string
	)
	defer func() {
		if debounce != nil {
			debounce.Stop()
		}
	}()

	for {
		select {
		case <-ctx.Done():
			return nil
		case ev, ok := <-w.Events:
			if !ok {
				return nil
			}
			// inotify joins names onto the watch path unclean, so a watch on
			// "." reports "./file" where kqueue reports "file".
			ev.Name = filepath.Clean(ev.Name)
			if paths, directoryWrite := localWatchChanges(root, localRoot, ev, localSnapshot); directoryWrite {
				if len(paths) == 0 {
					continue
				}
				for _, path := range paths {
					changed[path] = struct{}{}
				}
				ev.Name = paths[0]
			}
			newDir := false
			if ev.Op&(fsnotify.Create|fsnotify.Rename|fsnotify.Remove) != 0 {
				info, err := os.Stat(ev.Name)
				newDir = err == nil && info.IsDir()
			}
			if ev.Op&(fsnotify.Rename|fsnotify.Remove) != 0 {
				dropWatchesUnder(w, ev.Name)
				// The move can be reported after its path was recreated, so
				// the directory there now is armed as a new one.
				if newDir {
					ev.Op |= fsnotify.Create
				}
			}
			var stale []string
			if newDir {
				stale = dropStaleWatches(w)
			}
			if len(stale) == 0 && (isIgnoredEvent(ev, root) || isWatchNoise(ev, watched)) {
				continue
			}
			// New directory holding or leading to a watched input: add it
			// so children emit events too. fsnotify is not recursive on
			// its own. A bare directory carries no spec content, so it is
			// not recorded as a change. Files written into it before the
			// watch took hold raise no event of their own, so they are
			// recorded here; later ones attribute the re-sync themselves.
			if newDir {
				if err := armWatches(w, root, watched); err != nil {
					return fmt.Errorf("%w: %w", errWatchLost, err)
				}
				var files []string
				for _, d := range append(stale, ev.Name) {
					files = append(files, sortedPaths(collectMtimes(inputsUnder(d, watched)))...)
				}
				if len(files) == 0 {
					continue
				}
				for _, f := range files {
					changed[f] = struct{}{}
				}
				ev.Name = files[0]
			}
			lastEvent = ev.Name
			changed[filepath.Clean(ev.Name)] = struct{}{}
			if debounce == nil {
				debounce = time.AfterFunc(debounceWindow, func() {
					select {
					case fire <- struct{}{}:
					default:
					}
				})
			} else {
				debounce.Reset(debounceWindow)
			}
		case err, ok := <-w.Errors:
			if !ok {
				return nil
			}
			if err := watchError(err); err != nil {
				return err
			}
		case <-fire:
			printWatchEvent(lastEvent, opts.output.OrDefault(defaultOutput))
			paths := mapKeys(changed)
			changed = map[string]struct{}{}
			if err := resyncForChanges(root, targets, paths, opts); err != nil {
				fmt.Fprintf(os.Stderr, "! sync: %v\n", err)
			}
			// Pick up source roots that may have appeared (e.g. a
			// hooks/ dir created mid-session) by re-reading config.
			if newCfg, err := config.Load(root); err == nil {
				watched = watchDirs(root, newCfg)
				if err := armWatches(w, root, watched); err != nil {
					return fmt.Errorf("%w: %w", errWatchLost, err)
				}
			}
		}
	}
}

// Directory writes can report child changes without naming the files.
func localWatchChanges(root, localRoot string, ev fsnotify.Event, snapshot map[string]time.Time) ([]string, bool) {
	if !pathWithin(localRoot, ev.Name) {
		return nil, false
	}
	path, err := filepath.Abs(ev.Name)
	if err != nil {
		return nil, false
	}
	info, err := os.Stat(path)
	if err == nil && info.IsDir() {
		if ev.Op&fsnotify.Write == 0 || ev.Op&(fsnotify.Create|fsnotify.Rename|fsnotify.Remove) != 0 {
			return nil, false
		}
		current := collectMtimes([]string{localRoot})
		paths := changedPaths(snapshot, current)
		clear(snapshot)
		maps.Copy(snapshot, current)
		kept := paths[:0]
		for _, path := range paths {
			if !isIgnoredEvent(fsnotify.Event{Name: path, Op: fsnotify.Write}, root) {
				kept = append(kept, path)
			}
		}
		return kept, true
	}
	if err == nil {
		snapshot[path] = info.ModTime()
	} else {
		for prior := range snapshot {
			if pathWithin(path, prior) {
				delete(snapshot, prior)
			}
		}
	}
	return nil, false
}

// watchError logs a watcher error and keeps the session. An event
// overflow ends it like a failed registration: the kernel dropped
// events, possibly the creation of a new source dir that will then
// never be watched.
func watchError(err error) error {
	// The Windows backend reports a too-small read buffer as a plain error.
	if errors.Is(err, fsnotify.ErrEventOverflow) || strings.Contains(err.Error(), "events have likely been missed") {
		return fmt.Errorf("%w: %w", errWatchLost, err)
	}
	fmt.Fprintf(os.Stderr, "! watch: %v\n", err)
	return nil
}

// pollSyncPause lets tests edit inputs after emission and before the next poll.
var pollSyncPause = func() {}

// watchSyncPoll is the original mtime-poll loop. Used as a fallback
// when fsnotify fails (e.g. some network mounts) or with --watch-poll.
// With reconcile set it re-syncs once after taking its baseline, so a
// change the lost fsnotify watch saw but never synced still lands, and a
// change made after the baseline is still caught by the next tick.
func watchSyncPoll(ctx context.Context, interval time.Duration, root string, targets []string, opts watchOptions, reconcile bool) error {
	cfg, err := config.Load(root)
	if err != nil {
		return err
	}
	watched := watchDirs(root, cfg)
	snapshot := collectMtimes(watched)
	if reconcile {
		if err := watchPass(root, targets, opts); err != nil {
			fmt.Fprintf(os.Stderr, "! sync: %v\n", err)
		}
	}

	ticker := time.NewTicker(interval)
	defer ticker.Stop()

	printWatchBanner(len(watched), "poll", opts.output.OrDefault(defaultOutput))

	for {
		select {
		case <-ctx.Done():
			return nil
		case <-ticker.C:
			curr := collectMtimes(watched)
			changed := changedPaths(snapshot, curr)
			if len(changed) == 0 {
				continue
			}
			snapshot = curr
			printWatchEvent(firstOf(changed), opts.output.OrDefault(defaultOutput))
			if err := resyncForChanges(root, targets, changed, opts); err != nil {
				fmt.Fprintf(os.Stderr, "! sync: %v\n", err)
			}
			pollSyncPause()
			if newCfg, err := config.Load(root); err == nil {
				watched = watchDirs(root, newCfg)
			}
		}
	}
}

// printWatchBanner shows a one-line header at watch start. Mode is
// "fsnotify" or "poll" so users can tell which backend is active.
func printWatchBanner(dirs int, mode string, outputs ...runOutput) {
	selectOutput(outputs).Summaryf("→ watching %d path%s (%s) · Ctrl+C to exit\n", dirs, plural(dirs), mode)
}

// printWatchEvent prints a timestamped one-liner per debounced change
// burst. path is shown relative to cwd when possible to keep the line
// short.
func printWatchEvent(path string, outputs ...runOutput) {
	out := selectOutput(outputs)
	stamp := time.Now().Format("15:04:05")
	rel := path
	if cwd, err := os.Getwd(); err == nil {
		if r, inside := filealias.PathBelow(cwd, path); inside {
			rel = r
		}
	}
	if rel == "" {
		out.Summaryf("[%s] change detected · re-syncing\n", stamp)
		return
	}
	out.Summaryf("[%s] change · %s\n", stamp, rel)
}

// changedPaths returns every path a poll-mode snapshot diff reports as
// added, removed, or modified, sorted for deterministic attribution and
// logging. A modified or added file appears with its current mtime; a
// removed file is present in prev but absent from curr.
func changedPaths(prev, curr map[string]time.Time) []string {
	changed := map[string]struct{}{}
	for k, t := range curr {
		if prev[k] != t {
			changed[filepath.Clean(k)] = struct{}{}
		}
	}
	for k := range prev {
		if _, ok := curr[k]; !ok {
			changed[filepath.Clean(k)] = struct{}{}
		}
	}
	return mapKeys(changed)
}

// mapKeys returns the sorted keys of a path set. Sorting keeps the
// re-sync attribution and its summary independent of map iteration order.
func mapKeys(set map[string]struct{}) []string {
	out := make([]string, 0, len(set))
	for k := range set {
		out = append(out, k)
	}
	slices.Sort(out)
	return out
}

// firstOf returns the first element or "" for an empty slice. Used to
// show one representative path in the per-change log line.
func firstOf(paths []string) string {
	if len(paths) == 0 {
		return ""
	}
	return paths[0]
}

// armPause runs in armWatches between registering the inputs and their
// anchors. Tests swap it to change the tree inside that window.
var armPause = func() {}

// watchAdd registers one path with the watcher and records the identity
// of a directory it watches. Tests swap it to force a registration
// failure, such as an exhausted inotify limit.
var watchAdd = func(w *fsnotify.Watcher, p string) error {
	// Taken before the watch: a directory replaced in between then reads
	// as stale and is re-armed, instead of hiding behind its new identity.
	info, statErr := os.Stat(p)
	if err := w.Add(p); err != nil {
		return err
	}
	if statErr == nil && info.IsDir() {
		watchedDirs.Store(watchedDir{w, filepath.Clean(p)}, info)
	}
	return nil
}

// watchedDirs maps each watched directory to its identity when its watch
// was added.
var watchedDirs sync.Map

type watchedDir struct {
	w    *fsnotify.Watcher
	path string
}

// dropStaleWatches removes the watches on directories whose path now
// names another directory, or none, and returns those paths sorted.
// kqueue diffs a directory listing, so a tree moved away and recreated
// under the same name within one diff raises no event for that name.
func dropStaleWatches(w *fsnotify.Watcher) []string {
	var stale []string
	for _, p := range w.WatchList() {
		key := watchedDir{w, filepath.Clean(p)}
		prior, ok := watchedDirs.Load(key)
		if !ok {
			continue
		}
		if info, err := os.Stat(p); err == nil && os.SameFile(prior.(os.FileInfo), info) {
			continue
		}
		_ = w.Remove(p)
		watchedDirs.Delete(key)
		stale = append(stale, key.path)
	}
	slices.Sort(stale)
	return stale
}

// addWatchPaths registers a file or directory and (for directories) every
// nested subdirectory with the watcher. Already-watched paths are
// silently skipped. Missing paths are skipped without error so callers
// can pass speculative roots.
func addWatchPaths(w *fsnotify.Watcher, paths []string) error {
	existing := make(map[string]struct{}, len(w.WatchList()))
	for _, p := range w.WatchList() {
		existing[p] = struct{}{}
	}
	add := func(p string) error {
		if _, ok := existing[p]; ok {
			return nil
		}
		if err := watchAdd(w, p); err != nil {
			if errors.Is(err, fs.ErrNotExist) {
				return nil
			}
			return fmt.Errorf("watch %s: %w", p, err)
		}
		existing[p] = struct{}{}
		return nil
	}
	for _, p := range paths {
		walkErr := spec.WalkSourceRoot(p, func(sub string, d fs.DirEntry, err error) error {
			if err != nil || (sub != p && !d.IsDir()) {
				return nil
			}
			return add(sub)
		})
		if walkErr != nil {
			return walkErr
		}
	}
	return nil
}

// armWatches registers every watched path that exists, recursively, and
// the nearest existing ancestor of each one without recursion. The
// ancestor raises an event when a missing input is created mid-session,
// or an existing one is replaced by a rename; isWatchNoise drops its
// other entries, sync's own writes included.
func armWatches(w *fsnotify.Watcher, root string, watched []string) error {
	if err := addWatchPaths(w, watched); err != nil {
		return err
	}
	armPause()
	// An input created before its anchor's watch took hold raised no
	// event, so registration repeats until a pass adds no anchor.
	for {
		added, err := addWatchAnchors(w, root, watched)
		if err != nil || !added {
			return err
		}
		if err := addWatchPaths(w, watched); err != nil {
			return err
		}
	}
}

// addWatchAnchors registers the nearest existing ancestor of each watched
// path not yet under watch, and reports whether it added any.
func addWatchAnchors(w *fsnotify.Watcher, root string, watched []string) (bool, error) {
	existing := make(map[string]struct{}, len(w.WatchList()))
	for _, p := range w.WatchList() {
		existing[filepath.Clean(p)] = struct{}{}
	}
	added := false
	for _, p := range watched {
		anchor, ok := watchAnchor(root, p)
		if !ok {
			if _, err := os.Stat(p); errors.Is(err, fs.ErrNotExist) {
				return added, fmt.Errorf("watch %s: %w", p, errWatchLost)
			}
			continue
		}
		if _, ok := existing[anchor]; ok {
			continue
		}
		if err := watchAdd(w, anchor); err != nil {
			if errors.Is(err, fs.ErrNotExist) {
				continue
			}
			return added, fmt.Errorf("watch %s: %w", anchor, err)
		}
		existing[anchor] = struct{}{}
		added = true
	}
	return added, nil
}

// dropWatchesUnder removes the watches on path and below it. Some
// backends keep a moved directory's watches listed under the old path,
// so a tree recreated there would be skipped as already watched.
func dropWatchesUnder(w *fsnotify.Watcher, path string) {
	for _, p := range w.WatchList() {
		if pathWithin(path, p) {
			_ = w.Remove(p)
			watchedDirs.Delete(watchedDir{w, filepath.Clean(p)})
		}
	}
}

// watchAnchor returns the nearest existing directory above p. For an
// input inside root the walk stops at root. For one outside root only
// the direct parent qualifies, and never a folder holding root, so a
// source beside the project never puts a home or filesystem root under
// watch.
func watchAnchor(root, p string) (string, bool) {
	dir := filepath.Dir(filepath.Clean(p))
	absDir, errDir := filepath.Abs(dir)
	absRoot, errRoot := filepath.Abs(root)
	if errDir != nil || errRoot != nil || (!pathWithin(absRoot, absDir) && pathWithin(absDir, absRoot)) {
		return "", false
	}
	for {
		if info, err := os.Stat(dir); err == nil && info.IsDir() {
			realDir, errDir := config.ResolveSourceAlias(absDir)
			realRoot, errRoot := config.ResolveSourceAlias(absRoot)
			if errDir != nil || errRoot != nil || (realDir != realRoot && pathWithin(realDir, realRoot)) {
				return "", false
			}
			if realDir == realRoot {
				if absDir != absRoot {
					return "", false
				}
				return root, true
			}
			return dir, true
		}
		parent := filepath.Dir(dir)
		absParent, err := filepath.Abs(parent)
		if err != nil || parent == dir || !pathWithin(absRoot, absParent) {
			return "", false
		}
		dir = parent
		absDir = absParent
	}
}

// isWatchNoise reports whether ev touches nothing sync reads, such as a
// CLAUDE.md or .claude/ that sync itself writes next to an input. The
// one exception outside the inputs is a directory created on the way to
// a missing input, which the caller arms so the input can be seen.
func isWatchNoise(ev fsnotify.Event, watched []string) bool {
	leadsToInput := false
	for _, p := range watched {
		if pathWithin(p, ev.Name) {
			return false
		}
		if pathWithin(ev.Name, p) {
			leadsToInput = true
		}
	}
	if !leadsToInput || ev.Op&fsnotify.Create == 0 {
		return true
	}
	info, err := os.Stat(ev.Name)
	return err != nil || !info.IsDir()
}

// inputsUnder returns the watched content reachable from dir: dir itself
// when it sits inside an input, otherwise every input nested below it.
func inputsUnder(dir string, watched []string) []string {
	var out []string
	for _, p := range watched {
		switch {
		case pathWithin(p, dir):
			return []string{dir}
		case pathWithin(dir, p):
			out = append(out, p)
		}
	}
	return out
}

// sortedPaths returns the paths of an mtime snapshot, sorted.
func sortedPaths(mtimes map[string]time.Time) []string {
	out := make([]string, 0, len(mtimes))
	for p := range mtimes {
		out = append(out, filepath.Clean(p))
	}
	slices.Sort(out)
	return out
}

// isIgnoredEvent filters out events that should never trigger a re-sync:
// chmod-only events, the .sync-state file, and local handoff and
// personal memory files.
func isIgnoredEvent(ev fsnotify.Event, root string) bool {
	if ev.Op == fsnotify.Chmod {
		return true
	}
	if filepath.Base(ev.Name) == ".sync-state" || inGitDir(root, ev.Name) {
		return true
	}
	return isLocalStatePath(root, ev.Name)
}

// inGitDir reports whether path lies in a Git folder below root, such as
// the history of a spec skill that is its own clone, which no spec reads.
func inGitDir(root, path string) bool {
	absRoot, err := filepath.Abs(root)
	if err != nil {
		return false
	}
	absPath, err := filepath.Abs(path)
	if err != nil {
		return false
	}
	rel, err := filepath.Rel(absRoot, absPath)
	if err != nil {
		return false
	}
	return slices.ContainsFunc(strings.Split(filepath.ToSlash(rel), "/"), projectfs.GitDirName)
}

// isLocalStatePath reports whether path is tool state in the local
// layer that no spec reads: a handoff file or the personal memory store.
func isLocalStatePath(root, path string) bool {
	return isHandoffPath(root, path) || isPersonalMemoryPath(root, path)
}

func isPersonalMemoryPath(root, path string) bool {
	absPath, err := filepath.Abs(path)
	if err != nil {
		return false
	}
	store, err := filepath.Abs(filepath.Join(root, filepath.Dir(adapters.PersonalMemoryIndexPath)))
	return err == nil && pathWithin(store, absPath)
}

func isHandoffPath(root, path string) bool {
	absPath, err := filepath.Abs(path)
	if err != nil {
		return false
	}
	local, err := filepath.Abs(filepath.Join(root, defaultProjectUser))
	if err != nil {
		return false
	}
	name := filepath.Base(absPath)
	if filepath.Dir(absPath) == filepath.Join(local, "handoffs") {
		return filepath.Ext(name) == ".md" || strings.Contains(name, ".md.")
	}
	if name != "HANDOFF.md" && name != "HANDOFF.auto.md" && !strings.HasPrefix(name, "HANDOFF.auto.md.") {
		return false
	}
	return filepath.Dir(absPath) == local
}

// watchDirs returns the config files and source directories to watch.
// Includes `.agnostic-ai/overlays/` so hand-edits to the captured
// per-target overlays (claude.settings.json, codex.config.toml) trigger
// a re-emit just like spec changes do.
//
// Every path is listed even before it exists: poll mode then sees its
// files appear, and fsnotify mode skips it until the watch on its
// nearest existing ancestor reports its creation.
func watchDirs(root string, cfg *config.Config) []string {
	paths := []string{
		filepath.Join(root, config.ConfigFileName),
		filepath.Join(root, config.LegacyConfigFileName),
		filepath.Join(root, config.LocalOverrideFileName),
		filepath.Join(root, adapters.AgnosticEntryPointPath),
	}
	for _, src := range []string{
		cfg.Sources.Agents,
		cfg.Sources.Skills,
		cfg.Sources.Rules,
		cfg.Sources.Hooks,
		cfg.Sources.MCPs,
		cfg.Sources.Commands,
		cfg.Sources.Settings,
		cfg.Sources.Reviews,
		cfg.Sources.Environments,
		cfg.Sources.Ignore,
	} {
		if src != "" {
			paths = append(paths, config.ResolveSourcePath(root, src))
		}
	}
	return append(paths,
		filepath.Join(root, defaultProjectUser),
		filepath.Join(root, agnosticOverlayDir),
	)
}

// collectMtimes walks paths and returns a file-path → mtime map.
func collectMtimes(paths []string) map[string]time.Time {
	mtimes := make(map[string]time.Time)
	for _, p := range paths {
		_ = spec.WalkSourceRoot(p, func(path string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return nil
			}
			fi, err := d.Info()
			if err != nil {
				return nil
			}
			mtimes[path] = fi.ModTime()
			return nil
		})
	}
	return mtimes
}

// affectedResync describes how one debounced change burst maps onto the
// targets that must re-emit. When full is set the caller re-syncs every
// configured target (config or overlay edits, deletes, renames, or paths
// that cannot be attributed to a spec). Otherwise targets holds the
// affected subset and reason names the spec kind(s) behind it.
type affectedResync struct {
	full    bool
	reason  string
	targets []string
}

// resyncForChanges re-emits only the targets affected by a debounced set
// of changed paths, falling back to a full re-sync when the change spans
// config or overlay files or cannot be attributed to a spec. Loading the
// project here mirrors runSyncOnce so the attribution sees the same
// bundle the emission will, and it always defers the actual writing to
// runSyncOnce so the affected subset gets the identical ledger, gitignore,
// and orphan-sweep handling a partial `--only` sync already gets.
func resyncForChanges(root string, configured, changed []string, opts watchOptions) error {
	paths := make([]string, 0, len(changed))
	for _, path := range changed {
		if !isLocalStatePath(root, path) {
			paths = append(paths, path)
		}
	}
	if len(paths) == 0 {
		return nil
	}
	changed = paths
	out := opts.output.OrDefault(defaultOutput)
	cfg, b, err := loadProjectWithRequirements(root, opts.requirements, out)
	if err != nil {
		// Without a loadable project the change cannot be attributed;
		// re-sync every configured target so correctness is never traded
		// for a narrower emit. runSyncOnce surfaces the load error itself.
		return opts.sync(root, configured)
	}
	warnShadowedSpecs(out.Err, b)
	if noTargetsKept(cfg) {
		warnEmptyTargetsSummary(opts.output.OrDefault(defaultOutput))
		return nil
	}
	effective := configured
	if len(effective) == 0 {
		effective = cfg.Targets
	}
	plan := planWatchResync(root, cfg, b, changed, effective)
	if plan.full {
		out.Summaryf("  ↳ %s · full re-sync\n", plan.reason)
		return opts.sync(root, effective)
	}
	if len(plan.targets) == 0 {
		out.Summaryf("  ↳ %s change · no configured target emits it; skipped\n", plan.reason)
		return nil
	}
	out.Summaryf("  ↳ %s change · re-syncing %d target%s: %s\n",
		plan.reason, len(plan.targets), plural(len(plan.targets)), strings.Join(plan.targets, ", "))
	return opts.sync(root, plan.targets)
}

// watchPass runs one sync pass of a watch. A watch whose config lists no
// tool skips the pass, pinned with -t or not: an empty list is often an
// autosave in the middle of an edit, and a pass over it would remove every
// generated file.
func watchPass(root string, configured []string, opts watchOptions) error {
	if cfg, _, err := loadValidConfigWithRequirements(root, opts.requirements, opts.output.OrDefault(defaultOutput)); err == nil && noTargetsKept(cfg) {
		warnEmptyTargetsSummary(opts.output.OrDefault(defaultOutput))
		return nil
	}
	return opts.sync(root, configured)
}

func warnEmptyTargetsSummary(outputs ...runOutput) {
	out := selectOutput(outputs)
	out.Summaryf("  %s %s\n", out.Bang(), emptyTargetsWarning)
}

// planWatchResync maps a debounced set of changed paths onto the targets
// that must re-emit. It is pure: it reads cfg and b but touches neither
// disk nor global state, so it is unit-testable in isolation.
//
// A change forces a full re-sync when it touches the config file, the
// local override, the captured overlay tree, an unrecognized path, or a
// spec that is no longer in the bundle (a delete or rename). Otherwise
// each changed spec contributes the configured targets that emit its
// kind, narrowed by the spec's own `target:` / `targets:` frontmatter
// scoping, and the union of those targets is re-emitted.
func planWatchResync(root string, cfg *config.Config, b spec.Bundle, changed, configured []string) affectedResync {
	if len(changed) == 0 {
		return affectedResync{full: true, reason: "unattributed change"}
	}
	kinds := map[spec.Kind]struct{}{}
	affected := map[string]struct{}{}
	support := projectKindSupport(cfg)
	for _, raw := range changed {
		cp, err := filepath.Abs(raw)
		if err != nil {
			return affectedResync{full: true, reason: "unrecognized path " + filepath.ToSlash(raw)}
		}
		if isFullSyncPath(root, cp) {
			return affectedResync{full: true, reason: "config, overlay, or local instructions change"}
		}
		_, ok := watchKindForPath(root, cfg, cp)
		if !ok {
			return affectedResync{full: true, reason: "unrecognized path " + filepath.ToSlash(cp)}
		}
		owner, ok := findSpecOwner(b, cp)
		if !ok {
			return affectedResync{full: true, reason: "removed or renamed spec"}
		}
		kind := owner.Kind
		kinds[kind] = struct{}{}
		for _, t := range affectedTargetsForKind(support[kind], configured, owner) {
			affected[t] = struct{}{}
		}
	}
	// Emit in configured order so the summary and downstream emission are
	// deterministic regardless of map iteration order.
	var targets []string
	for _, t := range configured {
		if _, ok := affected[t]; ok {
			targets = append(targets, t)
		}
	}
	return affectedResync{reason: kindList(kinds), targets: targets}
}

// isFullSyncPath reports whether cp is a project-wide input whose change
// cannot be scoped to a single spec kind: the base or legacy config file,
// the local override, the project-local instructions, or anything under
// the captured overlay tree. Such edits re-key collisions, targets,
// per-target overlays, or every entry point, so a full re-sync is the
// only correct response.
func isFullSyncPath(root, cp string) bool {
	root, err := filepath.Abs(root)
	if err != nil {
		return false
	}
	for _, name := range []string{
		config.ConfigFileName,
		config.LegacyConfigFileName,
		config.LocalOverrideFileName,
		adapters.AgnosticEntryPointPath,
		adapters.ProjectLocalEntryPointPath,
	} {
		if cp == filepath.Clean(filepath.Join(root, name)) {
			return true
		}
	}
	return pathWithin(filepath.Join(root, agnosticOverlayDir), cp)
}

// watchKindForPath attributes cp to the spec kind whose source directory
// contains it, using the project layer's configured source paths. Returns
// false when cp falls outside every source directory (an unrecognized
// path the caller treats as a full re-sync).
func watchKindForPath(root string, cfg *config.Config, cp string) (spec.Kind, bool) {
	for _, sk := range []struct {
		src  string
		kind spec.Kind
	}{
		{cfg.Sources.Agents, spec.KindAgent},
		{cfg.Sources.Skills, spec.KindSkill},
		{cfg.Sources.Rules, spec.KindRule},
		{cfg.Sources.Hooks, spec.KindHook},
		{cfg.Sources.MCPs, spec.KindMCP},
		{cfg.Sources.Commands, spec.KindCommand},
		{cfg.Sources.Settings, spec.KindSettings},
		{cfg.Sources.Reviews, spec.KindReview},
		{cfg.Sources.Environments, spec.KindEnvironment},
		{cfg.Sources.Ignore, spec.KindIgnore},
	} {
		if sk.src == "" {
			continue
		}
		if pathWithin(config.ResolveSourcePath(root, sk.src), cp) {
			return sk.kind, true
		}
	}
	return "", false
}

// findSpecOwner returns the bundle entry that owns cp: the spec whose
// source file is cp, or — for a folder-based skill — the SKILL.md whose
// directory contains cp so a changed asset re-emits its whole skill.
// Returns false when no entry owns cp (a delete, a rename, or a
// not-yet-loaded file), which the caller escalates to a full re-sync.
func findSpecOwner(b spec.Bundle, cp string) (spec.Entry, bool) {
	for _, e := range b.All() {
		ep, err := filepath.Abs(e.Path)
		if err != nil {
			continue
		}
		if ep == cp {
			return e, true
		}
		if e.Kind == spec.KindSkill && filepath.Base(ep) == "SKILL.md" &&
			pathWithin(filepath.Dir(ep), cp) {
			return e, true
		}
	}
	return spec.Entry{}, false
}

// affectedTargetsForKind returns the configured targets in emitters, the
// project's targets for the owner's kind, that the owning spec's target
// scoping allows, in configured order. A rule change hits every
// rule-emitting target, a claude-scoped agent hits only claude, and a
// command hits the targets that write it as a skill.
func affectedTargetsForKind(emitters map[string]struct{}, configured []string, owner spec.Entry) []string {
	var out []string
	for _, t := range configured {
		if _, ok := emitters[t]; !ok {
			continue
		}
		if !owner.EmitsTo(t) {
			continue
		}
		out = append(out, t)
	}
	return out
}

// kindList renders a set of kinds as a stable, comma-separated string for
// the re-sync summary (e.g. "agent, rule").
func kindList(kinds map[spec.Kind]struct{}) string {
	names := make([]string, 0, len(kinds))
	for k := range kinds {
		names = append(names, string(k))
	}
	slices.Sort(names)
	return strings.Join(names, ", ")
}

// pathWithin reports whether cp is dir itself or a descendant of it. Both
// operands are cleaned so a relative watched root ("./.agnostic-ai/rules")
// and an absolute event path compare on equal footing.
func pathWithin(dir, cp string) bool {
	dir, err := filepath.Abs(dir)
	if err != nil {
		return false
	}
	cp, err = filepath.Abs(cp)
	if err != nil {
		return false
	}
	if dir == cp {
		return true
	}
	rel, err := filepath.Rel(dir, cp)
	if err != nil {
		return false
	}
	return rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}
