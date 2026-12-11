package cli

import (
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/chemaclass/agnostic-ai/internal/adapters"
	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/errs"
	"github.com/chemaclass/agnostic-ai/internal/ledger"
	"github.com/chemaclass/agnostic-ai/internal/projectfs"
	"github.com/chemaclass/agnostic-ai/internal/spec"
)

func newSyncCmd() *cobra.Command {
	var f syncFlags

	cmd := &cobra.Command{
		Use:   "sync",
		Args:  cobra.NoArgs,
		Short: "Emit per-target configs from agnostic specs.",
		Example: `  # Emit every target listed in agnostic-ai.yaml
  agnostic-ai sync

  # Emit only Claude and Cursor
  agnostic-ai sync --only claude,cursor

  # Emit everything except Codex
  agnostic-ai sync --except codex

  # Show changed targets and a short report
  agnostic-ai sync -v

  # Run sync again and show every target, path, and coverage note
  agnostic-ai sync -vv

  # Preview without writing
  agnostic-ai sync --dry-run

  # Preview only the changed lines, without writing
  agnostic-ai sync --dry-run --diff

  # CI gate: non-zero exit when output drifts from specs
  agnostic-ai sync --check

  # Show a unified diff of every drifted file
  agnostic-ai sync --check --diff

  # Emit GitHub Actions annotations so drift surfaces inline on the PR
  agnostic-ai sync --check --format=github

  # Back up each existing file to <path>.bak before overwriting
  agnostic-ai sync --backup

  # From a post-checkout hook: leave hand-edited outputs in place and name them
  agnostic-ai sync --keep-edits

  # Structured per-target diff (added/changed counts) without writing
  agnostic-ai sync --plan

  # Per-target counts, then a unified diff of each changed file
  agnostic-ai sync --plan --diff

  # Preview user-level changes and fail on drift
  agnostic-ai sync --scope user --plan --check

  # Machine-readable output for CI dashboards and editor extensions
  agnostic-ai sync --json

  # After moving generated files into the managed .gitignore block, stop tracking them
  agnostic-ai sync --untrack`,
		// Flag checks run in PreRunE, before the guided upgrade can ask
		// anything in RunE.
		PreRunE: func(cmd *cobra.Command, _ []string) error {
			checked := f
			checked.formatSet = cmd.Flags().Changed("format")
			return validateSyncFlags(checked)
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			return runSyncCommand(cmd, f)
		},
	}
	cmd.Flags().StringSliceVarP(&f.targets, "target", "t", nil, "Targets to emit (default: all in config)")
	cmd.Flags().StringSliceVar(&f.only, "only", nil, "Emit only these targets (comma-separated); mutually exclusive with --except")
	cmd.Flags().StringSliceVar(&f.except, "except", nil, "Emit all configured targets except these (comma-separated); mutually exclusive with --only")
	cmd.Flags().BoolVar(&f.dryRun, "dry-run", false, "Print outputs instead of writing")
	cmd.Flags().BoolVar(&f.check, "check", false, "Compare emitted output to disk; non-zero exit on drift")
	cmd.Flags().BoolVar(&f.diff, "diff", false, "Requires --check, --plan, or --dry-run; prints a unified diff per drifted file (default: counts only, so CI logs stay lean)")
	cmd.Flags().StringVar(&f.format, "format", checkFormatHuman, "With --check, drift report format: 'human' or 'github' (GitHub Actions ::error annotations)")
	cmd.Flags().StringVar(&f.against, "against", "", "With --check, compare what Git holds instead of the working tree: 'index' (staged, for pre-commit hooks) or 'HEAD' (the last commit, for CI). Only outputs Git tracks are compared.")
	cmd.Flags().BoolVar(&f.plan, "plan", false, "Show per-target added/changed counts without writing; with --diff, then a unified diff per changed file")
	cmd.Flags().BoolVar(&f.backup, "backup", false, "Copy each existing target file to <path>.bak before overwriting (consumed by 'agnostic-ai revert'; clear leftover .bak with 'agnostic-ai cleanup --backups')")
	cmd.Flags().BoolVar(&f.keepEdits, "keep-edits", false, "Leave each output edited since the last sync in place and list it, writing the rest (for post-checkout and post-merge hooks)")
	cmd.Flags().BoolVar(&f.untrack, "untrack", false, "Remove a generated path from git's index when it is also gitignored (git rm --cached, working tree untouched). Not with --check, --plan, --dry-run, --watch, or --scope user.")
	cmd.Flags().BoolVar(&f.allowEmptyTargets, "allow-empty-targets", false, "With an empty targets list, remove every file sync generated instead of keeping them; with --dry-run, name each file it would remove. Not with --check, --plan, --watch, or --scope user.")
	cmd.Flags().StringVar(&f.gitignoreFlag, "gitignore", "", "Override config: 'on' or 'off' to manage the .gitignore block this run.")
	cmd.Flags().BoolVar(&f.watch, "watch", false, "Re-emit on spec changes (Ctrl+C to exit)")
	cmd.Flags().BoolVar(&f.watchPoll, "watch-poll", false, "Force polling instead of fsnotify (use on filesystems where fsnotify is unreliable, e.g. some network mounts)")
	cmd.Flags().BoolVar(&f.jsonOut, "json", false, "Output as JSON for machine consumption")
	cmd.Flags().BoolVar(&f.allTargets, "all", false, "Sync every configured target without prompting (skip the first-sync target picker)")
	cmd.Flags().IntVar(&f.jobs, "jobs", 0, "Number of targets to emit in parallel (0 = one per CPU; 1 = serial). Output is identical regardless.")
	addScopeFlag(cmd, &f.userLevel, "Sync user-level instructions, rules, hooks, skills, and native agents")
	registerTargetCompletion(cmd)
	return cmd
}

