package cli

import (
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"github.com/spf13/cobra"

	"github.com/chemaclass/agnostic-ai/internal/adapters/codex"
	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/english"
	"github.com/chemaclass/agnostic-ai/internal/errs"
	"github.com/chemaclass/agnostic-ai/internal/spec"
	"github.com/chemaclass/agnostic-ai/internal/term"
)

func doctorPreviewDrift(reports []driftReport, cfg *config.Config) ([]driftReport, error) {
	display := slices.Clone(reports)
	for i := range display {
		display[i].Stale = slices.Clone(display[i].Stale)
		display[i].Orphaned = slices.Clone(display[i].Orphaned)
	}
	display, err := previewMergedLeftovers(display, readStateFile("."), cfg.Sync.Unmanaged, false)
	if err != nil {
		return nil, err
	}
	for i := range display {
		for _, f := range display[i].Stale {
			if slices.Contains(reports[i].Leftover, f.Path) {
				if display[i].releasedMerged == nil {
					display[i].releasedMerged = map[string]bool{}
				}
				display[i].releasedMerged[f.Path] = true
			}
		}
	}
	return display, nil
}

const doctorLong = "Start troubleshooting with doctor. It is read-only by default and suggests a next step.\n" +
	"Review the findings before choosing a repair. Pass --fix to change files.\n\n" +
	"doctor runs these checks:\n" +
	"  1. Detect installed AI CLIs on PATH.\n" +
	"  2. Validate agnostic-ai.yaml config.\n" +
	"  3. Report unsupported spec kinds per target, then spec health: the\n" +
	"     findings `agnostic-ai lint` reports.\n" +
	"  4. Report agentic config on disk not single-sourced from .agnostic-ai/,\n" +
	"     project skills or agents that share a name with a user-level one, and\n" +
	"     synced skills a Claude settings file turns off (skillOverrides).\n" +
	"  5. Compare what sync would emit against files on disk (drift), and flag\n" +
	"     a generated file still tracked despite being ignored, and warn when\n" +
	"     ignored files have nothing to regenerate them or hide root instructions\n" +
	"     from cloud agents.\n" +
	"     --check-globs and --check-references add opt-in checks here.\n" +
	"  6. Check MCP server command binaries.\n" +
	"  7. Check persisted Codex hook trust, and Claude hook specs an older\n" +
	"     import merged so each hook runs twice.\n" +
	"  8. Check existing packaging ignore files against generated paths.\n" +
	"  9. Suggest a concrete next step.\n\n" +
	"Exits non-zero on any drift, lint error, inactive Codex hook, or unknown -t target; lint warnings show without\n" +
	"failing. Subcommands run individual checks.\n\n" +
	"--checks project skips local Codex hook trust and reports it as skipped, " +
	"and reads only the shared Claude settings file for skillOverrides. " +
	"All project checks stay enabled. With --fix, only project drift is repaired; " +
	"trust is never approved. JSON output stays read-only, so --json rejects --fix."

const doctorExample = `  # Project and local runtime diagnostic
  agnostic-ai doctor

  # Validate project files on a fresh CI runner
  agnostic-ai doctor --checks project --check-references

  # Reconcile drift in place, keeping a .bak of every file it overwrites
  agnostic-ai doctor --fix --backup

  # Machine-readable drift report for CI dashboards
  agnostic-ai doctor --json

  # Fail when a generated skill links to a missing local file
  agnostic-ai doctor --check-references

  # Check only MCP command resolution
  agnostic-ai doctor mcp

  # See what to commit and configure for cloud agents
  agnostic-ai doctor environment

  # Check only installed AI CLIs
  agnostic-ai doctor install`

// doctorOptions holds the doctor flags.
type doctorOptions struct {
	targets []string
	checks  string
	// legacyScope holds --scope, the older spelling of --checks.
	legacyScope string
	fix         bool
	backup      bool
	jsonOut     bool
	checkGlobs  bool
	checkRefs   bool
}

