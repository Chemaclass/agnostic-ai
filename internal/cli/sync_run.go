package cli

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/chemaclass/agnostic-ai/internal/adapters"
	"github.com/chemaclass/agnostic-ai/internal/adapters/claude"
	"github.com/chemaclass/agnostic-ai/internal/atomicfile"
	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/english"
	"github.com/chemaclass/agnostic-ai/internal/errs"
	"github.com/chemaclass/agnostic-ai/internal/gitquery"
	"github.com/chemaclass/agnostic-ai/internal/importer"
	"github.com/chemaclass/agnostic-ai/internal/ledger"
	"github.com/chemaclass/agnostic-ai/internal/projectfs"
	"github.com/chemaclass/agnostic-ai/internal/spec"
	"github.com/chemaclass/agnostic-ai/internal/term"
)

func runSyncOnceWithOptions(root string, targets []string, options syncRunOptions) error {
	gitquery.Reset()
	return runSyncPass(root, targets, options)
}

// resetSyncBuffers clears what an earlier pass left in the adapter buffers.
func resetSyncBuffers(outputs ...runOutput) {
	notes := selectOutput(outputs).Notes
	notes.ResetCapabilityWarnings()
	notes.ResetCoverageNotes()
	notes.TakeResolvedAliases()
	adapters.TakeMemorySeeds()
}

// prepareSyncTargets runs the checks and setup both `sync` and
// `sync --json` share before emitting: it queues the personal memory seed,
// stops on errors in the specs, and notes overlay files no target reads.
func prepareSyncTargets(out io.Writer, root string, prior ledger.LedgerSnapshot, cfg *config.Config, renders *targetRenders, targets []string, opts syncRunOptions) ([]string, map[string]string, error) {
	b := renders.b
	if !opts.dryRun {
		preparePersonalMemorySyncWithAccess(root, cfg, opts.files, opts.output.OrDefault(defaultOutput))
	}
	if len(targets) == 0 {
		targets = cfg.Targets
	}
	if err := stopOnSpecTypos(b, append(slices.Clone(cfg.Targets), targets...)); err != nil {
		return nil, nil, err
	}
	warnBareCapabilitiesTo(out, cfg, b, targets, opts.output.OrDefault(defaultOutput))
	if err := stopOnPendingImports(prior.State, cfg); err != nil {
		return nil, nil, err
	}
	if err := outputsInSourceTree(cfg.WithAdditionalTargets(targets...)); err != nil {
		return nil, nil, err
	}
	if err := keepHandWrittenInstructionsWithAccess(cfg, b, targets, prior.State.Outputs, opts.backup, opts.keepEdits, opts.files, opts.builtins); err != nil {
		return nil, nil, err
	}
	if err := keepHandWrittenMCPFiles(renders, cfg, targets, prior.State.Outputs, opts.backup, opts.keepEdits); err != nil {
		return nil, nil, err
	}
	found, err := findRenderedCollisions(renders, cfg, targets, root, prior.State.Backups)
	if err != nil {
		return nil, nil, err
	}
	if opts.dryRun {
		found.notePlannedReaders(renders, cfg, targets)
	}
	noteUnmanagedDoubleStar(cfg, root, opts.output.OrDefault(defaultOutput))
	noteClosingTargets(cfg, root, opts.output.OrDefault(defaultOutput))
	noteUnreadSpecFolders(root, cfg, opts.output.OrDefault(defaultOutput))
	return targets, found.winners, noteUnreadOverlays(root, opts.output.OrDefault(defaultOutput))
}

// syncRunOptions are the flags one sync pass runs with.
type syncRunOptions struct {
	files                              projectfs.Access
	builtins                           *builtinLayerResolver
	requirements                       requirementOptions
	output                             runOutput
	processWarnings                    io.Writer
	dryRun, backup, keepEdits, untrack bool
	gitignoreFlag                      string
	jobs                               int
	// quietWhenClean drops the report of a pass that changed nothing,
	// such as the watch's reconcile pass right after its first sync.
	quietWhenClean    bool
	hideRepeatedDrops bool
	// imported names the tools whose own config `use` imported earlier
	// in this run. An MCP file one of them read that the pass writes
	// again with the same servers is no hand edit.
	imported []string
	// skipWritesOutsideProject leaves alone every file outside the working
	// folder the pass would change: info/exclude, the personal memory
	// store and its seeds, the shared handoff store. The use preview sets
	// it for the real pass it runs in its copy, and plans those writes.
	skipWritesOutsideProject bool
}

func (opts syncRunOptions) processWarningWriter() io.Writer {
	if opts.processWarnings != nil {
		return opts.processWarnings
	}
	return os.Stderr
}

// runSyncPass is one sync pass. With keepEdits, an output edited since the
// last sync is left in place and named, and the rest is written. With
// untrack, a generated path git both tracks and ignores is removed from
// the index (not the working tree) after the sweep.
func runSyncPass(root string, targets []string, opts syncRunOptions) error {
	if err := stopOnMissingPacksWithWarnings(root, opts.processWarningWriter()); err != nil {
		return err
	}
	return runSyncPassWith(root, readLedgerWithAccess(root, opts.files), nil, targets, opts)
}

// projectLoad is a project the caller loaded under root. log holds the
// verbose lines the load printed while the caller held them back.
type projectLoad struct {
	cfg    *config.Config
	bundle spec.Bundle
	log    string
}

// view returns the project with a config the pass can change without
// changing the caller's.
func (p projectLoad) view() (*config.Config, spec.Bundle) {
	cfg := *p.cfg
	return &cfg, p.bundle
}

