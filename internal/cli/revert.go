package cli

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/spf13/cobra"

	"github.com/chemaclass/agnostic-ai/internal/adapters"
	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/english"
	"github.com/chemaclass/agnostic-ai/internal/errs"
	"github.com/chemaclass/agnostic-ai/internal/filealias"
	"github.com/chemaclass/agnostic-ai/internal/ledger"
	"github.com/chemaclass/agnostic-ai/internal/projectfs"
	"github.com/chemaclass/agnostic-ai/internal/spec"
)

func newRevertCmd() *cobra.Command {
	var targets, only, except []string
	var dryRun, jsonOut, force bool

	cmd := &cobra.Command{
		Use:   "revert",
		Short: "Undo a previous sync. Restores .bak files when present.",
		Long: "revert reverses the effect of `sync` for every target.\n" +
			"For each file the matching adapter would emit, plus the entry-point\n" +
			"files sync distributes (CLAUDE.md, AGENTS.md, GEMINI.md, ...):\n" +
			"  - if <path>.bak exists, the .bak content is restored and the .bak removed\n" +
			"  - otherwise the file is left in place to protect user-authored content\n" +
			"    that happens to share a path with an adapter-emitted file (e.g. a\n" +
			"    helper script next to SKILL.md). Pass --force to delete unbacked files.\n" +
			"Pair with `sync --backup` so the .bak trail exists for the files you want\n" +
			"restored to their pre-sync content. An unfiltered revert also restores\n" +
			"intact recorded backups of outputs sync removed.",
		Example: `  # Preview what would be reverted
  agnostic-ai revert --dry-run

  # Restore .bak files where they exist; leave unbacked files alone
  agnostic-ai revert

  # Also remove files that have no .bak (old default behavior)
  agnostic-ai revert --force

  # Revert only Claude and Cursor
  agnostic-ai revert --only claude,cursor

  # Revert everything except Codex
  agnostic-ai revert --except codex

  # Machine-readable output for CI dashboards and editor extensions
  agnostic-ai revert --json`,
		Args: func(cmd *cobra.Command, args []string) error {
			if len(args) > 0 && slices.Contains(adapters.Names(), args[0]) {
				return fmt.Errorf("revert takes no arguments; to revert one target, run `agnostic-ai revert --only %s`", args[0])
			}
			return cobra.NoArgs(cmd, args)
		},
		// Flag checks run in PreRunE, before the guided upgrade can ask
		// anything in RunE.
		PreRunE: func(*cobra.Command, []string) error {
			if len(only) > 0 && len(except) > 0 {
				return errs.Coded(errs.CodeFlagConflict, "--only and --except are mutually exclusive")
			}
			return nil
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := refuseUserSource(".", userHomeSpecsRemedy); err != nil {
				return err
			}
			cfg, b, err := loadProjectFor(cmd, ".")
			if err != nil {
				return err
			}
			if err := checkSpecFolderForLock("."); err != nil {
				return err
			}
			if dryRun {
				if err := checkProjectLockPath("."); err != nil {
					return err
				}
				readLedger(".").WarnNewer()
			} else {
				// Not acquireLedgerLock: revert leaves .gitignore alone.
				lock, err := openProjectLock(".", "revert")
				if err != nil {
					return err
				}
				defer func() { _ = lock.Close() }()
				if err := readLedger(".").RefuseNewer(); err != nil {
					return err
				}
			}
			base := targets
			if len(base) == 0 {
				base = cfg.Targets
			}
			effective, err := filterTargets(base, only, except)
			if err != nil {
				return err
			}
			// Resolve every target first: a mistyped name fails the run
			// before any file is reverted.
			for _, t := range effective {
				if _, err := adapters.Resolve(t); err != nil {
					if jsonOut {
						out := jsonOutput{Version: "1", Command: "revert", DryRun: dryRun, Errors: []errorRecord{{Target: t, Message: err.Error()}}}
						if jsonErr := emitJSON(cmd, out); jsonErr != nil {
							return jsonErr
						}
					}
					return err
				}
			}
			cfg = cfg.WithAdditionalTargets(effective...)

			opts := revertOptions{
				targets:    effective,
				dryRun:     dryRun,
				force:      force,
				unfiltered: len(targets) == 0 && len(only) == 0 && len(except) == 0,
			}
			if jsonOut {
				return runRevertJSON(cmd, cfg, b, opts)
			}
			records, failures := collectRevert(cfg, b, opts, outputFor(cmd).Notes)
			stopped := slices.ContainsFunc(failures, func(f revertFailure) bool { return !isLinkRefusal(f.err) })
			printRevert(append(slices.Clone(effective), revertEntryPoints, revertRemovedOutputs), records, dryRun, stopped, outputFor(cmd))
			errList := make([]error, len(failures))
			for i, f := range failures {
				errList[i] = f.err
			}
			return errors.Join(errList...)
		},
	}
	cmd.Flags().StringSliceVarP(&targets, "target", "t", nil, "Targets to revert (default: all in config)")
	cmd.Flags().StringSliceVar(&only, "only", nil, "Revert only these targets (comma-separated); mutually exclusive with --except")
	cmd.Flags().StringSliceVar(&except, "except", nil, "Revert all configured targets except these (comma-separated); mutually exclusive with --only")
	cmd.Flags().BoolVar(&dryRun, "dry-run", false, "Report intended actions without touching disk")
	cmd.Flags().BoolVar(&jsonOut, "json", false, "Output as JSON for machine consumption")
	cmd.Flags().BoolVar(&force, "force", false, "Also delete adapter-emitted files that lack a .bak (use with care: removes user-authored files that share a path with adapter output)")
	registerTargetCompletion(cmd)
	addProjectOnlyScopeFlag(cmd, "a user-level sync has no undo; `agnostic-ai sync --scope user --backup` keeps a .bak copy of each file it changes")
	return cmd
}