// previewOptions are what the sync previews do differently. tree is set
// under --against, which compares what Git holds, not these files.
// removals adds the files an empty targets list removes. keepEdits leaves
// edited merged files out of the leftovers, as the sync would.
type previewOptions struct {
	builtins          *builtinLayerResolver
	files             projectfs.Access
	output            runOutput
	tree              *againstTree
	removals          func([]driftReport) ([]driftReport, error)
	keepEdits         bool
	showPreviewNotes  bool
	sharedOutputCheck *adapters.Session
}

// previewDrift runs the steps every sync preview shares, in order: reset
// the drops, check hand-written instructions, capture the drift, add the
// merged leftovers, and read the coverage notes of this capture.
func previewDrift(cfg *config.Config, bundle spec.Bundle, targets []string, backup bool, gitignoreFlag string, ledger ledger.LedgerSnapshot, opts previewOptions) ([]driftReport, syncDrops, error, error) {
	out := opts.output.OrDefault(defaultOutput)
	resetDrops(out)
	if opts.tree == nil {
		readers := targets
		if len(readers) == 0 {
			readers = cfg.Targets
		}
		if err := keepHandWrittenInstructionsWithAccess(cfg, bundle, readers, ledger.State.Outputs, backup, false, opts.files, opts.builtins); err != nil {
			return nil, syncDrops{}, nil, withoutNothingWritten(err)
		}
	}
	var guard func(*targetRenders, *config.Config) error
	if opts.tree == nil {
		guard = func(renders *targetRenders, readerCfg *config.Config) error {
			readers := targets
			if len(readers) == 0 {
				readers = readerCfg.Targets
			}
			unledgered := unledgeredMCPFiles(renders, readerCfg, readers, ledger.State.Outputs)
			if opts.sharedOutputCheck != nil {
				editGuardFor(opts.keepEdits, ledger.State).backingUpMCPFiles(unledgered).apply(opts.sharedOutputCheck)
			}
			return keepHandWrittenMCPOutputs(readerCfg, unledgered, backup, false)
		}
	}
	reports, err := collectGuardedDriftWithWarnings(ledger, cfg, bundle, targets, nil, gitignoreFlag, guard, out.Err, out, opts.files)
	if err != nil {
		return nil, syncDrops{}, nil, withoutNothingWritten(err)
	}
	if opts.removals != nil {
		if reports, err = opts.removals(reports); err != nil {
			return nil, syncDrops{}, nil, err
		}
	}
	if opts.tree == nil {
		if reports, err = previewMergedLeftovers(reports, ledger.State, cfg.Sync.Unmanaged, opts.keepEdits); err != nil {
			return nil, syncDrops{}, nil, err
		}
	} else if reports, err = opts.tree.recollect(reports, targets, gitignoreFlag, &out); err != nil {
		return nil, syncDrops{}, nil, err
	}
	drops, notesErr := checkCoverageNotes(cfg, targets, opts.showPreviewNotes, out)
	return reports, drops, notesErr, nil
}