func newDoctorCmd() *cobra.Command {
	var opts doctorOptions
	cmd := &cobra.Command{
		Use:     "doctor",
		Short:   "Diagnose project and local setup problems, then suggest a next step.",
		Long:    doctorLong,
		Example: doctorExample,
		// Flag checks run in PreRunE, before the guided upgrade can ask
		// anything in RunE.
		PreRunE: func(cmd *cobra.Command, _ []string) error {
			if cmd.Flags().Changed(scopeFlagName) {
				// Before --scope meant where specs live, it chose the
				// checks here.
				if cmd.Flags().Changed("checks") && opts.checks != opts.legacyScope {
					return errs.Coded(errs.CodeFlagConflict, "--scope %s is the older spelling of --checks and cannot be combined with --checks %s", opts.legacyScope, opts.checks)
				}
				if opts.legacyScope != "all" && opts.legacyScope != "project" {
					return errs.Coded(errs.CodeFlagConflict, "doctor --scope is the older spelling of --checks, which takes all or project; got %q. doctor checks a project and has no user or local mode", opts.legacyScope)
				}
				opts.checks = opts.legacyScope
			}
			if err := validateDoctorChecks(opts.checks); err != nil {
				return err
			}
			if opts.jsonOut && opts.fix {
				return errs.Coded(errs.CodeFlagConflict, "--json is read-only and cannot be combined with --fix")
			}
			return nil
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			opts.targets = onceEach(opts.targets)
			if cmd.Flags().Changed(scopeFlagName) && outputFor(cmd).Verbosity >= levelDefault {
				cmd.PrintErrf("warning: doctor --scope is deprecated; use --checks %s\n", opts.checks)
			}
			if opts.fix {
				if err := readLedger(".").RefuseNewer(); err != nil {
					return err
				}
				if err := stopOnMissingPacks("."); err != nil {
					return err
				}
			} else {
				readLedger(".").WarnNewer()
			}
			if opts.jsonOut {
				return runDoctorJSON(cmd, opts)
			}
			// Advice, not a finding: it changes no exit code, and
			// --checks project leaves personal files alone.
			if opts.checks != "project" && outputFor(cmd).Verbosity >= levelDefault {
				if paths := personalPaths("."); len(paths) > 0 {
					if warning := localIgnoreWarning(".", paths...); warning != "" {
						cmd.PrintErrf("warning: %s\n", warning)
					}
				}
			}
			return runDoctorText(cmd, opts)
		},
	}
	cmd.Flags().StringSliceVarP(&opts.targets, "target", "t", nil, "Targets to check (default: all in config)")
	cmd.Flags().StringVar(&opts.checks, "checks", "all", "Checks to run: all includes local hook trust and personal Claude settings; project skips them")
	cmd.Flags().StringVar(&opts.legacyScope, scopeFlagName, "", "Same as --checks.")
	_ = cmd.Flags().MarkHidden(scopeFlagName)
	_ = cmd.RegisterFlagCompletionFunc("checks", func(*cobra.Command, []string, string) ([]string, cobra.ShellCompDirective) {
		return []string{"all", "project"}, cobra.ShellCompDirectiveNoFileComp
	})
	cmd.Flags().BoolVar(&opts.fix, "fix", false, "Reconcile drift, and in a terminal offer removal of kept orphans and of skillOverrides entries for synced skills")
	cmd.Flags().BoolVar(&opts.backup, "backup", false, "With --fix, copy each existing file to <path>.bak before overwriting, confirmed orphan removal, or confirmed skillOverrides removal")
	cmd.Flags().BoolVar(&opts.jsonOut, "json", false, "Output as JSON for machine consumption")
	cmd.Flags().BoolVar(&opts.checkGlobs, "check-globs", false, "Flag rules whose `globs:` pattern matches no files in the working tree")
	cmd.Flags().BoolVar(&opts.checkRefs, "check-references", false, "Flag relative Markdown links in emitted skills whose file is missing on disk")
	registerTargetCompletion(cmd)
	cmd.AddCommand(newDoctorMCPCmd())
	cmd.AddCommand(newDoctorEnvironmentCmd())
	cmd.AddCommand(newDoctorInstallCmd())
	cmd.AddCommand(newDoctorConfigCmd())
	cmd.AddCommand(newDoctorRTKCmd())
	return cmd
}