// revertOptions says what one revert covers and how it runs.
type revertOptions struct {
	targets []string
	dryRun  bool
	force   bool
	// unfiltered is a run without -t, --only or --except. Only such a
	// run restores recorded backups of outputs sync removed.
	unfiltered bool
	// keepGoing collects every failure, as --json reports them. Without
	// it the walk stops at the first one that is not a refused link.
	keepGoing bool
}

// revertEntryPoints is the group of the files sync writes outside
// adapter emission.
const revertEntryPoints = "entry-points"

// revertRemovedOutputs is the group of the recorded backups of outputs
// sync removed. Such a file belongs to no target of this run.
const revertRemovedOutputs = "removed outputs"

// revertRecord is what revert did to one path.
type revertRecord struct {
	// group is the header the path is listed under in text output.
	group string
	// target is the name --json reports the path under.
	target string
	path   string
	// action is "restore", "remove", "preserve", "keep" or "skip".
	action string
	// restoreOnly marks a file revert never deletes. Only its restore
	// is reported, so --force does not count it as kept for lack of
	// --force.
	restoreOnly bool
}

func isLinkRefusal(err error) bool {
	_, ok := errors.AsType[*projectfs.LinkRefusal](err)
	return ok
}

// revertFailure is one error of the walk: err as the text path returns
// it, and the target and message --json reports.
type revertFailure struct {
	target  string
	message string
	err     error
}