// runSyncPassWith is runSyncPass with the state file the caller read
// under root, and the project it loaded, or nil to load it here.
// Nothing writes the state file before the pass ends.
func runSyncPassWith(root string, prior ledger.LedgerSnapshot, project *projectLoad, targets []string, opts syncRunOptions) (retErr error) {
	if err := prior.RefuseNewer(); err != nil {
		return err
	}
	if opts.skipWritesOutsideProject {
		defer adapters.SkipWritesOutsideProject()()
	}
	start := time.Now()
	out := opts.output.OrDefault(defaultOutput)
	opts.output = out
	originalLog := out.Out
	var earlyMessages strings.Builder
	if out.Verbosity == levelVerbose && !opts.dryRun {
		out.Out = &earlyMessages
		defer func() { _, _ = fmt.Fprint(originalLog, earlyMessages.String()) }()
	}
	resetSyncBuffers(out)
	cfg, b, err := project.orLoad(root, opts.requirements, out, opts.files, opts.builtins, opts.processWarningWriter())
	if err != nil {
		return err
	}
	cfg.Gitignore.Enabled = resolveGitignore(cfg, opts.gitignoreFlag)
	prev := prior.State
	release := holdPriorState(root, prev)
	defer release()
	plan, err := prepareTextSyncTargets(root, prior, cfg, b, targets, opts, out)
	if err != nil {
		return err
	}
	effectiveTargets := plan.targets

	mainSess := newMainSession(cfg, opts.backup, plan.edits, out)
	mainSess.SetProjectFileAccess(opts.files)
	tx := textSyncTransaction{main: mainSess}
	if !opts.dryRun {
		mainSess.StartTransaction()
		defer func() { tx.finish(retErr, out.Err, opts.files) }()
	}
	gitignoreOn := !opts.dryRun && resolveGitignore(cfg, opts.gitignoreFlag)

	recordWrites := gitignoreOn || opts.dryRun
	emits, targetSessions, accepted, err := plan.emit(root, prior, opts, out, recordWrites, &tx)
	if err != nil {
		return err
	}

	w := newPassWrites(nil, out)
	w.addEmits(emits, opts.dryRun)
	if err := w.writeEntryPoints(mainSess, cfg, b, effectiveTargets, prev, opts, recordWrites); err != nil {
		return err
	}
	applied := plan.shared.apply(mainSess, opts.dryRun, out, opts.processWarningWriter())
	w.ledgerSession = adjustLedgerForLinks(w.ledgerSession, applied)
	ledger, kept, removed, stripped, sweepErr := sweepAndFinalizeLedger(mainSess, prev, w.ledgerSession, w.written, w.writers, w.merged, w.emitted, w.covers(cfg.Targets), opts.dryRun)
	if !opts.dryRun {
		w.noteWrittenReaders(cfg.WithAdditionalTargets(effectiveTargets...), b)
	}
	// No session writes after the sweep, so one read of the backups serves
	// the ignore files and the ledger.
	var backups map[string]string
	if !opts.dryRun {
		backups = syncBackups(prev.Backups, sessionPaths(tx.sessions, (*adapters.Session).Backups))
	}
	if gitignoreOn {
		ignores, err := writeSyncIgnores(root, cfg, b, effectiveTargets, w.gitignore, applied, ledger, sweepErr, w.emitted, w.covers(cfg.Targets), prior.Missing(), backups, opts.files, opts.builtins, opts.processWarningWriter(), out)
		tx.ignoreFiles = ignores.prior
		if err != nil {
			return err
		}
		w.report.updated = append(w.report.updated, ignores.changed...)
	}

	runTextSyncSeeds(opts.skipWritesOutsideProject, opts.dryRun, out)

	// Concurrent emission appends capability warnings / coverage notes in
	// completion order; re-sort them to the target sequence so the flushed
	// output below is byte-identical regardless of --jobs.
	out.Notes.OrderBufferedDropsByTarget(effectiveTargets)
	drops := newPassDrops(cfg, prev, accepted, opts.hideRepeatedDrops, out)
	drops.quietUnchanged = opts.quietWhenClean
	if out.Verbosity != levelVerbose {
		drops.flush(out)
	}
	holdKept := out.Verbosity == levelVerbose && !opts.dryRun
	var deferredMessages strings.Builder
	printKept := func(format string, args ...any) {
		if holdKept {
			_, _ = fmt.Fprintf(&deferredMessages, format, args...)
		} else {
			out.Keptf(format, args...)
		}
	}
	if sweepErr != nil {
		_, _ = fmt.Fprintf(out.Err, "! orphan sweep: %v\n", sweepErr)
	}
	if len(w.unresolved) > 0 && !opts.dryRun {
		printKept("  ~ skipped removing stale files: %s did not load; a sync that loads every target removes them\n", printableNames(w.unresolved))
	}
	w.reportSweep(printKept, removed, stripped, kept, ledger.merged, prev.OutputSums)
	allTargets := w.complete && coversAllConfiguredTargets(effectiveTargets, cfg.Targets)
	if !opts.dryRun {
		printUnledgered(printKept, keepUnledgered(cfg, prev, prior.Workdir(root, opts.files).Missing(), &ledger, w.written, allTargets))
	}
	printSessionEdits(printKept, tx.sessions, cfg, effectiveTargets, holdKept, out)
	if opts.dryRun {
		if out.Verbosity == levelVerbose {
			drops.flush(out)
		}
		if !opts.quietWhenClean {
			out.Summaryf("%s would sync %d target%s · %s\n", out.Tick(), len(w.emitted), english.Plural(len(w.emitted)), shortDuration(time.Since(start)))
		}
		return nil
	}
	// An --untrack failure reports an error without undoing completed writes.
	tx.writesCompleted = true
	w.recordSpecBaseline(&ledger, cfg, b, prev)
	ledger.specFileSums = importer.SyncedSpecFileSums(root, prev.SpecFileSums, b, importProvenanceTargets(emits, targetSessions, mainSess), cfg)
	ledger.importedFiles = prev.ImportedFiles
	untrackErr := w.reportGitChanges(root, cfg, ledger.outputs, applied, opts.untrack, sweepErr, opts.files.Git, out)
	recordModelAliases(&ledger, prev.ModelAliases, w.emitted, printKept, out)
	ledger.backups = backups
	digest, notesDigest := drops.record(&ledger, w.emitted, !allTargets)
	toList := unlistedTargets(prev, intersect(effectiveTargets, w.emitted))
	ledger.listed = carriedListed(prev)
	if out.Verbosity >= levelDefault && len(toList) > 0 {
		ledger.listed = append(slices.Clone(ledger.listed), toList...)
	}
	release()
	stateErr := w.recordTextSyncState(root, ledger, digest, notesDigest, opts.files, tx.sessions, applied)
	if out.Verbosity == levelVerbose {
		out.Out = originalLog
	}
	if out.Verbosity >= levelDefault && (!opts.quietWhenClean || w.report.filesChanged() > 0 || len(toList) > 0) {
		w.render(cfg, b, toList, time.Since(start), out)
	}
	if out.Verbosity == levelVerbose {
		_, _ = fmt.Fprint(out.Out, earlyMessages.String())
		earlyMessages.Reset()
		_, _ = fmt.Fprint(out.Out, deferredMessages.String())
		drops.flush(out)
	}
	return errors.Join(untrackErr, stateErr)
}

type textSyncPlan struct {
	cfg     *config.Config
	bundle  spec.Bundle
	targets []string
	winners map[string]string
	shared  *sharedSkillsState
	edits   editGuard
}

func prepareTextSyncTargets(root string, prior ledger.LedgerSnapshot, cfg *config.Config, b spec.Bundle, targets []string, opts syncRunOptions, out runOutput) (textSyncPlan, error) {
	renders := newTargetRendersWithAccess(cfg, b, out.Notes, opts.files)
	effectiveTargets, winners, err := prepareSyncTargets(out.Out, root, prior, cfg, renders, targets, opts)
	if err != nil {
		return textSyncPlan{}, err
	}
	warnOwnSpecs(cfg, b, effectiveTargets, out, opts.builtins)
	noteKeptLocalSpecs(renders.sess, cfg, b, effectiveTargets, out)
	shared, err := planSharedSkills(cfg, renders, effectiveTargets)
	if err != nil {
		return textSyncPlan{}, err
	}
	prior.Warn(opts.processWarningWriter())
	prev := prior.State
	unledgered := unledgeredMCPFiles(renders, cfg, effectiveTargets, prev.Outputs)
	edits := editGuardFor(opts.keepEdits, prev).backingUpMCPFiles(unledgered).
		trustingImportedMCPFiles(importedMCPBaselines(unledgered, renders, cfg, effectiveTargets, opts.imported))
	return textSyncPlan{cfg: cfg, bundle: b, targets: effectiveTargets, winners: winners, shared: shared, edits: edits}, nil
}

type textSyncTransaction struct {
	main *adapters.Session
	// Sessions are registered in write order and rolled back in reverse.
	sessions []*adapters.Session
	// No session logs the ignore files.
	ignoreFiles     []priorFile
	writesCompleted bool
}

func (tx *textSyncTransaction) finish(runErr error, stderr io.Writer, files projectfs.Access) {
	if runErr != nil && !tx.writesCompleted {
		_, _ = fmt.Fprintf(stderr, "! sync failed; rolling back partial writes\n")
		if err := errors.Join(rollbackSessions(tx.sessions), restoreFilesWithAccess(tx.ignoreFiles, files)); err != nil {
			_, _ = fmt.Fprintf(stderr, "! rollback: %v\n", err)
		}
	} else {
		commitSessions(tx.sessions)
	}
}

func (p textSyncPlan) emit(root string, prior ledger.LedgerSnapshot, opts syncRunOptions, out runOutput, recordWrites bool, tx *textSyncTransaction) ([]targetEmit, []*adapters.Session, []adapters.AcceptedNote, error) {
	reconciled, err := p.shared.reconcile(prior.State.Outputs, prior.Workdir(root, opts.files).State, opts.dryRun, out.Notes)
	tx.sessions = append(tx.sessions, reconciled) // written first (link removals), rolled back last
	if err != nil {
		return nil, nil, nil, err
	}

	// Emit every target concurrently (bounded by jobs) on its own session,
	// collecting per-target results in stable order. The first emit error
	// cancels the group and trips the rollback.
	// A dry run records its writes too, so it can tell which merged
	// files the sweep it skips would release.
	emits, targetSessions, emitErr := emitTargetsConcurrent(p.targets, p.bundle, p.cfg, opts.dryRun, opts.backup, recordWrites, true, opts.jobs, p.edits, p.winners, opts.files, out.Notes)
	for _, s := range targetSessions {
		if s != nil {
			tx.sessions = append(tx.sessions, s)
		}
	}
	tx.sessions = append(tx.sessions, tx.main) // written last (entry points), rolled back first
	if emitErr != nil {
		return nil, nil, nil, emitErr
	}
	normalizeSharedWriteAttribution(emits)
	accepted, notesErr := applyCoverageAccept(p.cfg, p.targets, out)
	if notesErr != nil {
		flushFailedCoverageNotes(out)
		return nil, nil, nil, notesErr
	}
	return emits, targetSessions, accepted, nil
}

func runTextSyncSeeds(skipWritesOutsideProject, dryRun bool, out runOutput) {
	switch {
	case skipWritesOutsideProject:
		for _, seed := range adapters.TakeMemorySeeds() {
			adapters.NoteSkippedWrite(adapters.SkippedWrite{Path: seed.To, Seed: &seed})
		}
	case !dryRun:
		runMemorySeeds(out)
	}
}