// syncFlags are the flags of `agnostic-ai sync`.
type syncFlags struct {
	targets, only, except                                  []string
	dryRun, check, plan, backup, keepEdits, untrack        bool
	watch, watchPoll, jsonOut, allTargets, diff, userLevel bool
	allowEmptyTargets                                      bool
	gitignoreFlag, format, against                         string
	jobs                                                   int
	// formatSet marks a --format the command line gave, even one equal
	// to the default.
	formatSet bool
}

// writes reports whether the run may write files, so it takes the lock.
func (f syncFlags) writes() bool {
	return !f.check && !f.plan && !f.dryRun
}

// filtered reports whether the command line narrowed the targets.
func (f syncFlags) filtered() bool {
	return len(f.targets) > 0 || len(f.only) > 0 || len(f.except) > 0
}

func runSyncCommand(cmd *cobra.Command, f syncFlags) error {
	out := outputFor(cmd)
	if f.jsonOut {
		out.Out = io.Discard
	}
	f.formatSet = cmd.Flags().Changed("format")
	if err := validateSyncFlags(f); err != nil {
		return err
	}
	if f.userLevel {
		return runUserSync(cmd, userSyncOptions{targets: f.targets, only: f.only, except: f.except, dryRun: f.dryRun, check: f.check, backup: f.backup, plan: f.plan, watch: f.watch, watchPoll: f.watchPoll, jsonOut: f.jsonOut, allTargets: f.allTargets, diff: f.diff, format: f.format, formatSet: f.formatSet, gitignore: f.gitignoreFlag, jobs: f.jobs})
	}
	if err := refuseUserSource(".", userHomeSyncRemedy); err != nil {
		return err
	}
	if err := exceptLeftNoneEarly(f); err != nil {
		return err
	}

	var tree *againstTree
	if f.against != "" {
		entered, err := enterAgainstTree(f.against)
		if err != nil {
			return err
		}
		tree = entered
		defer tree.leave()
	}
	if tree == nil {
		if err := stopOnMissingPacks("."); err != nil {
			return err
		}
	}
	// The preview stops with the same words as the run that locks.
	if tree == nil {
		if err := checkSpecFolderForLock("."); err != nil {
			return err
		}
	}
	// The state file lists every output, so one read serves the
	// whole run. --against reads the trees it enters instead.
	var read *ledger.LedgerSnapshot
	if f.writes() {
		if !f.watch {
			if err := preflightClaudeSettings(f, requirementsFor(cmd)); err != nil {
				return err
			}
		}
		command := "sync"
		if f.watch {
			command += " --watch"
		}
		lock, err := openProjectLock(".", command)
		if err != nil {
			return err
		}
		defer func() { _ = lock.Close() }()
		if tree == nil {
			l := readLedger(".")
			if err := l.RefuseNewer(); err != nil {
				return err
			}
			read = &l
		}
		if err := ensureManagedGitignore("."); err != nil {
			return fmt.Errorf("ignore project lock: %w", err)
		}
	} else if !f.check {
		if err := checkProjectLockPath("."); err != nil {
			return err
		}
	}
	// Under -v the write pass prints its load lines after its
	// report, so they wait for it.
	holdLoadLines := out.Verbosity == levelVerbose && f.writes() && !f.jsonOut
	load := func() (projectLoad, error) {
		var held strings.Builder
		loadOut := out
		if holdLoadLines {
			loadOut.Out = &held
		}
		cfg, bundle, err := loadProjectWithRequirements(".", requirementsFor(cmd), loadOut)
		return projectLoad{cfg: cfg, bundle: bundle, log: held.String()}, err
	}
	project, err := load()
	if err != nil {
		return err
	}
	warnShadowedSpecs(cmd.ErrOrStderr(), project.bundle)
	cfg := project.cfg
	if noTargetsKept(cfg) && !f.allowEmptyTargets && !f.watch {
		return runEmptyTargets(cmd, f, cfg, tree)
	}
	if tree == nil && read == nil {
		l := readLedger(".")
		read = &l
	}
	ledger := func() ledger.LedgerSnapshot {
		if read != nil {
			return *read
		}
		return readLedger(".")
	}
	run := syncRun{cmd: cmd, output: out, f: f, cfg: cfg, bundle: project.bundle, project: project, tree: tree, ledger: ledger}
	base, picked, err := pickSyncTargets(cmd, f, cfg, ledger)
	if err != nil {
		return err
	}
	if picked {
		// The picker saved the targets to the config.
		if run.project, err = load(); err != nil {
			return err
		}
	}
	if run.effective, err = filterTargets(base, f.only, f.except); err != nil {
		return err
	}
	if err := exceptLeftNone(run.effective, f.except); err != nil {
		return err
	}
	// A preview of a tool use has not imported yet would pass while
	// the next write would replace its native config.
	if tree == nil {
		if err := ledger().RefuseNewer(); err != nil {
			return err
		}
		if err := stopOnPendingImports(ledger().State, cfg); err != nil {
			return err
		}
	}
	return run.dispatch()
}