// collectRevert reverts the files each target's adapter emits, then
// what sync writes outside adapter emission: the entry-point files,
// their companions and, for an unfiltered revert, the recorded backups
// of outputs sync removed. It returns one record per path handled, in
// the order handled. A shared path is reverted once.
func collectRevert(cfg *config.Config, b spec.Bundle, opts revertOptions, notes *adapters.Notes) ([]revertRecord, []revertFailure) {
	var records []revertRecord
	var failures []revertFailure
	seen := map[string]bool{}
	inSource := sourceTree(cfg)
	// fail records err and reports whether the walk goes on. A refused
	// link touches nothing, so the rest of the revert still runs.
	fail := func(target string, err, wrapped error) bool {
		failures = append(failures, revertFailure{target: target, message: err.Error(), err: wrapped})
		return opts.keepGoing || isLinkRefusal(err)
	}
	// revert handles rec.path once and reports whether the walk goes on.
	revert := func(rec revertRecord, force bool, wrap func(error) error) bool {
		if alreadyHandled(seen, rec.path) {
			return true
		}
		action, err := revertOutput(inSource, rec.path, opts.dryRun, force)
		if err != nil {
			return fail(rec.target, err, wrap(err))
		}
		if action == "remove" && !opts.dryRun {
			removeEmptiedFolders(rec.path)
		}
		rec.action = action
		records = append(records, rec)
		return true
	}

	sess := newProjectSession(notes)
	for _, t := range opts.targets {
		inTarget := func(err error) error { return adapters.TargetError(t, err) }
		adapter, err := adapters.Resolve(t)
		if err != nil {
			if !fail(t, err, err) {
				return records, failures
			}
			continue
		}
		sess.StartCapture()
		// Pass dryRun=true so any adapter that writes outside
		// WriteFile (e.g. a future os.Mkdir for an empty
		// output dir) does not side-effect during revert.
		err = emitAdapter(sess, adapter, b, cfg, true)
		files := sess.StopCapture()
		if err != nil {
			if !fail(t, err, inTarget(err)) {
				return records, failures
			}
			continue
		}
		for _, f := range files {
			if !revert(revertRecord{group: t, target: t, path: f.Path}, opts.force, inTarget) {
				return records, failures
			}
		}
	}

	// sync writes the entry-point files (CLAUDE.md, AGENTS.md, ...)
	// outside adapter emission, so revert them on the same terms.
	for _, p := range generatedEntryPoints(cfg, opts.targets) {
		rec := revertRecord{group: revertEntryPoints, target: "agnostic-ai", path: p}
		if !revert(rec, opts.force, func(err error) error { return fmt.Errorf("entry-point: %w", err) }) {
			return records, failures
		}
	}
	companions, err := adapters.AgentsCompanionPaths(cfg, b, opts.targets)
	if err != nil && !fail("claude", err, err) {
		return records, failures
	}
	for _, p := range companions {
		rec := revertRecord{group: revertEntryPoints, target: "claude", path: p, restoreOnly: true}
		if !revert(rec, false, func(err error) error { return fmt.Errorf("claude: %w", err) }) {
			return records, failures
		}
	}
	if opts.unfiltered {
		for _, p := range missingRecordedBackups(cfg) {
			rec := revertRecord{group: revertRemovedOutputs, target: "agnostic-ai", path: p, restoreOnly: true}
			if !revert(rec, false, func(err error) error { return fmt.Errorf("recorded backup: %w", err) }) {
				return records, failures
			}
		}
	}
	return records, failures
}

// removeEmptiedFolders removes the folders that held path and are now
// empty, from the nearest up to the project root, and stops at the first
// one that still holds something. Without it `revert --force` leaves the
// folders sync created. A folder outside the project stays, and so does
// every folder of a file that sits under a link.
func removeEmptiedFolders(path string) {
	root, err := filepath.Abs(".")
	if err != nil {
		return
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		return
	}
	// A link anywhere above the file can lead out of the project, where
	// the folders belong to someone else. Check the whole chain before
	// the first removal.
	rel, err := filepath.Rel(root, abs)
	if err != nil || underSymlinkedDir(rel) {
		return
	}
	for dir := filepath.Dir(abs); dir != root && underOrAt(root, dir); dir = filepath.Dir(dir) {
		info, err := os.Lstat(dir)
		if err != nil || !info.IsDir() {
			return
		}
		// Remove fails on a folder that is not empty, which ends the climb.
		if err := os.Remove(dir); err != nil {
			return
		}
	}
}

// printRevert prints each group with something to report: its header,
// its files under -v, and its counts. A closing line sums the run, so a
// revert that found nothing says so. stopped marks a walk an error ended
// early, whose counts are partial.
func printRevert(groups []string, records []revertRecord, dryRun, stopped bool, outputs ...runOutput) {
	out := selectOutput(outputs)
	var total revertTally
	for _, g := range groups {
		var tally revertTally
		var files []string
		for _, rec := range records {
			if rec.group != g {
				continue
			}
			if line := rec.verboseLine(dryRun); line != "" {
				files = append(files, line)
			}
			if rec.restoreOnly {
				tally.addRestore(rec.action)
			} else {
				tally.add(rec.action)
			}
		}
		if tally == (revertTally{}) && (out.Verbosity < levelVerbose || len(files) == 0) {
			continue
		}
		out.Summaryf("\U00002190 revert %s\n", g)
		for _, line := range files {
			out.Verbosef("%s", line)
		}
		tally.report(dryRun, out)
		total.restored += tally.restored
		total.removed += tally.removed
		total.preserved += tally.preserved
		total.kept += tally.kept
	}
	if stopped {
		// The walk ended at the error, so the counts cover only part of it.
		out.Summaryf("%s\n", total.stoppedLine())
		return
	}
	out.Summaryf("%s\n", total.closingLine(dryRun))
}