func (w *passWrites) recordTextSyncState(root string, ledger syncLedger, digest, notesDigest string, files projectfs.Access, sessions []*adapters.Session, applied []skillLink) error {
	flushed := append(w.report.changedPaths(), w.report.deleted...)
	for _, l := range applied {
		if l.changed {
			flushed = append(flushed, l.path)
		}
	}
	flushed = append(flushed, sessionPaths(sessions, (*adapters.Session).Backups)...)
	return recordSync(root, flushed, func() error {
		return writeStateFileWithAccess(root, w.report.filesChanged(), digest, notesDigest, ledger, files)
	})
}

// orLoad returns the project's config and bundle, and loads the project
// under root when the caller has not.
func (p *projectLoad) orLoad(root string, requirements requirementOptions, out runOutput, files projectfs.Access, builtins *builtinLayerResolver, warnings io.Writer) (*config.Config, spec.Bundle, error) {
	if p == nil {
		load := loadSpecLayers
		if files != (projectfs.Access{}) || builtins != nil {
			load = func(layers []spec.Layer) (spec.Bundle, error) {
				return spec.LoadLayeredWithAccess(layers, files)
			}
		}
		return loadProjectWarningWithAccess(root, load, out.Err, requirements, out, files, builtins, warnings, warnings)
	}
	_, _ = fmt.Fprint(out.Out, p.log)
	cfg, b := p.view()
	return cfg, b, nil
}

// warnOwnSpecs warns about mistakes in the project's own specs that still
// parse and emit. Pack specs are not the user's to edit; lint still
// reports them.
func warnOwnSpecs(cfg *config.Config, b spec.Bundle, targets []string, out runOutput, builtins *builtinLayerResolver) {
	// A mistyped key parses and emits, so without this line nothing in a
	// sync says the rule or agent lost its setting.
	var own []spec.Entry
	for _, e := range b.All() {
		if !strings.HasPrefix(e.Layer, "pack:") {
			own = append(own, e)
		}
	}
	// A source key may be read by a configured tool or one selected for this run.
	for _, f := range lintNearMissKeys(own, cfg.WithAdditionalTargets(targets...).Targets) {
		out.Summaryf("%s %s: %s\n", out.Bang(), filepath.ToSlash(f.Path), f.Message)
	}
	// Targets read a malformed globs as none, so the rule loads in every
	// session. A scoped rule already fails its scope check instead.
	var unscoped []spec.Entry
	for _, e := range own {
		if e.Kind == spec.KindRule && e.EffectiveScope() == "" {
			unscoped = append(unscoped, e)
		}
	}
	// An agent may name a user or plugin skill sync cannot see, so a
	// likely typo of a project skill only warns.
	for _, is := range agentSkillTypos(ownSpecs(b)) {
		out.Summaryf("%s %s: %s\n", out.Bang(), is.Path, is.Message)
	}
	// validate rejects these hooks, yet the write pass emits them: a
	// made-up event lands in every tool file and a hook with no event in
	// none. A warning, not routine status, so it survives --quiet. A
	// hook for none of this run's targets reaches no file here.
	var hooks []spec.Entry
	for _, e := range own {
		if e.Kind == spec.KindHook && slices.ContainsFunc(targets, e.EmitsTo) {
			hooks = append(hooks, e)
		}
	}
	for _, is := range lintHookEvents(hooks, targets, out) {
		out.Keptf("%s %s: %s\n", out.Bang(), filepath.ToSlash(is.Path), is.Message)
	}
	for _, f := range lintMalformedGlobs(unscoped) {
		out.Summaryf("%s %s: %s (%s); the rule loads in every session\n", out.Bang(), filepath.ToSlash(f.Path), f.Message, f.Code)
	}
	for _, c := range userNameClashesWithBuiltins(b, cfg, targets, builtins) {
		if c.silencedBy(cfg.Sync) == "" {
			out.Summaryf("%s %s\n", out.Bang(), c)
		}
	}
}

// passWrites gathers what the targets and entry points of one pass
// wrote, for the report, the ledger, and the ignore files. Text and JSON
// sync both build their ledger through it.
type passWrites struct {
	report        syncReport
	ledgerSession []string
	// writers maps each path a target wrote to the targets that wrote it.
	writers   map[string][]string
	written   map[string]string
	merged    map[string]ledger.MergedOutput
	gitignore []string
	// complete is false when a target did not load, or under --json
	// when a target, an entry point or the output manifest failed.
	complete            bool
	emitted, unresolved []string
	rows                []emitRow
	// json, when set, takes the file records of a `sync --json` pass in
	// place of the report. A failure there is recorded and the pass goes
	// on; a text pass stops on it.
	json   *jsonOutput
	output runOutput
}

// newPassWrites returns an empty pass, reporting to out when it is set.
func newPassWrites(out *jsonOutput, outputs ...runOutput) passWrites {
	return passWrites{written: map[string]string{}, writers: map[string][]string{}, merged: map[string]ledger.MergedOutput{}, complete: true, json: out, output: selectOutput(outputs)}
}

// addEmits records each target's writes. A text pass names a target that
// did not load on stderr and leaves it out of the emitted targets. A JSON
// pass records every failed target as an error and leaves it out of the
// emitted targets, so the sweep keeps its earlier outputs, but the writes
// it made before the error stay on disk and are ledgered like any other.
func (w *passWrites) addEmits(emits []targetEmit, dryRun bool) {
	for _, e := range emits {
		switch {
		case e.err != nil && w.json != nil:
			w.json.Errors = append(w.json.Errors, errorRecord{Target: e.target, Message: e.err.Error()})
			w.complete = false
		case e.err != nil && !e.resolved:
			_, _ = fmt.Fprintf(w.output.Err, "! %v\n", e.err)
			w.complete = false
			w.unresolved = append(w.unresolved, e.target)
			continue
		default:
			w.emitted = append(w.emitted, e.target)
		}
		w.gitignore = append(w.gitignore, e.recorded...)
		if dryRun {
			continue
		}
		recordLedgerWrites(e.writes, &w.ledgerSession, w.written)
		recordLedgerWriters(e.writes, e.target, w.writers)
		recordMergedWrites(e.writes, w.merged)
		w.addWrites(e.target, e.writes)
		if w.json == nil && w.output.Verbosity >= levelVerbose {
			created, updated, skipped := classifyDetailedWrites(e.writes)
			w.rows = append(w.rows, emitRow{target: e.target, created: created, updated: updated, skipped: skipped, dur: e.dur})
		}
	}
}

// touched reports whether this run wrote, matched or kept path.
func (w *passWrites) touched(path string) bool {
	if _, ok := w.written[path]; ok {
		return true
	}
	for written := range w.written {
		if samePath(written, path) {
			return true
		}
	}
	return false
}

// noteWrittenReaders runs after the sweep, when kept edits, stale files
// and workspace settings have their final contents.
func (w *passWrites) noteWrittenReaders(cfg *config.Config, b spec.Bundle) {
	if len(b.Rules) > 0 && slices.Contains(cfg.Targets, "codex") {
		path := adapters.CodexRuleDestination(cfg)
		if w.touched(path) {
			if content, err := os.ReadFile(path); err == nil {
				text := strings.ReplaceAll(string(content), "\r\n", "\n")
				adapters.NoteCodexGlobFallbacks(w.output.Notes, cfg, b, text)
			}
		}
	}
	if (w.touched("AGENTS.md") || w.touched(vscodeCopilotInstructions)) &&
		projectfs.FileExists("AGENTS.md") && projectfs.FileExists(vscodeCopilotInstructions) && adapters.VSCodeReadsRootAgentsNow(cfg) {
		noteVSCodeReadsBoth(w.output.Notes)
	}
}

// addWrites reports writes in the text report, or as file records of a
// JSON pass. The target "" is agnostic-ai's own files.
func (w *passWrites) addWrites(target string, writes []adapters.WrittenFile) {
	if w.json == nil {
		w.report.addWrites(target, writes)
		return
	}
	if target == "" {
		target = "agnostic-ai"
	}
	appendFileRecords(w.json, target, writes)
}

// covers reports whether the pass wrote every output of the configured
// targets, so the sweep may remove a prior output it did not write. A
// failed write leaves the pass partial whatever the targets: a target
// named only on the command line, an entry point after the failure, or
// the manifest was never written and would read as an orphan.
func (w *passWrites) covers(configured []string) bool {
	return w.complete && coversAllConfiguredTargets(w.emitted, configured)
}