// exceptLeftNone fails when --except removed every target. An empty
// list means "the config targets" further down, so excluding everything
// would otherwise sync everything.
func exceptLeftNone(effective, except []string) error {
	if len(except) == 0 || len(effective) > 0 {
		return nil
	}
	return errs.Coded(errs.CodeFlagConflict, "--except leaves no target to sync: it excludes %s; drop one from --except", strings.Join(onceEach(except), ", "))
}

// exceptLeftNoneEarly runs exceptLeftNone before the lock and the
// .gitignore block are written, so a rejected selection changes nothing.
// The previews run it too, as they check the lock path. --check checks
// after loading the config it reads, which under --against is the one Git
// holds. A config that does not load is left for the run to report.
func exceptLeftNoneEarly(f syncFlags) error {
	if len(f.except) == 0 || f.check {
		return nil
	}
	base := f.targets
	if len(base) == 0 {
		cfg, _, err := config.LoadWithSources(".")
		if err != nil || noTargetsKept(cfg) {
			return nil
		}
		base = cfg.Targets
	}
	effective, err := filterTargets(base, nil, f.except)
	if err != nil {
		return nil
	}
	return exceptLeftNone(effective, f.except)
}

// validateSyncFlags rejects flag combinations sync cannot honor, in a
// fixed order so the first conflict named stays the same. --scope user
// checks the rest of its flags itself.
func validateSyncFlags(f syncFlags) error {
	if f.jobs < 0 {
		return errs.Coded(errs.CodeFlagConflict, "--jobs: want 0 (one per CPU) or more, got %d", f.jobs)
	}
	if f.allowEmptyTargets && (f.check || f.plan || f.watch || f.userLevel) {
		return errs.Coded(errs.CodeFlagConflict, "--allow-empty-targets cannot be combined with --check, --plan, --watch, or --scope user")
	}
	if f.keepEdits && (f.check || f.plan || f.watch || f.userLevel) {
		return errs.Coded(errs.CodeFlagConflict, "--keep-edits cannot be combined with --check, --plan, --watch, or --scope user")
	}
	if err := validateAgainst(f.against, f.check, f.plan, f.watch, f.userLevel); err != nil {
		return err
	}
	if f.untrack && (f.check || f.plan || f.dryRun || f.watch || f.userLevel) {
		return errs.Coded(errs.CodeFlagConflict, "--untrack cannot be combined with --check, --plan, --dry-run, --watch, or --scope user")
	}
	if f.userLevel {
		return nil
	}
	if err := validateGitignoreFlag(f.gitignoreFlag); err != nil {
		return err
	}
	if err := validateCheckFormat(f.format); err != nil {
		return err
	}
	// Each flag below did nothing in these combinations, so the run
	// looked like it honored them.
	if (f.formatSet || f.format != checkFormatHuman) && !f.check {
		return errs.Coded(errs.CodeFlagConflict, "--format requires --check")
	}
	if f.watchPoll && !f.watch {
		return errs.Coded(errs.CodeFlagConflict, "--watch-poll requires --watch")
	}
	if f.plan && f.dryRun {
		return errs.Coded(errs.CodeFlagConflict, "--plan cannot be combined with --dry-run")
	}
	if f.watch && f.plan {
		return errs.Coded(errs.CodeFlagConflict, "--watch and --plan are incompatible")
	}
	if len(f.only) > 0 && len(f.except) > 0 {
		return errs.Coded(errs.CodeFlagConflict, "--only and --except are mutually exclusive")
	}
	if f.watch && f.check {
		return errs.Coded(errs.CodeFlagConflict, "--watch and --check are incompatible")
	}
	if f.diff && (f.watch || f.keepEdits) {
		return errs.Coded(errs.CodeFlagConflict, "--diff cannot be combined with --watch or --keep-edits")
	}
	if f.jsonOut && (f.watch || f.diff) {
		return errs.Coded(errs.CodeFlagConflict, "--json cannot be combined with --watch or --diff")
	}
	if f.diff && !f.check && !f.dryRun && !f.plan {
		return errs.Coded(errs.CodeFlagConflict, "--diff requires --check, --plan, or --dry-run; add --check to preview drift without writing")
	}
	return nil
}