// stoppedLine closes a revert that an error ended early.
func (t revertTally) stoppedLine() string {
	return fmt.Sprintf("revert stopped on an error after %d restored, %d removed, %d kept", t.restored, t.removed, t.preserved+t.kept)
}

// closingLine sums a whole revert in one line. A preserved file and a
// source file both count as kept.
func (t revertTally) closingLine(dryRun bool) string {
	kept := t.preserved + t.kept
	switch {
	case t.restored+t.removed+kept == 0 && dryRun:
		return "nothing to revert (dry-run)"
	case t.restored+t.removed+kept == 0:
		return "nothing to revert"
	case dryRun:
		return fmt.Sprintf("would revert: %d restored, %d removed, %d kept (dry-run)", t.restored, t.removed, kept)
	}
	return fmt.Sprintf("reverted: %d restored, %d removed, %d kept", t.restored, t.removed, kept)
}

// verboseLine is the -v line for one record, empty for a file that was
// already gone.
func (r revertRecord) verboseLine(dryRun bool) string {
	switch r.action {
	case "restore":
		if dryRun {
			return fmt.Sprintf("    restore: %s ← %s.bak\n", r.path, r.path)
		}
		return fmt.Sprintf("    restored: %s\n", r.path)
	case "remove":
		if dryRun {
			return fmt.Sprintf("    remove:  %s\n", r.path)
		}
		return fmt.Sprintf("    removed:  %s\n", r.path)
	case "preserve":
		return fmt.Sprintf("    preserve: %s (no .bak; pass --force to delete)\n", r.path)
	case "keep":
		return fmt.Sprintf("    keep:    %s (source file)\n", r.path)
	}
	return ""
}

// sourceTree reports whether path resolves into the source tree: the
// .agnostic-ai folder or a configured spec folder. Those files are what
// the user writes, so revert never restores or deletes them, whatever
// output path a config points there. Lexical containment covers `..`
// segments; the link target and os.SameFile on each existing parent cover
// links and letter case on a case-insensitive disk. A spec folder that
// holds the project root would hold every output, so it is not a root.
func sourceTree(cfg *config.Config) func(path string) bool {
	project, err := filepath.Abs(".")
	if err != nil {
		return func(string) bool { return true }
	}
	var roots []string
	var infos []os.FileInfo
	for _, d := range append([]string{config.SourceBaseDir}, sourceFolders(cfg)...) {
		abs, err := filepath.Abs(d)
		if err != nil || underOrAt(abs, project) {
			continue
		}
		roots = append(roots, abs)
		if info, err := os.Stat(abs); err == nil {
			infos = append(infos, info)
		}
	}
	inRoot := func(abs string) bool {
		if slices.ContainsFunc(roots, func(r string) bool { return underOrAt(r, abs) }) {
			return true
		}
		for dir := filepath.Dir(abs); ; dir = filepath.Dir(dir) {
			if info, err := os.Stat(dir); err == nil && slices.ContainsFunc(infos, func(r os.FileInfo) bool { return os.SameFile(r, info) }) {
				return true
			}
			if next := filepath.Dir(dir); next == dir {
				return false
			}
		}
	}
	return func(path string) bool {
		abs, err := filepath.Abs(path)
		if err != nil {
			return true
		}
		if inRoot(abs) {
			return true
		}
		target, err := filepath.EvalSymlinks(abs)
		if err == nil && target != abs && inRoot(target) {
			return true
		}
		// The OS follows a link before a later `..`, which Abs cleans away.
		raw := path
		if !filepath.IsAbs(raw) {
			raw = project + string(filepath.Separator) + raw
		}
		return inRoot(resolveRaw(raw))
	}
}

// resolveRaw resolves links in path, or in its folder when path does not
// exist yet, following each link before any `..` after it, as the OS does.
func resolveRaw(path string) string {
	if target, err := filepath.EvalSymlinks(path); err == nil {
		return target
	}
	i := strings.LastIndexAny(path, `/`+string(filepath.Separator))
	if i <= 0 {
		return path
	}
	if dir, err := filepath.EvalSymlinks(path[:i]); err == nil {
		return filepath.Join(dir, path[i+1:])
	}
	return path
}

// underOrAt reports whether path is root or lies under it.
func underOrAt(root, path string) bool {
	_, below := filealias.PathBelow(root, path)
	return below
}