// untrackSkippedNote says why --untrack untracked nothing.
const untrackSkippedNote = "--untrack skipped: this sync did not complete, so it untracked nothing; run a full sync to untrack"

// untrackAfter lists the outputs Git tracks and ignores, and with
// untrack takes them out of the index, once the pass completed and the
// sweep did not fail. An incomplete pass can still carry old outputs in
// the ledger, so it lists and untracks nothing.
func (w *passWrites) untrackAfter(root string, cfg *config.Config, outputs []string, links []skillLink, untrack bool, sweepErr error, queries *gitquery.Query) (stillTracked, removed []string, skipped bool, err error) {
	if !w.covers(cfg.Targets) || sweepErr != nil {
		return nil, nil, untrack, nil
	}
	candidates := trackedIgnoreCandidates(cfg, outputs)
	if len(links) > 0 {
		candidates = slices.Clone(candidates)
		for _, link := range links {
			for _, file := range link.outputs {
				candidates = append(candidates, filepath.Join(link.path, file))
			}
		}
	}
	stillTracked = gitTrackedAndIgnoredWithQueries(root, candidates, queries)
	if !untrack || len(stillTracked) == 0 {
		return stillTracked, nil, false, nil
	}
	removed, err = gitRmCached(root, stillTracked)
	return removeMatching(stillTracked, removed), removed, false, err
}

func (w *passWrites) recordSpecBaseline(ledger *syncLedger, cfg *config.Config, b spec.Bundle, prev ledger.SyncStateFile) {
	base := specSums(cfg, b, cfg.Targets)
	w.report.specs = diffSpecSums(specBaseline{prev.SpecSums, prev.SpecTargets}, base, bundleSpecKeys(b))
	// A partial run leaves other targets on older specs; keep the old
	// baseline so the run that updates them still names the change.
	ledger.specSums, ledger.specTargets = prev.SpecSums, prev.SpecTargets
	if coversAllConfiguredTargets(w.emitted, cfg.Targets) {
		ledger.specSums, ledger.specTargets = base.sums, base.targets
	}
}

func (w *passWrites) reportGitChanges(root string, cfg *config.Config, outputs []string, links []skillLink, untrack bool, sweepErr error, queries *gitquery.Query, out runOutput) error {
	trackedIgnored, untracked, untrackSkipped, untrackErr := w.untrackAfter(root, cfg, outputs, links, untrack, sweepErr, queries)
	if untrackSkipped {
		out.Keptf("%s %s\n", out.Bang(), untrackSkippedNote)
	}
	w.report.untracked = untracked
	if len(untracked) > 0 && out.Verbosity < levelDefault {
		out.Keptf("  %s %s\n", out.Bang(), untrackPullAdvice)
	}
	if untrackErr != nil {
		untrackErr = fmt.Errorf("untrack: %w", untrackErr)
	}
	w.report.trackedIgnored = trackedIgnored
	if out.Verbosity >= levelDefault {
		w.report.pending = removeMatching(gitPendingWithQueries(root, w.report.changedPaths(), queries), w.report.trackedIgnored)
	}
	return untrackErr
}

// fail returns err to stop a text pass. A JSON pass records it and goes
// on, so fail returns nil there.
func (w *passWrites) fail(err error) error {
	if w.json == nil {
		return err
	}
	w.json.Errors = append(w.json.Errors, errorRecord{Target: "agnostic-ai", Message: err.Error()})
	return nil
}

// writeEntryPoints writes the entry points serially through sess, after
// every target, so their ordering, dedupe, and gitignore capture stay
// stable regardless of --jobs, then the output manifest. A JSON pass that
// fails to write the entry points skips the manifest.
func (w *passWrites) writeEntryPoints(sess *adapters.Session, cfg *config.Config, b spec.Bundle, targets []string, prev ledger.SyncStateFile, opts syncRunOptions, record bool) error {
	if record {
		sess.StartRecording()
	}
	sess.StartDetailedRecording()
	entryFiles, err := writeEntryPointFiles(sess, cfg, b, targets, opts.dryRun, opts.output.OrDefault(defaultOutput), opts.builtins)
	if err != nil {
		entryWrites := sess.StopDetailedRecording()
		if record {
			w.gitignore = append(w.gitignore, sess.StopRecording()...)
		}
		if w.json == nil {
			return err
		}
		// The entry points written or skipped before the failure stay on
		// disk, so the ledger keeps them with their readers.
		w.complete = false
		recordLedgerWrites(entryWrites, &w.ledgerSession, w.written)
		recordEntryPointWriters(entryWrites, entryFiles, w.writers)
		w.addWrites("", entryWrites)
		return w.fail(err)
	}
	entryWrites := sess.StopDetailedRecording()
	if record {
		w.gitignore = append(w.gitignore, sess.StopRecording()...)
	}
	if opts.dryRun {
		// Like the sweep (see covers), release merged files only when the
		// pass is complete; otherwise another target may still own them.
		if w.covers(cfg.Targets) {
			return printMergedRewrites(prev, w.gitignore, opts.keepEdits, cfg.Sync.Unmanaged)
		}
		return nil
	}
	recordLedgerWrites(entryWrites, &w.ledgerSession, w.written)
	recordEntryPointWriters(entryWrites, entryFiles, w.writers)
	w.addWrites("", entryWrites)
	if w.json == nil {
		creditEntryPointReaders(cfg, &w.report, w.rows, w.emitted, entryWrites, entryFiles)
	}
	manifestWrites, err := writeOutputManifest(sess, cfg, w.written, w.complete && coversAllConfiguredTargets(targets, cfg.Targets), false)
	if err != nil {
		if err := w.fail(err); err != nil {
			return err
		}
		w.complete = false
	}
	recordLedgerWrites(manifestWrites, &w.ledgerSession, w.written)
	w.addWrites("", manifestWrites)
	w.ledgerSession = withAgnosticEntryPoint(w.ledgerSession)
	return nil
}

// render prints the pass report, the per-target rows under -v, and, on a
// target's first sync, what each tool now reads.
func (w *passWrites) render(cfg *config.Config, b spec.Bundle, toList []string, took time.Duration, outputs ...runOutput) {
	out := selectOutput(outputs)
	if out.Verbosity == levelVerbose {
		w.report.renderCompact(out.Out, len(w.emitted), took)
	} else {
		w.report.render(out.Out, len(w.emitted), took, out.Verbosity > levelVerbose)
	}
	if out.Verbosity >= levelVerbose && len(w.rows) > 0 {
		renderTargetRows(out.Out, w.rows, out.Verbosity > levelVerbose)
	}
	// The first sync is where the setup pays off, so it shows what
	// each tool now reads from the one source.
	if len(toList) > 0 {
		printToolReads(out.Out, cfg, b, toList, out.Notes)
	}
}

// reportSweep adds the files the sweep removed or stripped to the report,
// and names the orphans it kept.
func (w *passWrites) reportSweep(printKept func(string, ...any), removed, stripped, kept []string, merged map[string]ledger.MergedOutput, priorSums map[string]string) {
	for _, p := range removed {
		w.report.removed = append(w.report.removed, filepath.ToSlash(p))
	}
	for _, p := range stripped {
		w.report.updated = append(w.report.updated, filepath.ToSlash(p))
	}
	for _, p := range kept {
		reason := keptOrphanReason(merged, priorSums, p)
		printKept("  ~ kept orphan %s (%s; run `agnostic-ai doctor --fix` to choose removal, or list it under sync.unmanaged)\n", term.Printable(p), reason)
	}
}

// printUnledgered names the leftovers no ledger proves sync wrote.
func printUnledgered(printKept func(string, ...any), unledgered driftReport) {
	for _, p := range unledgered.Leftover {
		printKept("  ~ kept leftover %s (no ledger proves sync wrote it; run `agnostic-ai doctor --fix` to remove it)\n", term.Printable(filepath.ToSlash(p)))
	}
	for _, p := range unledgered.Orphaned {
		printKept("  ~ kept leftover %s (looks generated, with no ledger to prove sync wrote it; delete it by hand if stale, or list it under sync.unmanaged)\n", term.Printable(filepath.ToSlash(p)))
	}
}