// runDoctorJSON emits only the drift report, skipping the human-readable sections.
func runDoctorJSON(cmd *cobra.Command, opts doctorOptions) error {
	targets := opts.targets
	if err := resolveRequestedTargets(targets); err != nil {
		return err
	}
	reports, err := collectDriftWithLedgerOptions(targets, nil, "", readLedger("."), driftOptions{requirements: requirementsFor(cmd)}, outputFor(cmd))
	if err != nil {
		return err
	}
	var refs []referenceFinding
	if opts.checkRefs {
		if refs, _, err = collectReferenceFindings(cmd, targets); err != nil {
			return err
		}
	}
	scope, err := loadCheckScopeWithRequirements(false, requirementsFor(cmd), outputFor(cmd))
	if err != nil {
		return err
	}
	displayReports, err := doctorPreviewDrift(reports, scope.cfg)
	if err != nil {
		return err
	}
	handWritten := guardRenders(readLedger("."), scope.cfg, scope.bundle, targets, doctorHandWrittenGuard(scope.cfg, scope.bundle, opts), outputFor(cmd))
	lint, accepted, err := lintScopeReport(scope)
	if err != nil {
		return err
	}
	gate := doctorGateFindings{nestedCopies: nestedClaudeCopies(scope.cfg, scope.bundle)}
	if opts.checkGlobs {
		globs, err := collectUnmatchedGlobs(".", scope.bundle)
		if err != nil {
			return err
		}
		gate.globs = &globs
	}
	if gate.hookScripts, _, err = collectDivergentHookScripts("."); err != nil {
		return err
	}
	hookTrust, trustCheck := doctorTrustForScope(scope.cfg, targets, opts.checks)
	var overrides []*skillOverrideReport
	if claudeSkillOverridesSelected(scope.cfg, targets) {
		overrides = collectClaudeSkillOverrides(scope.cfg, scope.bundle, opts.checks == "project")
	}
	return printDoctorJSON(cmd, displayReports, handWritten, gate, refs, opts.checkRefs, lint, accepted, hookTrust, collectPackagingIgnoreFindings(reports), trustCheck, skillOverrideRecords(overrides), collectDoctorAdvisories(scope.cfg, scope.bundle, targets))
}

// doctorTextFindings carries what the text checks found into the final gate.
type doctorTextFindings struct {
	drift       doctorDrift
	scriptDrift bool
	lint        []lintFinding
	hookTrust   []codex.HookTrustFinding
	unmanaged   int
	// unmanagedUnchecked means the unmanaged config scan could not run.
	unmanagedUnchecked bool
	// requiresUnchecked means this build could not check `requires`.
	requiresUnchecked bool
	packaging         []packagingIgnoreFinding
	mergedHooks       int
	unloadableRules   int
	brokenRefs        int
	cloneSetup        cloneSetupReport
	mcpCommands       int
	mcpEnv            int
	skillOverrides    int
}