// runEmptyTargets handles a config whose targets list is empty without
// --allow-empty-targets: it keeps every generated file and says so, and
// --check fails while generated files remain.
func runEmptyTargets(cmd *cobra.Command, f syncFlags, cfg *config.Config, tree *againstTree) error {
	kept := false
	if f.check {
		ledger := readLedger(".")
		if tree == nil {
			if err := ledger.CheckError(); err != nil {
				return err
			}
		}
		kept = generatedFilesKept(cfg, ledger)
		if tree == nil && ledger.Missing() {
			kept = true
		}
		if tree != nil {
			dropped, _, err := tree.droppedOutputs(false, nil, requirementsFor(cmd), outputFor(cmd))
			if err != nil {
				return err
			}
			for _, p := range dropped {
				if !inSpecsFolder(p) {
					kept = true
				}
			}
		}
	}
	if f.jsonOut {
		command := "sync"
		switch {
		case f.check:
			command = "sync --check"
		case f.plan:
			command = "sync --plan"
		case f.dryRun:
			command = "sync --dry-run"
		}
		if err := writeEmptyTargetsJSON(cmd, command, f.check && kept); err != nil {
			return err
		}
		if f.check && kept {
			return errEmptyTargetsCheck()
		}
		return nil
	}
	if f.check && kept {
		if f.format == checkFormatGitHub {
			_, _ = fmt.Fprintf(cmd.OutOrStdout(), "::error::%s\n", githubData(errEmptyTargetsCheck().Error()))
		}
		return errEmptyTargetsCheck()
	}
	if len(f.targets) > 0 {
		warnEmptyTargetsIgnoring(cmd.ErrOrStderr())
	} else {
		warnEmptyTargets(cmd.ErrOrStderr())
	}
	return nil
}