// printSessionEdits names the hand edits the sessions kept, removed,
// overwrote, or could not back up, then the unmanaged paths they skipped.
// It runs after the sweep, so refused orphan removals are reported too.
// holdSkips sends the skips through printKept with the other held lines.
func printSessionEdits(printKept func(string, ...any), sessions []*adapters.Session, cfg *config.Config, targets []string, holdSkips bool, outputs ...runOutput) {
	out := selectOutput(outputs)
	for _, p := range sessionPaths(sessions, (*adapters.Session).KeptEdits) {
		printKept("  ~ kept %s (edited since the last sync; move the edit into .agnostic-ai/, then run `agnostic-ai sync`)\n", term.Printable(p))
	}
	for _, p := range sessionPaths(sessions, (*adapters.Session).RemovedEdits) {
		printKept("%s removed a hand edit to %s (saved as %s.bak); move the edit into .agnostic-ai/\n", out.Bang(), term.Printable(p), term.Printable(p))
	}
	for _, p := range sessionPaths(sessions, (*adapters.Session).OverwroteEdits) {
		printKept("%s overwrote a hand edit to %s (saved as %s.bak); %s\n", out.Bang(), term.Printable(p), term.Printable(p), overwrittenEditAdvice(cfg, targets, p))
	}
	for _, p := range sessionPaths(sessions, (*adapters.Session).BackupBlockedEdits) {
		printKept("%s kept a hand edit to %s: %s.bak already holds an earlier one; move both into .agnostic-ai/, then delete the .bak\n", out.Bang(), term.Printable(p), term.Printable(p))
	}
	for _, p := range unmanagedSkips(sessions) {
		if holdSkips {
			printKept("  ~ skip (unmanaged) %s\n", term.Printable(p))
		} else {
			out.Summaryf("  ~ skip (unmanaged) %s\n", term.Printable(p))
		}
	}
}

// recordModelAliases records the model aliases this run resolved. --quiet
// prints no notes, so it records only new aliases and leaves a moved one
// for the next sync that does to report.
func recordModelAliases(ledger *syncLedger, prev map[string]map[string]string, emitted []string, printKept func(string, ...any), outputs ...runOutput) {
	out := selectOutput(outputs)
	resolved := out.Notes.TakeResolvedAliases()
	if out.Verbosity < levelDefault {
		ledger.modelAliases = addedModelAliases(prev, resolved, emitted)
		return
	}
	for _, note := range movedAliasNotes(prev, resolved, emitted) {
		printKept("  note: %s\n", note)
	}
	ledger.modelAliases = nextModelAliases(prev, resolved, emitted)
}

// passDrops are the capability warnings and coverage notes one pass
// buffered, with whether each set matches what the last sync printed.
type passDrops struct {
	cfg                               *config.Config
	prev                              ledger.SyncStateFile
	accepted                          []adapters.AcceptedNote
	digest, notesDigest               string
	warningRecords, noteRecords       []string
	warningsUnchanged, notesUnchanged bool
	// quietUnchanged drops the count of unchanged drops, which a watch's
	// reconcile pass would repeat from the pass before it.
	quietUnchanged bool
	output         runOutput
}

func newPassDrops(cfg *config.Config, prev ledger.SyncStateFile, accepted []adapters.AcceptedNote, hideRepeatedDrops bool, outputs ...runOutput) passDrops {
	out := selectOutput(outputs)
	d := passDrops{
		output:         out,
		cfg:            cfg,
		prev:           prev,
		accepted:       accepted,
		digest:         out.Notes.CapabilityWarningsDigest(),
		notesDigest:    out.Notes.CoverageNotesDigest(),
		warningRecords: dropFingerprints(out.Notes.PendingCapabilityWarnings()),
		noteRecords:    dropFingerprints(out.Notes.PendingCoverageNotes()),
	}
	reshow := out.Verbosity > levelVerbose && !hideRepeatedDrops
	d.warningsUnchanged = !reshow && d.digest != "" && d.digest == prev.WarningsDigest && (out.Verbosity != levelVerbose || len(prev.WarningRecords) == 0)
	d.notesUnchanged = !reshow && d.notesDigest != "" && d.notesDigest == prev.NotesDigest && (out.Verbosity != levelVerbose || len(prev.NoteRecords) == 0)
	return d
}

// flush prints the buffered drops, folding the ones the last sync already
// printed into one count line.
func (d passDrops) flush(outputs ...runOutput) {
	out := d.output.OrDefault(defaultOutput)
	if len(outputs) > 0 {
		out = outputs[0]
	}
	var hidden []string
	if out.Verbosity == levelVerbose && !d.warningsUnchanged && len(d.prev.WarningRecords) > 0 {
		if n := out.Notes.SuppressKnownCapabilityWarnings(fingerprintSet(d.prev.WarningRecords)); n > 0 {
			hidden = append(hidden, fmt.Sprintf("%d capability warning%s", n, english.Plural(n)))
		}
	}
	if out.Verbosity == levelVerbose && !d.notesUnchanged && len(d.prev.NoteRecords) > 0 {
		if n := out.Notes.SuppressKnownCoverageNotes(fingerprintSet(d.prev.NoteRecords)); n > 0 {
			hidden = append(hidden, fmt.Sprintf("%d coverage note%s", n, english.Plural(n)))
		}
	}
	if d.warningsUnchanged {
		n := out.Notes.PendingCapabilityWarningsCount()
		hidden = append(hidden, fmt.Sprintf("%d capability warning%s", n, english.Plural(n)))
		out.Notes.ResetCapabilityWarnings()
	}
	if d.notesUnchanged {
		n := out.Notes.PendingCoverageNotesCount()
		hidden = append(hidden, fmt.Sprintf("%d coverage note%s", n, english.Plural(n)))
		out.Notes.DiscardCoverageNotes()
	}
	if d.cfg.Sync.DroppedSummary && out.Verbosity >= levelDefault {
		out.Notes.RenderDroppedSummary(out.Out)
	}
	out.Notes.FlushCapabilityWarnings()
	out.Notes.FlushCoverageNotes()
	if len(hidden) > 0 && !d.quietUnchanged {
		out.Summaryf("  (%s unchanged since last sync; -vv shows them)\n", strings.Join(hidden, " and "))
	}
	if out.Verbosity > levelVerbose {
		out.Notes.PrintAcceptedNotes(d.accepted)
	}
}

// record sets the drop records the ledger keeps and returns the digests
// the state file stores. A partial run keeps the records of the targets
// it left out; --quiet printed nothing, so it keeps the last sync's.
func (d passDrops) record(ledger *syncLedger, emitted []string, partial bool) (digest, notesDigest string) {
	out := d.output.OrDefault(defaultOutput)
	ledger.warningRecords, ledger.noteRecords = d.warningRecords, d.noteRecords
	if partial {
		ledger.warningRecords = mergePartialDropRecords(d.prev.WarningRecords, d.warningRecords, emitted)
		ledger.noteRecords = mergePartialDropRecords(d.prev.NoteRecords, d.noteRecords, emitted)
	}
	if out.Verbosity < levelDefault {
		ledger.warningRecords, ledger.noteRecords = d.prev.WarningRecords, d.prev.NoteRecords
		return d.prev.WarningsDigest, d.prev.NotesDigest
	}
	return d.digest, d.notesDigest
}

// newMainSession returns the session that drives the serial writes after
// the targets emit: entry points, shared-skill links, and the orphan sweep.
func newMainSession(cfg *config.Config, backup bool, edits editGuard, outputs ...runOutput) *adapters.Session {
	sess := newProjectSession(selectOutput(outputs).Notes)
	sess.SetProjectRoot(".")
	sess.SetUnmanaged(cfg.Sync.Unmanaged)
	if backup {
		sess.SetBackup(true)
	}
	edits.apply(sess)
	return sess
}

// withAgnosticEntryPoint lists AGNOSTIC_AI.md in the ledger session. A
// later sync reads it from disk and skips the rewrite, so detailed
// recording never captures it, and the ledger would treat it as an orphan.
func withAgnosticEntryPoint(session []string) []string {
	if _, err := os.Stat(adapters.AgnosticEntryPointPath); err == nil {
		return append(session, adapters.AgnosticEntryPointPath)
	}
	return session
}

// ignoreStep is the last step writeSyncIgnores reached, so each pass can
// keep its own rollback when one fails.
type ignoreStep int

const (
	ignorePlan ignoreStep = iota
	ignoreGitignore
	ignoreExcludes
	ignoreWorktree
)

// syncIgnores holds the ignore files as they were before the write, the
// managed block, and the files the write changed.
type syncIgnores struct {
	prior   []priorFile
	block   []string
	changed []string
	step    ignoreStep
}