// runDoctorText prints the numbered checks, suggests a next step, and with
// --fix reconciles drift.
func runDoctorText(cmd *cobra.Command, opts doctorOptions) error {
	configOK := doctorConfigOK()

	// 1. Installed CLIs: an inventory, not a check, so --quiet skips it.
	quiet := outputFor(cmd).Verbosity < levelDefault
	if !quiet {
		reportInstalledCLIs(cmd)
	}

	// 2. Config check
	configSection := newDoctorSection(cmd, "Config:")
	if !configOK {
		if dir, ok := enclosingWorkingProject(); ok {
			configSection.findingf("  ✗ agnostic-ai.yaml not found here; %s\n", insideProjectHint(dir, "doctor"))
		} else {
			configSection.findingf("  ✗ agnostic-ai.yaml not found. Run: agnostic-ai init\n")
		}
		doctorNextStep(cmd, doctorNextStepInput{configErr: errDoctorNoConfig})
		return errDoctorNoConfig
	}
	if err := resolveRequestedTargets(opts.targets); err != nil {
		configSection.findingf("  ✗ %s\n", term.PrintableLines(err.Error()))
		return err
	}
	// The Config line below stands in for the stderr warning about a
	// requires this build cannot check, so the load does not print it.
	scope, err := loadProjectCheckScopeWithRequirements(io.Discard, requirementsFor(cmd), outputFor(cmd))
	if err != nil {
		configSection.findingf("  ✗ %s\n", term.PrintableLines(err.Error()))
		doctorNextStep(cmd, doctorNextStepInput{configErr: err})
		return err
	}
	cfg := scope.cfg
	configPath, _, _ := config.ResolveConfigPath(".")
	// A check that could not run is said so here, --quiet included.
	line, requiresUnchecked := uncheckedRequirement(cfg.Requires)
	if requiresUnchecked {
		configSection.findingf("  ! %s: %s\n", filepath.Base(configPath), line)
	}
	if noTargetsKept(cfg) {
		configSection.open()
		warnEmptyTargets(cmd.OutOrStdout())
		opts.targets = nil
	}
	targets := opts.targets
	// These two read files only and take a large share of a run on
	// a big project, so they run beside the checks before them.
	var (
		unmanagedFound []unmanagedFinding
		unmanagedErr   error
		migrationHint  string
		background     sync.WaitGroup
	)
	background.Add(2)
	go func() {
		defer background.Done()
		unmanagedFound, unmanagedErr = scanUnmanagedConfig(".", cfg)
	}()
	go func() {
		defer background.Done()
		migrationHint = pendingMigrationHint(scope.migrationScope())
	}()
	configSection.passf("  ✓ %s valid (version %d, %d target%s)\n", filepath.Base(configPath), cfg.Version, len(cfg.Targets), english.Plural(len(cfg.Targets)))

	// 3. Unsupported kinds, then what `lint` reports.
	lint, err := reportSpecHealth(cmd, scope)
	background.Wait()
	if err != nil {
		return err
	}

	// 3b. Config present on disk but not single-sourced, then
	// the paths the user owns through sync.unmanaged.
	unmanagedFound, leftOut := withoutLeftOutClaudeAgents(unmanagedFound, scope.bundle, cfg)
	unmanaged := printUnmanagedConfig(cmd, cfg, unmanagedFound, unmanagedErr)
	for _, f := range leftOut {
		cmd.Printf("  ! %s: %s\n", f.Path, f.Reason)
	}
	if !quiet {
		reportUserOwned(cmd, cfg)
	}
	reportLegacyDefaultInstructions(cmd)
	reportUserNameClashes(cmd, scope.bundle, cfg)
	reportKeptLocalSpecs(cmd, cfg, scope.bundle)
	// Stop on sync's hand-written file guards before the first --fix write.
	if opts.fix {
		if err := guardRenders(readLedger("."), cfg, scope.bundle, opts.targets, doctorHandWrittenGuard(cfg, scope.bundle, opts), outputFor(cmd)); err != nil {
			return err
		}
	}
	skillOverrides := 0
	if claudeSkillOverridesSelected(cfg, targets) {
		overrides := collectClaudeSkillOverrides(cfg, scope.bundle, opts.checks == "project")
		reportClaudeSkillOverrides(cmd, overrides)
		for _, report := range overrides {
			// With --fix the local entries are cleared below.
			if report.problem != "" || len(report.unknown) > 0 || report.actionable() && (!opts.fix || !report.editable) {
				skillOverrides++
			}
		}
		if opts.fix {
			if err := fixClaudeSkillOverrides(cmd, localSkillOverrides(overrides), opts.backup); err != nil {
				return err
			}
		}
	}
	if migrationHint != "" {
		cmd.Println()
		cmd.Println("Spec migrations:")
		cmd.Printf("  ! %s\n", migrationHint)
	}

	return reportDoctorOutputChecks(cmd, opts, cfg, scope.bundle, quiet, doctorTextFindings{
		lint:               lint,
		unmanaged:          unmanaged,
		unmanagedUnchecked: unmanagedErr != nil,
		requiresUnchecked:  requiresUnchecked,
		skillOverrides:     skillOverrides,
	})
}