// pickSyncTargets returns the targets this run starts from, before
// --only and --except, and whether the first-sync picker chose them.
func pickSyncTargets(cmd *cobra.Command, f syncFlags, cfg *config.Config, ledger func() ledger.LedgerSnapshot) ([]string, bool, error) {
	// A config target may name an external adapter a teammate has
	// not installed, so emit only warns about it. A name typed on
	// the command line is a request, and a typo must not pass as
	// "up to date".
	if err := resolveRequestedTargets(f.targets); err != nil {
		return nil, false, err
	}
	base := f.targets
	if len(base) == 0 {
		base = cfg.Targets
	}
	picked := false
	if f.writes() && !f.allTargets && !f.filtered() && shouldPromptTargetSelectionFor(ledger(), cfg) {
		pickerOut := cmd.OutOrStdout()
		if f.jsonOut {
			pickerOut = cmd.ErrOrStderr()
		}
		chosen, err := firstSyncTargetSelection(".", cmd.InOrStdin(), pickerOut)
		if err != nil {
			return nil, false, err
		}
		if len(chosen) > 0 {
			base, picked = chosen, true
		}
	}
	return base, picked, nil
}

// syncRun is one project sync after its flags, lock, project, and
// targets are settled. cfg and bundle are the project as first loaded;
// project is the one the write pass uses, reloaded after the picker.
type syncRun struct {
	output    runOutput
	cmd       *cobra.Command
	f         syncFlags
	cfg       *config.Config
	bundle    spec.Bundle
	project   projectLoad
	effective []string
	tree      *againstTree
	ledger    func() ledger.LedgerSnapshot
}

func (r syncRun) dispatch() error {
	f := r.f
	if f.plan || f.check || f.jsonOut && f.dryRun {
		warnBareCapabilitiesTo(r.cmd.ErrOrStderr(), r.cfg, r.bundle, r.effective, r.output)
	}
	if f.plan {
		return r.plan()
	}
	if f.check {
		return r.checkDrift()
	}
	if f.watch {
		release := cancelOnSignal(r.cmd.Context())
		// The cancel is how watching stops, not a failure.
		defer func() { _ = release() }()
		return watchSync(r.cmd.Context(), 200*time.Millisecond, ".", watchTargets(f.targets, f.only, f.except, r.effective), watchOptions{output: r.output, requirements: requirementsFor(r.cmd), dryRun: f.dryRun, backup: f.backup, gitignoreFlag: f.gitignoreFlag, jobs: f.jobs}, f.watchPoll)
	}
	if f.dryRun && f.diff {
		reports, _, notesErr, err := r.preview(previewOptions{removals: r.withEmptyTargetsRemovals})
		if err != nil {
			return err
		}
		printDriftDiffs(r.cmd, reports)
		printDriftRemovals(r.cmd, reports)
		return notesErr
	}
	if f.jsonOut && f.dryRun {
		reports, drops, notesErr, err := r.preview(previewOptions{removals: r.withEmptyTargetsRemovals, keepEdits: f.keepEdits})
		if err != nil {
			return err
		}
		return printSyncPlanJSON(r.cmd, "sync --dry-run", reports, true, drops, notesErr)
	}
	opts := syncRunOptions{output: r.output, requirements: requirementsFor(r.cmd), dryRun: f.dryRun, backup: f.backup, keepEdits: f.keepEdits, untrack: f.untrack, gitignoreFlag: f.gitignoreFlag, jobs: f.jobs}
	if f.jsonOut {
		return runSyncJSON(r.cmd, ".", r.ledger(), r.project, r.effective, opts)
	}
	if f.dryRun && f.allowEmptyTargets && noTargetsKept(r.cfg) {
		return r.previewEmptyTargets(opts)
	}
	return runSyncPassWith(".", r.ledger(), &r.project, r.effective, opts)
}