// writeSyncIgnores writes the managed .gitignore block, the personal
// excludes, and the worktree include after the sweep. recorded is what the
// targets and entry points wrote; the links and the outputs the sweep
// kept join it. complete says the run wrote every output (see
// sweepAndFinalizeLedger); otherwise every ledgered output stays ignored.
func writeSyncIgnores(root string, cfg *config.Config, b spec.Bundle, targets, recorded []string, links []skillLink, ledger syncLedger, sweepErr error, emitted []string, complete, noLedger bool, backups map[string]string, files projectfs.Access, builtins *builtinLayerResolver, warnings io.Writer, outputs ...runOutput) (syncIgnores, error) {
	entries := recorded
	for _, l := range links {
		entries = append(entries, l.path)
	}
	retained := ledger.orphans
	if sweepErr != nil || !complete {
		retained = ledger.outputs
	}
	for _, path := range retained {
		if !cfg.IsUnmanaged(path) {
			entries = append(entries, path)
		}
	}
	var w syncIgnores
	// Some adapters choose output paths from what is on disk, so the
	// planners render after the emit, never from the renders before it.
	renders := newTargetRendersWithAccess(cfg, b, adapters.DiscardNotes, files)
	renders.builtins = builtins
	block, personal, err := personalSplitBlock(root, cfg, renders, targets, entries, noLedger, warnings)
	if err != nil {
		return w, err
	}
	w.block = block
	w.prior = priorIgnoreFilesWithAccess(root, cfg, files)
	w.step = ignoreGitignore
	rel, changed, err := writeGitignoreBlockWithAccess(root, cfg, block, files)
	if err != nil {
		return w, fmt.Errorf("gitignore: %w", err)
	}
	w.step = ignoreExcludes
	if err := writePersonalExcludesWithAccess(root, withLeftoverBackups(personal, block, backups), files, outputs...); err != nil {
		return w, fmt.Errorf("git exclude: %w", err)
	}
	if changed {
		w.changed = append(w.changed, filepath.ToSlash(rel))
	}
	w.step = ignoreWorktree
	if changed, err = writeWorktreeIncludeWithAccess(root, cfg, block, files); err != nil {
		return w, fmt.Errorf("worktreeinclude: %w", err)
	}
	if changed {
		w.changed = append(w.changed, worktreeIncludeFile)
	}
	if slices.Contains(emitted, "claude") {
		noteIgnoredClaudeCloudInstall(root, cfg, recorded, files, outputs...)
	}
	return w, nil
}

func noteIgnoredClaudeCloudInstall(root string, cfg *config.Config, recorded []string, files projectfs.Access, outputs ...runOutput) {
	script := claude.CloudInstallPath(cfg)
	if !slices.ContainsFunc(recorded, func(path string) bool { return filepath.Clean(path) == script }) {
		return
	}
	settings := filepath.Join(filepath.Dir(filepath.Dir(script)), "settings.json")
	if files.Git.Ignored(root, filepath.ToSlash(script)) || files.Git.Ignored(root, filepath.ToSlash(settings)) {
		selectOutput(outputs).Notes.Project("Claude Code cloud install needs its script and hook in Git. Set gitignore.commit: [claude:environments, claude:hooks] and commit the generated files.")
	}
}

// planIgnoreFiles is writeSyncIgnores for `sync --plan`: a report of the
// ignore files the sync would change, with the content it would write.
// The outputs the reports plan stand in for the paths a sync records.
func planIgnoreFiles(root string, cfg *config.Config, b spec.Bundle, targets []string, reports []driftReport, ledger ledger.LedgerSnapshot) (driftReport, error) {
	return planIgnoreFilesWithAccess(root, cfg, b, targets, reports, ledger, projectfs.Access{}, nil)
}

func planIgnoreFilesWithAccess(root string, cfg *config.Config, b spec.Bundle, targets []string, reports []driftReport, ledger ledger.LedgerSnapshot, access projectfs.Access, builtins *builtinLayerResolver) (driftReport, error) {
	plan := driftReport{Target: "agnostic-ai"}
	var recorded []string
	for _, r := range reports {
		for _, files := range [][]adapters.CapturedFile{r.Current, r.Missing, r.Stale, r.Edited} {
			for _, f := range files {
				recorded = append(recorded, f.Path)
			}
		}
	}
	retained := ledger.State.Orphans
	if !coversAllConfiguredTargets(targets, cfg.Targets) {
		retained = ledger.State.Outputs
	}
	for _, p := range retained {
		if !cfg.IsUnmanaged(p) {
			recorded = append(recorded, p)
		}
	}
	renders := newTargetRendersWithAccess(cfg, b, adapters.DiscardNotes, access)
	renders.builtins = builtins
	shared, err := planSharedSkills(cfg, renders, targets)
	if err != nil {
		return plan, err
	}
	for _, l := range shared.links {
		recorded = append(recorded, l.path)
	}
	block, _, err := plannedSplitBlock(root, cfg, renders, targets, recorded, ledger.Missing())
	if err != nil {
		return plan, err
	}
	files := []struct {
		rel    string
		render func(string) string
	}{
		{gitignoreRel(cfg), func(existing string) string {
			return replaceManagedBlock(stripLooseFixedDuplicates(existing), block)
		}},
		{worktreeIncludeFile, func(existing string) string {
			return renderWorktreeInclude(existing, cfg, block)
		}},
	}
	for _, f := range files {
		existing, updated, err := plannedIgnoreFileWithAccess(filepath.Join(root, f.rel), f.render, access)
		if err != nil {
			return plan, err
		}
		switch {
		case updated == existing:
		case strings.TrimSpace(updated) == "" && f.rel == worktreeIncludeFile:
			plan.Leftover = append(plan.Leftover, f.rel)
		case existing == "" && !projectfs.FileExists(filepath.Join(root, f.rel)):
			plan.Missing = append(plan.Missing, adapters.CapturedFile{Path: f.rel, Content: updated})
		default:
			plan.Stale = append(plan.Stale, adapters.CapturedFile{Path: f.rel, Content: updated})
		}
	}
	return plan, nil
}

// withIgnorePlan folds the ignore file changes into the agnostic-ai
// report, which lists the other files sync writes for every target.
func withIgnorePlan(reports []driftReport, ignores driftReport) []driftReport {
	if !ignores.hasDrift() {
		return reports
	}
	for i := range reports {
		if reports[i].Target == ignores.Target {
			reports[i].Missing = append(reports[i].Missing, ignores.Missing...)
			reports[i].Stale = append(reports[i].Stale, ignores.Stale...)
			reports[i].Leftover = append(reports[i].Leftover, ignores.Leftover...)
			return reports
		}
	}
	return append(reports, ignores)
}

// unlistedTargets returns the targets whose first sync has not shown
// what they read yet: all of them on a project's first sync, then the ones
// a partial first sync left out.
func unlistedTargets(prev ledger.SyncStateFile, targets []string) []string {
	if len(prev.Outputs) > 0 && prev.Listed == nil {
		return nil
	}
	var out []string
	for _, t := range targets {
		if !slices.Contains(prev.Listed, t) {
			out = append(out, t)
		}
	}
	return out
}

// carriedListed is the listed set a sync keeps when it shows nothing: an
// older ledger stays older, and any other starts as an empty list.
func carriedListed(prev ledger.SyncStateFile) []string {
	if prev.Listed == nil && len(prev.Outputs) > 0 {
		return nil
	}
	if prev.Listed == nil {
		return []string{}
	}
	return prev.Listed
}

// unmanagedSkips merges the user-owned paths every session refused to
// touch, deduplicated and sorted. A shared path reaches several target
// sessions, so the per-session lists overlap. Nil sessions (a target that
// never started under fail-fast) are skipped.
func unmanagedSkips(sessions []*adapters.Session) []string {
	seen := map[string]struct{}{}
	for _, s := range sessions {
		if s == nil {
			continue
		}
		for _, p := range s.UnmanagedSkips() {
			seen[filepath.ToSlash(p)] = struct{}{}
		}
	}
	return sortedKeys(seen)
}

// editGuard is how a sync treats an output edited by hand since the
// last sync: --keep-edits leaves it in place, and otherwise sync keeps it
// as `<path>.bak` before writing over it.
type editGuard struct {
	keep    bool
	sums    map[string]string
	backups map[string]string
}

// editGuardFor compares outputs against the sums the last sync recorded.
// Under --keep-edits a path the ledger has no sum for is compared with
// the version Git committed (#1397); with no ledger at all, the default
// backup has no proof of an edit and stays off.
func editGuardFor(keepEdits bool, prev ledger.SyncStateFile) editGuard {
	if keepEdits && prev.OutputSums == nil {
		return editGuard{keep: true, sums: map[string]string{}}
	}
	return editGuard{keep: keepEdits, sums: prev.OutputSums, backups: prev.Backups}
}