func reportDoctorOutputChecks(cmd *cobra.Command, opts doctorOptions, cfg *config.Config, source spec.Bundle, quiet bool, findings doctorTextFindings) error {
	targets := opts.targets
	// 4. Drift
	drift, err := reportDoctorDrift(cmd, opts, cfg, source)
	if err != nil {
		return err
	}
	bundle := drift.bundle

	// 4b. Optional: globs that match nothing in the working tree.
	unloadableRules := 0
	if opts.checkGlobs {
		n, err := reportUnmatchedGlobs(cmd, ".")
		if err != nil {
			return err
		}
		unloadableRules = n
	}

	// 4c. Optional: relative links in emitted skill documents
	// whose destination is missing on disk.
	brokenRefs := 0
	if opts.checkRefs {
		n, err := reportBrokenReferences(cmd, targets)
		if err != nil {
			return err
		}
		brokenRefs = n
	}

	// 4d. Generated files git tracks despite ignoring.
	reportTrackedIgnored(cmd, drift.reports)

	// 4e. Ignored files a clone or cloud agent starts without.
	cloneSetup := collectCloneSetup(".", cfg, bundle, driftGeneratedPaths(drift.reports), opts.checks != "project")
	reportCloneSetup(cmd, cloneSetup)

	// 5. MCP resolution
	mcpCommands := reportMCPCommandResolution(cmd, cfg, bundle, targets)
	mcpEnv := reportMCPUnsetEnvRefs(cmd, cfg, bundle, targets)

	// 5b. Hook script body divergence across per-tool stashes.
	scriptDrift, err := reportDivergentHookScripts(cmd, ".")
	if err != nil {
		return err
	}
	drift.copiesOnly = drift.copiesOnly && !scriptDrift
	drift.hasDrift = drift.hasDrift || scriptDrift || len(drift.copies) > 0

	packaging := collectPackagingIgnoreFindings(drift.reports)
	reportPackagingIgnoreFindings(cmd, packaging)
	hookTrust, trustCheck := doctorTrustForScope(cfg, targets, opts.checks)
	if trustCheck != nil && !quiet {
		cmd.Printf("\nCodex hook trust:\n  SKIPPED: %s\n", trustCheck.Reason)
	}
	reportCodexHookTrust(cmd, hookTrust)
	mergedHooks := mergedClaudeHookSpecs(cfg, bundle)
	reportMergedClaudeHookSpecs(cmd, cfg, mergedHooks)

	findings.drift = drift
	findings.scriptDrift = scriptDrift
	findings.hookTrust = hookTrust
	findings.packaging = packaging
	findings.mergedHooks = len(mergedHooks)
	findings.unloadableRules = unloadableRules
	findings.brokenRefs = brokenRefs
	findings.cloneSetup = cloneSetup
	findings.mcpCommands = mcpCommands
	findings.mcpEnv = mcpEnv
	return finishDoctorText(cmd, opts, cfg, findings)
}

// doctorDrift is what the drift step found, and the bundle the later
// steps read.
type doctorDrift struct {
	bundle        spec.Bundle
	copies        []nestedClaudeCopy
	removedCopies int
	reports       []driftReport
	hasDrift      bool
	copiesOnly    bool
	// handWritten means sync's guard stops on a file it did not write,
	// so neither sync nor doctor --fix reconciles until the user acts.
	handWritten bool
}