func (r syncRun) preview(opts previewOptions) ([]driftReport, syncDrops, error, error) {
	opts.output = r.output
	opts.showPreviewNotes = !r.f.jsonOut && (r.f.plan || r.f.check)
	if opts.tree == nil && (r.f.check || r.f.dryRun) {
		opts.sharedOutputCheck = newMainSession(r.cfg, false, editGuard{}, r.output)
	}
	reports, drops, notesErr, err := previewDrift(r.cfg, r.bundle, r.effective, r.f.backup, r.f.gitignoreFlag, r.ledger(), opts)
	if err != nil || opts.sharedOutputCheck == nil {
		return reports, drops, notesErr, err
	}
	for _, report := range reports {
		for _, file := range report.changed() {
			if err := opts.sharedOutputCheck.PreviewSharedOutput(file); err != nil {
				refusal := fmt.Errorf("sync will refuse this output: %w", err)
				if r.f.jsonOut {
					return nil, drops, errors.Join(notesErr, refusal), nil
				}
				return nil, drops, notesErr, refusal
			}
		}
	}
	return reports, drops, notesErr, nil
}

// plan prints per-target counts, and with --check still gates, so a CI
// step that asks for the short report does not pass on drift.
func (r syncRun) plan() error {
	reports, drops, notesErr, err := r.preview(previewOptions{})
	if err != nil {
		return err
	}
	var driftErr error
	if r.f.check && slices.ContainsFunc(reports, driftReport.hasDrift) {
		driftErr = errDriftDetected()
	}
	// The ignore files are listed but never gate --check, which does not
	// compare them either; sync reports their errors.
	if resolveGitignore(r.cfg, r.f.gitignoreFlag) {
		cfg := *r.cfg
		cfg.Gitignore.Enabled = true
		ignores, err := planIgnoreFiles(".", &cfg, r.bundle, r.effective, reports, r.ledger())
		if err != nil {
			_, _ = fmt.Fprintf(r.cmd.ErrOrStderr(), "! cannot plan the ignore files: %v\n", err)
		} else {
			reports = withIgnorePlan(reports, ignores)
		}
	}
	if r.f.check {
		notesErr = errors.Join(notesErr, r.ledger().CheckError())
	}
	if r.f.jsonOut {
		return errors.Join(printSyncPlanJSON(r.cmd, "sync --plan", reports, false, drops, notesErr), driftErr)
	}
	printSyncPlan(r.cmd, reports)
	if r.f.diff {
		printDriftDiffs(r.cmd, reports)
		printDriftRemovals(r.cmd, reports)
	}
	return errors.Join(notesErr, driftErr)
}