func (g editGuard) apply(sess *adapters.Session) {
	switch {
	case g.keep:
		sess.KeepEditsSince(g.sums)
		sess.SetCommittedSum(committedSum)
	case g.sums != nil:
		sess.BackUpEditsSince(g.sums)
		sess.TrustBackupsSince(g.backups)
		sess.SetCommittedSum(committedSum)
	}
}

// committedSum returns the content sum of the version of path at HEAD, or
// "" when path is a link, untracked, or outside a git work tree.
func committedSum(path string) string {
	if fi, err := os.Lstat(path); err != nil || fi.Mode()&os.ModeSymlink != 0 {
		return ""
	}
	blob, ok := runGitWithin(".", 10*time.Second, "show", "HEAD:./"+filepath.ToSlash(path))
	if !ok {
		return ""
	}
	return adapters.ContentSum(blob)
}

// flushOutputs and flushStateName save written files to disk. Tests swap
// them.
var (
	flushOutputs   = atomicfile.Flush
	flushStateName = atomicfile.FlushName
)

// recordSync saves the files a sync changed to disk, records them in the
// state file, then saves that file's name; its bytes are saved as it is
// written. The outputs go first, so that after a flush that worked, a
// state file that outlives a power cut never names bytes that did not. A
// sync that changed nothing flushes nothing: its earlier state file
// still holds.
func recordSync(root string, changed []string, record func() error) error {
	var flushErr error
	if len(changed) > 0 {
		flushErr = flushOutputs(changed)
	}
	if err := record(); err != nil {
		return errors.Join(unsaved(flushErr), fmt.Errorf("sync wrote files but could not record them: %w", err))
	}
	if len(changed) > 0 && flushErr == nil {
		flushErr = flushStateName(ledger.StateFilePath(root))
	}
	return unsaved(flushErr)
}

func unsaved(err error) error {
	if err == nil {
		return nil
	}
	return fmt.Errorf("sync wrote files but could not save them to disk: %w", err)
}