// reportDoctorDrift prints the drift section. With --fix it first removes
// nested CLAUDE.md copies, which would stop the drift check.
func reportDoctorDrift(cmd *cobra.Command, opts doctorOptions, cfg *config.Config, bundle spec.Bundle) (doctorDrift, error) {
	section := newDoctorSection(cmd, "Sync drift:")
	var copies []nestedClaudeCopy
	if !noTargetsKept(cfg) {
		copies = nestedClaudeCopies(cfg, bundle)
	}
	if len(copies) > 0 {
		section.open()
	}
	reportNestedClaudeCopies(cmd, copies)
	removedCopies := 0
	var err error
	if opts.fix {
		if removedCopies, err = removeNestedClaudeCopies(copies, opts.backup, outputFor(cmd).Notes); err != nil {
			return doctorDrift{}, err
		}
	}
	// A removed copy can itself be a spec, when rules are sourced
	// from the project tree, so load the project again after one.
	if removedCopies > 0 {
		if _, bundle, err = loadProjectFor(cmd, "."); err != nil {
			return doctorDrift{}, err
		}
	}
	reports, handWritten, err := collectDoctorDrift(cfg, bundle, opts, outputFor(cmd))
	if err != nil {
		return doctorDrift{}, err
	}
	if handWritten != nil {
		if opts.fix {
			return doctorDrift{}, handWritten
		}
		handWritten = withoutNothingWritten(handWritten)
		section.findingf("  ✗ %s\n", strings.ReplaceAll(handWritten.Error(), "\n", "\n  "))
	}
	displayReports, err := doctorPreviewDrift(reports, cfg)
	if err != nil {
		return doctorDrift{}, err
	}
	// An unsynced clone has every file missing: name the first few, so
	// the next step stays on screen. -v and --json keep the full lists.
	limit := doctorDriftListCap
	out := outputFor(cmd)
	if out.Verbosity >= levelVerbose {
		limit = 0
	}
	// Drift fails doctor, so --quiet still names the files. With --fix
	// they are reconciled next, and --quiet stays silent.
	if section.quiet && !opts.fix {
		for _, r := range displayReports {
			if r.hasDrift() {
				section.open()
			}
		}
		out.Verbosity = levelDefault
	}
	hasDrift := printDriftCapped(displayReports, limit, out)
	// A target that did not resolve was warned about and skipped,
	// so its files were never compared.
	if !hasDrift && len(copies) == 0 && allTargetsResolve(opts.targets, cfg.Targets) {
		section.passf("  ✓ generated files in sync\n")
	}
	return doctorDrift{
		bundle:        bundle,
		copies:        copies,
		removedCopies: removedCopies,
		reports:       reports,
		hasDrift:      hasDrift || handWritten != nil,
		copiesOnly:    !hasDrift && handWritten == nil && len(copies) > 0,
		handWritten:   handWritten != nil,
	}, nil
}

// collectDoctorDrift collects the drift and runs sync's hand-written
// file guards on it. It returns their stop apart, so doctor reports it
// and doctor --fix stops on it as sync does.
func collectDoctorDrift(cfg *config.Config, bundle spec.Bundle, opts doctorOptions, outputs ...runOutput) ([]driftReport, error, error) {
	check := doctorHandWrittenGuard(cfg, bundle, opts)
	var handWritten error
	guard := func(renders *targetRenders, readerCfg *config.Config) error {
		handWritten = check(renders, readerCfg)
		return nil
	}
	reports, err := collectGuardedDrift(readLedger("."), cfg, bundle, opts.targets, nil, "", guard, outputs...)
	return reports, handWritten, err
}

// doctorHandWrittenGuard runs sync's hand-written file guards for the
// doctor targets. Only --fix writes, so only --fix --backup passes them.
func doctorHandWrittenGuard(cfg *config.Config, bundle spec.Bundle, opts doctorOptions) func(*targetRenders, *config.Config) error {
	outputs := readLedger(".").State.Outputs
	backup := opts.fix && opts.backup
	return func(renders *targetRenders, readerCfg *config.Config) error {
		readers := opts.targets
		if len(readers) == 0 {
			readers = readerCfg.Targets
		}
		instructions := keepHandWrittenInstructions(cfg, bundle, readers, outputs, backup, false)
		stop, isStop := errors.AsType[handWrittenStop](instructions)
		if instructions != nil && !isStop {
			return instructions
		}
		mcp := keepHandWrittenMCPFiles(renders, readerCfg, readers, outputs, backup, false)
		if mcpStop, ok := errors.AsType[handWrittenStop](mcp); ok {
			return append(stop, mcpStop...)
		}
		if mcp != nil {
			return mcp
		}
		return stop.err()
	}
}