// checkDrift fails on drift between the specs and the files, or under
// --against, what Git holds.
func (r syncRun) checkDrift() error {
	f, cmd, cfg, tree := r.f, r.cmd, r.cfg, r.tree
	reports, drops, notesErr, err := r.preview(previewOptions{tree: tree})
	if err != nil {
		return err
	}
	// --against compares what Git holds, and Git does not hold the
	// ledger, so a hook gating a commit only hears about it.
	if tree == nil {
		notesErr = errors.Join(notesErr, r.ledger().CheckError())
	} else if err := ledgerReader().UnparsableLedger(tree.origin); err != nil {
		_, _ = fmt.Fprintf(cmd.ErrOrStderr(), "! %v; run agnostic-ai sync to rebuild the ledger\n", err)
	}
	var linkFailures []againstSkillLinkFailure
	if tree != nil {
		dropped, note, err := tree.droppedOutputs(f.filtered(), reports, requirementsFor(cmd), r.output.OrDefault(defaultOutput))
		if err != nil {
			return err
		}
		if note != "" && r.output.OrDefault(defaultOutput).Verbosity >= levelDefault {
			_, _ = fmt.Fprintf(cmd.ErrOrStderr(), "note: %s\n", note)
		}
		linkFailures, err = tree.diagnoseSkillLinks(cfg, reports)
		if err != nil {
			return err
		}
		notesErr = errors.Join(notesErr, againstSkillLinkError(linkFailures))
		if reports, err = tree.trackedDrift(reports, dropped); err != nil {
			return err
		}
		markAgainst(reports, f.against)
		unmanaged, err := tree.trackedUnmanaged(cfg)
		if err != nil {
			return err
		}
		if len(unmanaged) > 0 {
			reports = append(reports, driftReport{Target: "unmanaged", Unmanaged: unmanaged})
		}
	}
	if slices.ContainsFunc(reports, driftReport.hasDrift) {
		links := trackedLinks
		if tree != nil {
			links = tree.exportedLinks
		}
		inputs, err := projectInputs(cfg)
		if err != nil {
			return err
		}
		plain, err := plainFileLinkFailures(".", links(), checkedPaths(inputs, reports), linkFailures, f.against)
		if err != nil {
			return err
		}
		notesErr = errors.Join(notesErr, againstSkillLinkError(plain))
		linkFailures = append(linkFailures, plain...)
	}
	if f.jsonOut {
		return printSyncCheckJSON(cmd, reports, drops, notesErr)
	}
	for _, failure := range linkFailures {
		if f.format == checkFormatGitHub {
			_, _ = fmt.Fprintf(cmd.OutOrStdout(), "::error file=%s::%s\n", githubProp(failure.path), githubData(failure.message))
		} else {
			_, _ = fmt.Fprintln(cmd.ErrOrStderr(), failure.message)
		}
	}
	err = reportCheckDrift(cmd, reports, f.format, f.diff)
	if err != nil && tree != nil && regeneratedDrift(reports) {
		err = errors.New(againstHint(f.against))
	}
	return errors.Join(err, notesErr)
}

// withEmptyTargetsRemovals adds the files --allow-empty-targets removes.
// The drift reports keep every file when targets is empty, so they name
// none of them.
func (r syncRun) withEmptyTargetsRemovals(reports []driftReport) ([]driftReport, error) {
	if !r.f.allowEmptyTargets || !noTargetsKept(r.cfg) {
		return reports, nil
	}
	links, err := plannedSkillLinks(r.cfg, r.bundle, r.effective)
	if err != nil {
		return nil, err
	}
	return append(reports, emptyTargetsRemovals(r.cfg, r.ledger(), reports, links, r.f.keepEdits)), nil
}

// previewEmptyTargets runs the dry-run pass for an empty targets list
// under --allow-empty-targets, then names each file the sweep it skips
// would remove.
func (r syncRun) previewEmptyTargets(opts syncRunOptions) error {
	if err := runSyncPassWith(".", r.ledger(), &r.project, r.effective, opts); err != nil {
		return err
	}
	out := r.output.OrDefault(defaultOutput)
	resetDrops(out)
	reports, err := collectLoadedDriftWith(r.ledger(), r.cfg, r.bundle, r.effective, nil, r.f.gitignoreFlag, out)
	resetDrops(out)
	if err != nil {
		return err
	}
	if reports, err = r.withEmptyTargetsRemovals(reports); err != nil {
		return err
	}
	removals, err := previewMergedLeftovers(reports[len(reports)-1:], r.ledger().State, r.cfg.Sync.Unmanaged, r.f.keepEdits)
	if err != nil {
		return err
	}
	printDriftRemovals(r.cmd, removals)
	return nil
}