// generatedEntryPoints is entryPointPaths without the note, which sync
// lists but the user writes; sourceTree keeps it too.
func generatedEntryPoints(cfg *config.Config, targets []string) []string {
	return slices.DeleteFunc(entryPointPaths(cfg, targets), func(p string) bool {
		return p == adapters.AgnosticEntryPointPath
	})
}

// sourceFolders lists the spec folders the config sets.
func sourceFolders(cfg *config.Config) []string {
	var out []string
	for _, d := range []string{
		cfg.Sources.Agents, cfg.Sources.Skills, cfg.Sources.Rules,
		cfg.Sources.Hooks, cfg.Sources.MCPs, cfg.Sources.Commands,
		cfg.Sources.Settings, cfg.Sources.Reviews, cfg.Sources.Environments,
		cfg.Sources.Ignore,
	} {
		if d != "" {
			out = append(out, d)
		}
	}
	return out
}

// revertOutput is revertOne for a path a config can point anywhere: a
// path in the source tree is kept.
func revertOutput(inSource func(string) bool, path string, dryRun, force bool) (string, error) {
	if inSource(path) {
		return "keep", nil
	}
	return revertOne(path, dryRun, force)
}

// revertTally counts what revert did to one group of files.
type revertTally struct{ restored, removed, preserved, kept int }

func (t *revertTally) add(action string) {
	switch action {
	case "restore":
		t.restored++
	case "remove":
		t.removed++
	case "preserve":
		t.preserved++
	case "keep":
		t.kept++
	}
}

// addRestore counts only a restore, for files revert never deletes, so
// --force does not report them as kept for lack of --force.
func (t *revertTally) addRestore(action string) {
	switch action {
	case "restore":
		t.restored++
	case "keep":
		t.kept++
	}
}

func (t revertTally) report(dryRun bool, outputs ...runOutput) {
	out := selectOutput(outputs)
	verb := ""
	if dryRun {
		verb = "would be "
	}
	if t.restored > 0 {
		out.Summaryf("    %d file%s %srestored from .bak\n", t.restored, english.Plural(t.restored), verb)
	}
	if t.removed > 0 {
		out.Summaryf("    %d file%s %sremoved\n", t.removed, english.Plural(t.removed), verb)
	}
	if t.preserved > 0 {
		out.Summaryf("    %d file%s preserved (no .bak; pass --force to delete)\n", t.preserved, english.Plural(t.preserved))
	}
	if t.kept > 0 {
		out.Summaryf("    %d file%s kept in the source tree\n", t.kept, english.Plural(t.kept))
	}
}

// restorePerm sets path to bak's mode before the bytes land, so private
// bytes are never readable through a wider file. It never widens path's
// read and write bits, since older versions wrote every backup at 0644,
// and keeps path's owner write and executable bits so the write succeeds
// and a hook still runs.
func restorePerm(path, bak string) (os.FileMode, error) {
	info, err := os.Stat(bak)
	if err != nil {
		return 0, err
	}
	cur, err := os.Stat(path)
	if err != nil {
		return 0, err
	}
	perm := info.Mode().Perm()&cur.Mode().Perm()&0o666 | cur.Mode().Perm()&0o311
	return perm, os.Chmod(path, perm)
}