// syncBackups returns the backups sync made that still hold what it
// wrote, plus the ones this run made, each with the sum of its bytes.
func syncBackups(prior map[string]string, made []string) map[string]string {
	out := map[string]string{}
	for b, sum := range prior {
		if ledger.FileSum(b) == sum {
			out[b] = sum
		}
	}
	for _, b := range made {
		if sum := ledger.FileSum(b); sum != "" {
			out[b] = sum
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

// overwrittenEditAdvice says where a hand edit that sync saved as a
// backup belongs. A tool's own memory can save a fact to an entry point,
// so with shared memory on, that advice names the memory folder too.
func overwrittenEditAdvice(cfg *config.Config, targets []string, path string) string {
	advice := "move the edit into .agnostic-ai/"
	if !slices.Contains(cfg.Builtins, memoryBuiltin) {
		return advice
	}
	for _, p := range entryPointPaths(cfg, targets) {
		if filepath.ToSlash(p) == path {
			return advice + ", or save a fact in .agnostic-ai/memory/"
		}
	}
	return advice
}

// sessionPaths collects the paths paths returns for each session,
// deduplicated and sorted, since targets sharing a path each report it.
func sessionPaths(sessions []*adapters.Session, paths func(*adapters.Session) []string) []string {
	seen := map[string]struct{}{}
	for _, s := range sessions {
		if s == nil {
			continue
		}
		for _, p := range paths(s) {
			seen[filepath.ToSlash(p)] = struct{}{}
		}
	}
	return sortedKeys(seen)
}

// emitRow is one target's verbose summary line, held until the entry-point
// files are written so it can count the ones that target reads.
type emitRow struct {
	target                    string
	created, updated, skipped int
	dur                       time.Duration
}

// creditEntryPointReaders counts each entry-point file for every synced
// target that reads it: in the report's target total, and in that target's
// verbose row.
func creditEntryPointReaders(cfg *config.Config, report *syncReport, rows []emitRow, targets []string, writes []adapters.WrittenFile, files []entryPointFile) {
	for _, target := range targets {
		created, updated, skipped := classifyDetailedWrites(entryWritesRead(cfg, target, writes, files))
		if created+updated > 0 {
			report.markTarget(target)
		}
		for i := range rows {
			if rows[i].target == target {
				rows[i].created += created
				rows[i].updated += updated
				rows[i].skipped += skipped
			}
		}
	}
}

func classifyDetailedWrites(files []adapters.WrittenFile) (created, updated, skipped int) {
	for _, f := range files {
		switch f.Action {
		case "create":
			created++
		case "update":
			updated++
		case "skip":
			skipped++
		}
	}
	return
}

func shortDuration(d time.Duration) string {
	switch {
	case d < time.Millisecond:
		return fmt.Sprintf("%dµs", d.Microseconds())
	case d < time.Second:
		return fmt.Sprintf("%dms", d.Milliseconds())
	default:
		return fmt.Sprintf("%.2fs", d.Seconds())
	}
}

// appendFileRecords sorts each write event into out.Writes or out.Skipped, tagged by target.
func appendFileRecords(out *jsonOutput, target string, writes []adapters.WrittenFile) {
	for _, f := range writes {
		rec := fileRecord{Target: target, Path: f.Path, Action: f.Action, Bytes: f.Bytes, Backup: f.Backup}
		if f.Action == "skip" || f.Action == "edited" {
			out.Skipped = append(out.Skipped, rec)
		} else {
			out.Writes = append(out.Writes, rec)
		}
	}
}

// runSyncJSON runs a real sync pass and emits a JSON result describing each
// file written, updated, or skipped per target. prior is the state file
// the caller read under root, and project the project it loaded there.
func runSyncJSON(cmd *cobra.Command, root string, prior ledger.LedgerSnapshot, project projectLoad, targets []string, opts syncRunOptions) error {
	if err := prior.RefuseNewer(); err != nil {
		return err
	}
	runner := opts.output.OrDefault(defaultOutput)
	resetSyncBuffers(runner)
	defer resetSyncBuffers(runner)
	cfg, b := project.view()
	cfg.Gitignore.Enabled = resolveGitignore(cfg, opts.gitignoreFlag)
	prev := prior.State
	release := holdPriorState(root, prev)
	defer release()
	renders := newTargetRendersWithAccess(cfg, b, runner.Notes, opts.files)
	effectiveTargets, winners, err := prepareSyncTargets(cmd.ErrOrStderr(), root, prior, cfg, renders, targets, syncRunOptions{files: opts.files, output: runner, backup: opts.backup, keepEdits: opts.keepEdits})
	if err != nil {
		return err
	}
	shared, err := planSharedSkills(cfg, renders, effectiveTargets)
	if err != nil {
		return err
	}
	prior.Warn(os.Stderr)
	edits := editGuardFor(opts.keepEdits, prev).backingUpMCPFiles(unledgeredMCPFiles(renders, cfg, effectiveTargets, prev.Outputs))

	// JSON retains partial target output except when coverage acceptance rejects the run.
	mainSess := newMainSession(cfg, opts.backup, edits, runner)
	mainSess.SetProjectFileAccess(opts.files)
	gitignoreOn := resolveGitignore(cfg, opts.gitignoreFlag)
	reconciled, err := shared.reconcile(prev.Outputs, prior.Workdir(root, opts.files).State, false, runner.Notes)
	if err != nil {
		return err
	}

	out := jsonOutput{Version: "1", Command: "sync"}

	// Emit every target concurrently; failFast is off so all per-target
	// errors ride along in the results and are reported in target order.
	emits, sessions, _ := emitTargetsConcurrent(effectiveTargets, b, cfg, false, opts.backup, gitignoreOn, false, opts.jobs, edits, winners, opts.files, runner.Notes)
	sessions = append(sessions, mainSess)
	normalizeSharedWriteAttribution(emits)
	_, notesErr := applyCoverageAccept(cfg, effectiveTargets, runner)
	drops := syncJSONOutput{syncDrops: pendingSyncDrops(runner.Notes)}
	if notesErr != nil {
		flushFailedCoverageNotes(runner)
		if rbErr := rollbackSessions(append([]*adapters.Session{reconciled}, sessions...)); rbErr != nil {
			_, _ = fmt.Fprintf(runner.Err, "! rollback: %v\n", rbErr)
		}
		out.addError(notesErr)
		drops.jsonOutput = out.forOutput()
		if err := writeIndentedJSON(cmd, drops); err != nil {
			return err
		}
		return notesErr
	}
	// A failed target and a failed entry point write are recorded in out
	// and the pass goes on (see addEmits).
	w := newPassWrites(&out, runner)
	w.addEmits(emits, false)
	if err := w.writeEntryPoints(mainSess, cfg, b, effectiveTargets, prev, opts, gitignoreOn); err != nil {
		return err
	}

	applied := shared.apply(mainSess, false, runner, os.Stderr)
	w.ledgerSession = adjustLedgerForLinks(w.ledgerSession, applied)
	mainSess.StartTransaction()
	ledger, kept, removed, stripped, sweepErr := sweepAndFinalizeLedger(mainSess, prev, w.ledgerSession, w.written, w.writers, w.merged, w.emitted, w.covers(cfg.Targets), false)
	w.noteWrittenReaders(cfg.WithAdditionalTargets(effectiveTargets...), b)
	backups := syncBackups(prev.Backups, sessionPaths(sessions, (*adapters.Session).Backups))
	appendSyncJSONLinkRecords(&out, applied)
	var ignoresChanged []string
	if gitignoreOn {
		ignores, err := writeSyncIgnores(root, cfg, b, effectiveTargets, w.gitignore, applied, ledger, sweepErr, w.emitted, w.covers(cfg.Targets), prior.Missing(), backups, opts.files, opts.builtins, os.Stderr, runner)
		if err != nil {
			restore := ignores.prior
			if ignores.step == ignoreWorktree {
				restore = widenIgnores(restore, filepath.Join(root, gitignoreRel(cfg)), ignores.block)
			}
			return undoSweep(mainSess, restore, err)
		}
		ignoresChanged = ignores.changed
	}
	mainSess.Commit()
	runMemorySeeds(runner)
	appendSyncJSONSweepRecords(&out, mainSess, kept, removed, stripped, sweepErr)
	unledgered := keepUnledgered(cfg, prev, prior.Workdir(root, opts.files).Missing(), &ledger, w.written, len(out.Errors) == 0 && coversAllConfiguredTargets(effectiveTargets, cfg.Targets))
	for _, p := range unledgered.Leftover {
		out.Skipped = append(out.Skipped, fileRecord{Target: unledgered.Target, Path: filepath.ToSlash(p), Action: "leftover"})
	}
	for _, p := range unledgered.Orphaned {
		out.Skipped = append(out.Skipped, fileRecord{Target: unledgered.Target, Path: filepath.ToSlash(p), Action: "orphan"})
	}
	for _, p := range unmanagedSkips(sessions) {
		out.Skipped = append(out.Skipped, fileRecord{Target: "agnostic-ai", Path: p, Action: "unmanaged"})
	}
	trackedIgnored, removedFromIndex, untrackSkipped, untrackErr := w.untrackAfter(root, cfg, ledger.outputs, applied, opts.untrack, sweepErr, opts.files.Git)
	if untrackSkipped {
		_, _ = fmt.Fprintf(cmd.ErrOrStderr(), "! %s\n", untrackSkippedNote)
	}
	for _, p := range removedFromIndex {
		out.Writes = append(out.Writes, fileRecord{Target: "agnostic-ai", Path: p, Action: "untracked"})
	}
	if len(removedFromIndex) > 0 {
		_, _ = fmt.Fprintf(cmd.ErrOrStderr(), "  ! %s\n", untrackPullAdvice)
	}
	if untrackErr != nil {
		out.Errors = append(out.Errors, errorRecord{Target: "agnostic-ai", Message: fmt.Sprintf("untrack: %v", untrackErr)})
	}
	for _, p := range trackedIgnored {
		out.Skipped = append(out.Skipped, fileRecord{Target: "agnostic-ai", Path: p, Action: "tracked"})
	}
	// Warnings and notes go into the JSON, not to the terminal, so keep
	// the previous digests: the next plain sync still prints them.
	ledger.specSums, ledger.specTargets = prev.SpecSums, prev.SpecTargets
	ledger.modelAliases = prev.ModelAliases
	if len(out.Errors) == 0 && coversAllConfiguredTargets(effectiveTargets, cfg.Targets) {
		base := specSums(cfg, b, cfg.Targets)
		ledger.specSums, ledger.specTargets = base.sums, base.targets
	}
	ledger.specFileSums = prev.SpecFileSums
	ledger.importedFiles = prev.ImportedFiles
	if len(out.Errors) == 0 {
		ledger.specFileSums = importer.SyncedSpecFileSums(root, prev.SpecFileSums, b, importProvenanceTargets(emits, sessions, mainSess), cfg)
	}
	ledger.backups = backups
	ledger.warningRecords, ledger.noteRecords = prev.WarningRecords, prev.NoteRecords
	ledger.listed = carriedListed(prev)
	release()
	flushed := append(sessionPaths(sessions, (*adapters.Session).Backups), ignoresChanged...)
	for _, rec := range out.Writes {
		if rec.Action != "untracked" {
			flushed = append(flushed, rec.Path)
		}
	}
	stateErr := recordSync(root, flushed, func() error {
		return writeStateFileWithAccess(root, len(out.Writes), prev.WarningsDigest, prev.NotesDigest, ledger, opts.files)
	})
	if stateErr != nil {
		out.addError(stateErr)
	}
	drops.syncDrops = pendingSyncDrops(runner.Notes)
	drops.jsonOutput = out.forOutput()
	return errors.Join(writeIndentedJSON(cmd, drops), stateErr)
}

func appendSyncJSONLinkRecords(out *jsonOutput, applied []skillLink) {
	for _, l := range applied {
		if l.changed {
			out.Writes = append(out.Writes, fileRecord{Target: "agnostic-ai", Path: l.path, Action: "link"})
		} else {
			out.Skipped = append(out.Skipped, fileRecord{Target: "agnostic-ai", Path: l.path, Action: "skip"})
		}
	}
}

func appendSyncJSONSweepRecords(out *jsonOutput, sess *adapters.Session, kept, removed, stripped []string, sweepErr error) {
	if sweepErr != nil {
		out.Errors = append(out.Errors, errorRecord{Target: "agnostic-ai", Message: sweepErr.Error()})
	}
	for _, p := range removed {
		rec := fileRecord{Target: "agnostic-ai", Path: p, Action: "delete"}
		if slices.Contains(sess.RemovedEdits(), p) {
			rec.Backup = p + ".bak"
		}
		out.Writes = append(out.Writes, rec)
	}
	for _, p := range stripped {
		out.Writes = append(out.Writes, fileRecord{Target: "agnostic-ai", Path: p, Action: "update"})
	}
	for _, p := range kept {
		out.Skipped = append(out.Skipped, fileRecord{Target: "agnostic-ai", Path: p, Action: "orphan"})
	}
}

func dropFingerprints(records []adapters.DropRecord) []string {
	out := make([]string, 0, len(records))
	for _, record := range records {
		out = append(out, record.Target+"\x00"+adapters.DropRecordFingerprint(record))
	}
	slices.Sort(out)
	return out
}

func fingerprintSet(records []string) map[string]bool {
	out := make(map[string]bool, len(records))
	for _, record := range records {
		_, fingerprint, tagged := strings.Cut(record, "\x00")
		if !tagged {
			fingerprint = record
		}
		out[fingerprint] = true
	}
	return out
}

func mergePartialDropRecords(previous, current, emitted []string) []string {
	out := make([]string, 0, len(current))
	for _, record := range previous {
		target, _, tagged := strings.Cut(record, "\x00")
		if tagged && target != "agnostic-ai" && !slices.Contains(emitted, target) {
			out = append(out, record)
		}
	}
	for _, record := range current {
		target, _, tagged := strings.Cut(record, "\x00")
		if tagged && (target == "agnostic-ai" || slices.Contains(emitted, target)) {
			out = append(out, record)
		}
	}
	slices.Sort(out)
	return slices.Compact(out)
}

// resolveGitignore picks the effective gitignore mode: the --gitignore
// flag wins when set, otherwise cfg.Gitignore.Enabled.
func resolveGitignore(cfg *config.Config, flag string) bool {
	if on, err := parseSwitch(flag); err == nil {
		return on
	}
	return cfg.Gitignore.Enabled
}

// validateGitignoreFlag returns nil for "", "on", or "off"; otherwise an
// error. Used by sync to fail fast on bad input rather than silently
// falling back to config.
func validateGitignoreFlag(flag string) error {
	if flag == "" {
		return nil
	}
	if _, err := parseSwitch(flag); err != nil {
		return errs.Coded(errs.CodeFlagConflict, "--gitignore: %v", err)
	}
	return nil
}