// finishDoctorText suggests the next step, then decides the exit: the
// opt-in gates first, then drift (reconciled with --fix), hook trust, lint.
func finishDoctorText(cmd *cobra.Command, opts doctorOptions, cfg *config.Config, f doctorTextFindings) error {
	// 6. Next step
	reports := f.drift.reports
	manualFiles, manualOnly := manualOnlyDrift(reports)
	// Hook script divergence is drift a scope document does not explain.
	manualOnly = manualOnly && !f.scriptDrift && len(f.drift.copies) == 0 && !f.drift.handWritten
	doctorNextStep(cmd, doctorNextStepInput{
		drift: f.drift.hasDrift, manualOnly: manualOnly, manual: manualFiles,
		fixOnly: f.drift.copiesOnly, handWritten: f.drift.handWritten,
		lintFindings: len(f.lint), hookFindings: len(f.hookTrust), unmanaged: f.unmanaged, unmanagedUnchecked: f.unmanagedUnchecked, requiresUnchecked: f.requiresUnchecked,
		packaging: len(f.packaging), mergedHookSpecs: f.mergedHooks,
		mcpCommands: f.mcpCommands, mcpEnv: f.mcpEnv, skillOverrides: f.skillOverrides,
		unloadableRules: f.unloadableRules, brokenRefs: f.brokenRefs,
		cloneSetup: f.cloneSetup,
	})

	// A rule whose globs match nothing never loads, so it
	// silently does not exist. Reported before, but exit 0 meant
	// no CI step could gate on it (#617).
	if f.unloadableRules > 0 {
		return fmt.Errorf("%d rule%s with a glob matching no files will never load", f.unloadableRules, english.Plural(f.unloadableRules))
	}
	if f.brokenRefs > 0 {
		return fmt.Errorf("%d broken skill reference%s: a relative link points to a file missing from the emitted skill", f.brokenRefs, english.Plural(f.brokenRefs))
	}
	hookTrust := f.hookTrust
	if f.drift.hasDrift {
		if !opts.fix {
			if f.drift.handWritten {
				return errors.New("drift detected. keep or replace the hand-written file named above")
			}
			if manualOnly {
				return fmt.Errorf("drift detected. delete %s", manualRemovalAdvice(manualFiles))
			}
			if f.drift.copiesOnly {
				return errors.New("drift detected. run `agnostic-ai doctor --fix`")
			}
			return errors.New("drift detected. run `agnostic-ai sync` to reconcile, or `agnostic-ai doctor --fix`")
		}
		// Not acquireLedgerLock: doctor leaves .gitignore alone.
		lock, err := openProjectLock(".", "doctor --fix")
		if err != nil {
			return err
		}
		defer func() { _ = lock.Close() }()
		fixed, err := fixDrift(reports, opts.backup, outputFor(cmd))
		if err != nil {
			return err
		}
		removedOrphans, err := offerOrphanRemoval(cfg, reports, opts.backup, orphanRemovalPrompt(cmd), outputFor(cmd))
		if err != nil {
			return err
		}
		outputFor(cmd).Summaryf("→ reconciled %d file%s\n", fixed+f.drift.removedCopies+removedOrphans, english.Plural(fixed+f.drift.removedCopies+removedOrphans))
		hookTrust, _ = doctorTrustForScope(cfg, opts.targets, opts.checks)
		reportCodexHookTrust(cmd, hookTrust)
		if n := orphanedCount(reports); n > 0 {
			return fmt.Errorf("manual removal needed for %d orphaned file%s", n, english.Plural(n))
		}
	}
	if err := codexHookTrustErr(hookTrust); err != nil {
		return err
	}
	return lintErrorsErr(f.lint)
}

// doctorGateFindings are the checks besides drift that fail text mode.
// A nil globs means --check-globs was not passed.
type doctorGateFindings struct {
	globs        *[]unmatchedGlob
	nestedCopies []nestedClaudeCopy
	hookScripts  []divergentHookScript
}

// nestedCopyRecord is a nested CLAUDE.md a rule holds, as doctor --json lists it.
type nestedCopyRecord struct {
	Path string `json:"path"`
	Rule string `json:"rule"`
}

func nestedCopyRecords(copies []nestedClaudeCopy) []nestedCopyRecord {
	out := make([]nestedCopyRecord, 0, len(copies))
	for _, c := range copies {
		out = append(out, nestedCopyRecord{Path: filepath.ToSlash(c.path), Rule: c.rule})
	}
	return out
}

// doctorJSONOutput adds lint, hook trust, packaging warnings, skill overrides, the checks text mode fails on, and opt-in references and globs.
type doctorJSONOutput struct {
	jsonOutput
	Lint            []lintFinding            `json:"lint"`
	References      *[]referenceFinding      `json:"references,omitempty"`
	Globs           *[]unmatchedGlob         `json:"globs,omitempty"`
	NestedCopies    []nestedCopyRecord       `json:"nested_copies"`
	HookScriptDrift []divergentHookScript    `json:"hook_script_drift"`
	HookTrust       []codex.HookTrustFinding `json:"hook_trust"`
	HookTrustCheck  *doctorTrustCheck        `json:"hook_trust_check,omitempty"`
	PackagingIgnore []packagingIgnoreFinding `json:"packaging_ignore"`
	// CoverageAccepted counts the coverage notes coverage.accept matches.
	CoverageAccepted int                   `json:"coverage_accepted"`
	SkillOverrides   []skillOverrideRecord `json:"skill_overrides"`
	// MCPCommands, MCPUnsetEnv and Unmanaged are the checks text mode
	// prints that never fail doctor.
	MCPCommands []mcpCommandCheck `json:"mcp_commands"`
	MCPUnsetEnv []mcpEnvCheck     `json:"mcp_unset_env"`
	Unmanaged   []unmanagedRecord `json:"unmanaged"`
}