// revertOne restores path from path+".bak" when the backup exists. When
// there is no .bak the default is to leave path alone ("preserve") so a
// user-authored file that happens to share a path with adapter output
// (e.g. a helper script propagated into a skill folder) is not silently
// deleted. Pass force=true to delete unbacked files (old behavior).
// Missing source files are reported as "skip".
//
// Returns the action taken: "restore", "remove", "preserve", or "skip".
func revertOne(path string, dryRun, force bool) (string, error) {
	bak := path + ".bak"
	// With no backup there is nothing to read or restore, so a link
	// along the path refuses only a --force removal.
	var data []byte
	_, err := os.Lstat(bak)
	if !errors.Is(err, fs.ErrNotExist) {
		if err := projectfs.CheckProjectLinks(".", bak, "read", false); err != nil {
			return "", err
		}
		if info, err := os.Stat(bak); err == nil && !info.Mode().IsRegular() {
			return "", projectfs.Refuse("refusing to read %s: it is not a regular file", bak)
		}
		data, err = os.ReadFile(bak)
	}
	switch {
	case err == nil:
		if err := projectfs.CheckProjectLinks(".", path, "restore", false); err != nil {
			return "", err
		}
		if dryRun {
			return "restore", nil
		}
		if _, statErr := os.Lstat(path); errors.Is(statErr, fs.ErrNotExist) {
			info, err := os.Stat(bak)
			if err != nil {
				return "", fmt.Errorf("stat backup %s: %w", bak, err)
			}
			f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, info.Mode().Perm())
			if err != nil {
				return "", fmt.Errorf("restore %s: %w", path, err)
			}
			_, err = f.Write(data)
			if err == nil {
				err = f.Chmod(info.Mode().Perm())
			}
			if closeErr := f.Close(); err == nil {
				err = closeErr
			}
			if err != nil {
				return "", fmt.Errorf("restore %s: %w", path, err)
			}
		} else if perm, err := restorePerm(path, bak); err != nil {
			return "", fmt.Errorf("restore %s: %w", path, err)
		} else if err := os.WriteFile(path, data, perm); err != nil {
			return "", fmt.Errorf("restore %s: %w", path, err)
		}
		if err := os.Remove(bak); err != nil {
			return "", fmt.Errorf("remove %s: %w", bak, err)
		}
		return "restore", nil
	case !errors.Is(err, fs.ErrNotExist):
		return "", fmt.Errorf("read backup %s: %w", bak, err)
	}

	if !force {
		if _, statErr := os.Stat(path); errors.Is(statErr, fs.ErrNotExist) {
			return "skip", nil
		}
		return "preserve", nil
	}

	if err := projectfs.CheckProjectLinks(".", path, "remove", true); err != nil {
		return "", err
	}
	if dryRun {
		if _, err := os.Lstat(path); errors.Is(err, fs.ErrNotExist) {
			return "skip", nil
		}
		return "remove", nil
	}
	if err := os.Remove(path); err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return "skip", nil
		}
		return "", fmt.Errorf("remove %s: %w", path, err)
	}
	return "remove", nil
}

// runRevertJSON performs the revert and emits a JSON result describing each
// file restored, removed, preserved, or skipped per target.
func runRevertJSON(cmd *cobra.Command, cfg *config.Config, b spec.Bundle, opts revertOptions) error {
	opts.keepGoing = true
	records, failures := collectRevert(cfg, b, opts, outputFor(cmd).Notes)

	out := jsonOutput{Version: "1", Command: "revert", DryRun: opts.dryRun}
	for _, rec := range records {
		file := fileRecord{Target: rec.target, Path: rec.path, Action: rec.action}
		switch {
		case rec.restoreOnly:
			if rec.action == "restore" {
				out.Writes = append(out.Writes, file)
			}
		case rec.action == "skip" || rec.action == "preserve" || rec.action == "keep":
			out.Skipped = append(out.Skipped, file)
		default:
			out.Writes = append(out.Writes, file)
		}
	}
	for _, f := range failures {
		out.Errors = append(out.Errors, errorRecord{Target: f.target, Message: f.message})
	}
	if err := emitJSON(cmd, out); err != nil {
		return err
	}
	// The report lists every error; the exit code says there was one.
	if len(out.Errors) > 0 {
		return fmt.Errorf("%s: %s", out.Errors[0].Target, out.Errors[0].Message)
	}
	return nil
}

// alreadyHandled reports whether revert already handled path, and marks it
// handled. A second pass over a restored file finds no backup, so with
// --force it would delete the bytes the first pass put back.
//
// Two paths can name one file through a linked folder, as a shared
// skill does, so the file is known by where its folder really is.
func alreadyHandled(seen map[string]bool, path string) bool {
	key := filepath.Clean(path)
	if dir, err := filepath.EvalSymlinks(filepath.Dir(key)); err == nil {
		key = filepath.Join(dir, filepath.Base(key))
	}
	if seen[key] {
		return true
	}
	seen[key] = true
	return false
}

// missingRecordedBackups finds intact sync backups whose output no longer exists.
func missingRecordedBackups(cfg *config.Config) []string {
	var paths []string
	for bak, sum := range readStateFile(".").Backups {
		if !strings.HasSuffix(bak, ".bak") || filepath.IsAbs(bak) {
			continue
		}
		p := strings.TrimSuffix(bak, ".bak")
		clean := filepath.Clean(p)
		if clean == "." || !filealias.RelativePathBelow(clean) || cfg.IsUnmanaged(p) || underSymlinkedDir(p) {
			continue
		}
		if _, err := os.Lstat(p); !errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if sum == "" || ledger.FileSum(bak) != sum {
			continue
		}
		paths = append(paths, p)
	}
	slices.Sort(paths)
	return paths
}