// printDoctorJSON emits a JSON drift report for `doctor`. Mirrors the schema
// used by `sync --check --json`: missing, stale, and orphaned files appear
// in writes. Lint, hook trust, packaging, nested copy, and hook script findings have their own lists. With checkRefs, broken skill
// references appear in references, and with --check-globs, rules that never load appear in globs.
func printDoctorJSON(cmd *cobra.Command, reports []driftReport, handWritten error, gate doctorGateFindings, refs []referenceFinding, checkRefs bool, lint []lintFinding, coverageAccepted int, hookTrust []codex.HookTrustFinding, packaging []packagingIgnoreFinding, trustCheck *doctorTrustCheck, skillOverrides []skillOverrideRecord, advisories doctorAdvisories) error {
	if lint == nil {
		lint = []lintFinding{}
	}
	out := doctorJSONOutput{jsonOutput: jsonOutput{Version: "1", Command: "doctor", Writes: driftRecords(reports)}.forOutput(), Lint: slashLintPaths(lint), HookTrust: slashHookTrustPaths(hookTrust), PackagingIgnore: slashPackagingPaths(packaging), CoverageAccepted: coverageAccepted, HookTrustCheck: trustCheck, SkillOverrides: skillOverrides,
		Globs: gate.globs, NestedCopies: nestedCopyRecords(gate.nestedCopies), HookScriptDrift: gate.hookScripts}
	out.MCPCommands, out.MCPUnsetEnv, out.Unmanaged = advisories.mcpCommands, advisories.mcpUnsetEnv, advisories.unmanaged
	for _, err := range advisories.unmanagedErrs {
		out.addError(err)
	}
	out.Writes = withHandWrittenReasons(out.Writes, handWritten)
	if _, stop := errors.AsType[handWrittenStop](handWritten); !stop {
		out.addError(withoutNothingWritten(handWritten))
	}
	if out.HookScriptDrift == nil {
		out.HookScriptDrift = []divergentHookScript{}
	}
	if out.HookTrust == nil {
		out.HookTrust = []codex.HookTrustFinding{}
	}
	if out.PackagingIgnore == nil {
		out.PackagingIgnore = []packagingIgnoreFinding{}
	}
	if checkRefs {
		if refs == nil {
			refs = []referenceFinding{}
		}
		slashed := slashReferencePaths(refs)
		out.References = &slashed
	}
	if err := writeIndentedJSON(cmd, out); err != nil {
		return err
	}
	if gate.globs != nil && len(*gate.globs) > 0 {
		return fmt.Errorf("%d rule%s with a glob matching no files will never load", len(*gate.globs), english.Plural(len(*gate.globs)))
	}
	if len(out.Writes) > 0 || len(out.NestedCopies) > 0 || len(out.HookScriptDrift) > 0 {
		return errors.New("drift detected")
	}
	if len(refs) > 0 {
		return fmt.Errorf("%d broken skill reference%s", len(refs), english.Plural(len(refs)))
	}
	if err := codexHookTrustErr(hookTrust); err != nil {
		return err
	}
	return lintErrorsErr(lint)
}

// withHandWrittenReasons gives each write a hand-written file guard stops
// on the reason and steps doctor's text output names.
func withHandWrittenReasons(writes []fileRecord, guard error) []fileRecord {
	stop, ok := errors.AsType[handWrittenStop](guard)
	if !ok {
		return writes
	}
	for i, w := range writes {
		for _, f := range stop {
			if w.Path == f.path {
				writes[i].Reason = f.message
			}
		}
	}
	return writes
}
