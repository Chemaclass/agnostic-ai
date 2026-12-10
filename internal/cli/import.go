package cli

import (
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"

	"github.com/spf13/cobra"

	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/errs"
	"github.com/chemaclass/agnostic-ai/internal/projectfs"
	"github.com/chemaclass/agnostic-ai/internal/suggest"
)

// importSourceNames lists every source runImport dispatches. Both the
// help text and multi-source validation read it, so the two cannot
// disagree: when they were separate lists, `import antigravity codex`
// failed with an error that named antigravity as supported (#905).
var importSourceNames = []string{
	"codebuddy",
	"aider", "amp", "antigravity", "augment", "claude", "cline", "codex", "continue",
	"copilot", "crush", "cursor", "ellipsis", "factory", "gemini", "qwen", "goose", "grok", "junie", "kilo", "kiro",
	"kimi", "opencode", "openhands", "pi", "qoder", "trae", "vibe", "warp", "windsurf", "zed",
}

// importSources lists every source the import command accepts, used in
// help text and error messages.
func importSources() string {
	names := append([]string(nil), importSourceNames...)
	slices.Sort(names)
	return strings.Join(names, ", ")
}

// completeImportSources offers each source not yet on the command line.
func completeImportSources(_ *cobra.Command, args []string, toComplete string) ([]cobra.Completion, cobra.ShellCompDirective) {
	var out []cobra.Completion
	for _, name := range append(slices.Sorted(slices.Values(importSourceNames)), "all") {
		if strings.HasPrefix(name, toComplete) && !slices.Contains(args, name) {
			out = append(out, name)
		}
	}
	return out, cobra.ShellCompDirectiveNoFileComp
}

func newImportCmd() *cobra.Command {
	var dryRun, diff, userLevel, overwrite bool
	cmd := &cobra.Command{
		Use:   "import <source>...",
		Short: "Import existing config from one or more AI CLIs into this project's source directories.",
		Long: "Reads agnostic-ai.yaml to resolve source paths, then translates " +
			"existing AI CLI configurations into agnostic specs. Sources: " + importSources() + ". " +
			"Pass multiple sources to import from each in order; each adds to " +
			"`.agnostic-ai/AGNOSTIC_AI.md` the sections of its top-level instructions file it lacks. " +
			"`--dry-run` runs the import in a temporary copy of the project (without .git) and " +
			"lists the files it would write; the project stays untouched. Add `--diff` to show " +
			"each proposed change, which sources wrote it, and where sources disagree. " +
			"A spec the tool shows unchanged stays as it is. An import that would replace an " +
			"existing spec with different content, or lose `::target` blocks the tool " +
			"does not show, stops before writing anything and lists each one; `--overwrite` replaces them. " +
			"A tool's own memory store is not imported here: `agnostic-ai memory import` copies its facts into personal memory.",
		Example: `  # Migrate an existing Claude Code project
  agnostic-ai init
  agnostic-ai import claude

  # Migrate from Cursor (.cursor/rules/*.mdc -> rules/*.md)
  agnostic-ai import cursor

  # Import from multiple CLIs in one shot (each adds the sections AGNOSTIC_AI.md lacks)
  agnostic-ai import claude codex

  # Import from every detected AI CLI in one shot
  agnostic-ai import all

  # Preview what would be imported without writing
  agnostic-ai import claude --dry-run

  # Review the proposed content and sources that compete for one file
  agnostic-ai import claude codex --dry-run --diff

  # Replace existing specs that hold different content
  agnostic-ai import claude --overwrite`,
		ValidArgsFunction: completeImportSources,
		Args: func(cmd *cobra.Command, args []string) error {
			if userLevel {
				return nil
			}
			return cobra.MinimumNArgs(1)(cmd, args)
		},
		// Flag checks run in PreRunE, before the guided upgrade can ask
		// anything in RunE.
		PreRunE: func(*cobra.Command, []string) error {
			switch {
			case userLevel && diff:
				return errs.Coded(errs.CodeFlagConflict, "--scope user does not support --diff")
			case userLevel && overwrite:
				return errs.Coded(errs.CodeFlagConflict, "--scope user does not support --overwrite")
			case !userLevel && diff && !dryRun:
				return errs.Coded(errs.CodeFlagConflict, "--diff requires --dry-run")
			}
			return nil
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			if userLevel {
				return runImportUser(cmd, args, dryRun)
			}
			if err := refuseUserSource(".", userHomeSpecsRemedy); err != nil {
				return err
			}
			// A name that cannot run, or a folder with no project, fails
			// before a preview prints a plan or the lock writes
			// .agnostic-ai/ and .gitignore.
			args, err := checkImportSources(args)
			if err != nil {
				return err
			}
			if _, _, err := config.ResolveConfigPath("."); err != nil {
				return importConfigError(err)
			}
			if err := checkImportSourceFolders("."); err != nil {
				return err
			}
			cfg, err := config.Load(".")
			if err != nil {
				return importConfigError(err)
			}
			if slices.Contains(args, "vibe") || slices.Contains(args, "all") {
				if err := validateVibeImport(".", cfg); err != nil {
					return err
				}
			}
			requirements := requirementsFor(cmd)
			if diff {
				return previewImport(args, overwrite, requirements, outputFor(cmd))
			}
			if dryRun {
				return dryRunImport(args, nil, overwrite, requirements, outputFor(cmd))
			}
			lock, undo, err := acquireUndoableLedgerLock(".", "import")
			if err != nil {
				return err
			}
			err = runImportArgs(args, overwrite, requirements, outputFor(cmd))
			if errors.Is(err, errImportUndone) {
				return errors.Join(err, undo())
			}
			_ = lock.Close()
			return err
		},
	}
	cmd.Flags().BoolVar(&dryRun, "dry-run", false, "Report which spec files would be written without touching disk.")
	addScopeFlag(cmd, &userLevel, "Read the user settings, MCP files, and Kiro hook files sync --scope user writes into specs in $AGNOSTIC_AI_HOME (default ~/.agnostic-ai). Takes target names, or none for every supported one. Never replaces an existing spec.")
	cmd.Flags().BoolVar(&overwrite, "overwrite", false, "Replace existing specs the import would change. Keys the tool never shows and comments on kept keys stay; ::target blocks for other tools are lost. Without it, an import that would replace a spec with different content stops before writing anything.")
	cmd.Flags().BoolVar(&diff, "diff", false, "With --dry-run, show created, changed, and unchanged destinations, a unified diff per change, and sources that propose different content for one destination.")
	cmd.AddCommand(newImportReconcileCmd())
	return cmd
}

// runImportArgs imports every named source in order, and stops when that
// replaces an existing spec with different content, unless overwrite is
// set (see runGuardedImport).
func runImportArgs(args []string, overwrite bool, requirements requirementOptions, outputs ...runOutput) error {
	importReportsNoChange = true
	defer func() { importReportsNoChange = false }()
	run := func(access importPreviewAccess) error { return importArgsWithAccess(args, access) }
	return runGuardedImport(overwrite, func([]string) string { return importOverwriteRemedy(args) }, run, requirements, importPreviewAccess{}, selectOutput(outputs))
}

// importArgs loads the project config from the working directory and
// imports every named source in order.
func importArgs(args []string) error {
	return importArgsWithAccess(args, importPreviewAccess{})
}

func importArgsWithAccess(args []string, access importPreviewAccess) error {
	im := access.importer()
	cfg, _, err := config.LoadWithAccess(".", access.planned)
	if err != nil {
		return importConfigError(err)
	}
	return withImportTree(".", func() error {
		return withImportViewGuardAccess(".", access, func() error {
			return im.withLocalImportGuard(".", cfg, func() error {
				if len(args) == 1 {
					return im.runImport(".", args[0], cfg)
				}
				return im.runImportMany(".", args, cfg)
			})
		})
	})
}

// runImport imports source, then the rules source reads from a shared
// entry point instead of its own rule files.
func runImport(root, source string, cfg *config.Config) error {
	return importer{}.runImport(root, source, cfg)
}

func (im importer) runImport(root, source string, cfg *config.Config) error {
	release, err := im.restrictImportWrites(root, cfg.Sources)
	if err != nil {
		return err
	}
	defer release()
	if err := im.runImportSource(root, source, cfg); err != nil {
		return err
	}
	if source != "all" {
		im.endImportSummary(source, cfg)
	}
	if err := im.importInlinedEntryPointRules(root, source, cfg); err != nil {
		return err
	}
	if source != "all" && len(importRunSources) == 0 {
		im.printImportNextSteps(root, source)
	}
	return nil
}

// runImportSource dispatches to the per-source importer.
func (im importer) runImportSource(root, source string, cfg *config.Config) error {
	files := im.files
	if rec := im.recorder(); rec != nil && source != "all" {
		rec.beginSource(source)
	}
	if source != "all" {
		importLocal.beginSource(source)
		importView.beginSource(source)
	}
	prior := importHookConfig
	importHookConfig = cfg
	defer func() { importHookConfig = prior }()
	if source != "all" {
		priorTarget := importScopeTarget
		importScopeTarget = source
		defer func() { importScopeTarget = priorTarget }()
	}
	// A run of several sources checks them all first (see importEach).
	if source != "all" && len(importRunSources) == 0 {
		if err := checkImportNativeLinksWithAccess(root, cfg, files); err != nil {
			return err
		}
	}
	src := cfg.Sources
	switch source {
	case "all":
		return im.importAll(root, cfg)
	case "codebuddy":
		return im.importFromCodebuddy(root, cfg)
	case "claude":
		return im.importFromClaude(root, src, claudeLayoutFor(cfg))
	case "codex":
		return im.importFromCodex(root, src, importCodexOpts{
			Shred:     cfg.Import.Codex.Shred,
			RulesFile: codexRulesFileFromCfg(cfg),
			SyncRoots: importSyncRoots(root),
		})
	case "cursor":
		return im.importFromCursor(root, src)
	case "cline":
		return im.importFromCline(root, src)
	case "aider":
		return im.importFromAider(root, src)
	case "pi":
		return im.importFromPi(root, cfg)
	case "amp":
		return im.importFromAmp(root, src)
	case "warp":
		return im.importFromWarp(root, src)
	case "qwen":
		return im.importFromQwen(root, src)
	case "gemini":
		return im.importFromGemini(root, src)
	case "copilot":
		return im.importFromCopilot(root, src, cfg)
	case "opencode":
		return im.importFromOpencode(root, src)
	case "zed":
		return im.importFromZed(root, src)
	case "antigravity":
		return im.importFromAntigravity(root, src, cfg)
	case "augment":
		return im.importFromAugment(root, src)
	case "continue":
		return im.importFromContinue(root, src)
	case "kiro":
		return im.importFromKiro(root, cfg)
	case "kilo":
		return im.importKiloIgnore(root, src)
	case "crush":
		return im.importFromCrush(root, src)
	case "windsurf":
		return im.importFromWindsurf(root, src, cfg)
	case "trae":
		return im.importFromTrae(root, src)
	case "junie":
		return im.importFromJunie(root, src)
	case "kimi":
		return im.importFromKimi(root, src, cfg)
	case "vibe":
		return im.importFromVibe(root, src, cfg)
	case "qoder":
		return im.importFromQoder(root, cfg)
	case "goose":
		return im.importFromGoose(root, src)
	case "openhands":
		return im.importFromOpenhands(root, src)
	case "factory":
		return im.importFromFactory(root, src)
	case "grok":
		return im.importFromGrok(root, src, cfg)
	case "ellipsis":
		return im.importFromEllipsis(root, src, cfg)
	}
	return errs.Coded(errs.CodeImportFileUnknown,
		"unknown source: %q (supported: %s, all)", source, importSources())
}

// checkImportSources rejects a source name no importer answers to, and
// `all` next to other names, before any source runs. It returns the
// names as the importers spell them, so `Claude` imports claude. A name
// close to one source gets that source as a suggestion; any other gets
// the whole list.
func checkImportSources(sources []string) ([]string, error) {
	names := append(slices.Clone(importSourceNames), "all")
	out := make([]string, len(sources))
	for i, s := range sources {
		if lower := strings.ToLower(s); slices.Contains(names, lower) {
			s = lower
		}
		out[i] = s
		switch {
		case s == "all" && len(sources) > 1:
			return nil, errs.Coded(errs.CodeImportFileUnknown,
				"`all` cannot be combined with other sources")
		case slices.Contains(names, s):
		default:
			if near := suggest.Name(s, names); near != "" {
				return nil, errs.Coded(errs.CodeImportFileUnknown,
					"unknown source %q (did you mean %s?)", s, near)
			}
			return nil, errs.Coded(errs.CodeImportFileUnknown,
				"unknown source: %q (supported: %s, all)", s, importSources())
		}
	}
	return out, nil
}

// runImportMany imports from each named source in order. Each adds to
// `.agnostic-ai/AGNOSTIC_AI.md` the sections of its top-level
// instructions file it lacks. Sources are validated up-front so a typo
// on arg N fails before any writes happen.
func runImportMany(root string, sources []string, cfg *config.Config) error {
	return importer{}.runImportMany(root, sources, cfg)
}

func (im importer) runImportMany(root string, sources []string, cfg *config.Config) error {
	sources, err := checkImportSources(sources)
	if err != nil {
		return err
	}
	imported, err := im.importEach(root, sources, cfg)
	if imported {
		im.printImportNextSteps(root, sources...)
	}
	return err
}

// importEach imports from each source in order as one run, reports
// whether at least one succeeded, and returns importFailedError naming
// the ones that failed.
func (im importer) importEach(root string, sources []string, cfg *config.Config) (imported bool, err error) {
	files := im.files
	// A refused link stops the whole run before any source writes, so
	// no other tool's specs land beside a half import.
	if err := checkImportNativeLinksWithAccess(root, cfg, files); err != nil {
		return false, err
	}
	setImportRunSources(sources)
	defer setImportRunSources(nil)
	flushWarnings := im.holdEntryPointWarnings(root)
	var failed []string
	var failures []error
	for _, s := range sources {
		_, _ = fmt.Fprintf(os.Stdout, "→ importing from %s\n", s)
		if err := im.runImport(root, s, cfg); err != nil {
			_, _ = fmt.Fprintf(os.Stderr, "! %s: %v\n", s, im.previewPathsInError(err))
			failed = append(failed, s)
			failures = append(failures, err)
		}
	}
	flushWarnings()
	imported = len(failed) < len(sources)
	if len(failed) > 0 {
		if imported {
			return imported, fmt.Errorf("%w%w", importFailedError(failed, failures), errImportKeepsOthers)
		}
		// Every source failed, so the run drops what it printed, the
		// reasons included. A link refusal names the link to replace, so
		// the error carries it.
		err := importFailedError(failed, failures)
		var named []string
		for _, failure := range failures {
			if _, refused := errors.AsType[*projectfs.LinkRefusal](failure); refused && !slices.Contains(named, failure.Error()) {
				named = append(named, failure.Error())
				err = errors.Join(err, failure)
			}
		}
		return imported, err
	}
	return imported, nil
}

// isKnownImportSource reports whether source is dispatched by runImport.
func isKnownImportSource(source string) bool {
	return slices.Contains(importSourceNames, source)
}

// detectImportSources splits the targets detected under root into the
// ones runImport dispatches and the ones it has no importer for.
// Detection covers every target because `init` and the sync picker use
// it too, so every import path filters through here: `import all` once
// tried openhands and factory and failed on each (#1052).
func detectImportSources(root string) (importable, unsupported []string) {
	return detectImportSourcesWithAccess(root, projectfs.Access{})
}

func detectImportSourcesWithAccess(root string, files projectfs.Access) (importable, unsupported []string) {
	for _, t := range detectExistingTargetsWithAccess(root, files) {
		if isKnownImportSource(t) {
			importable = append(importable, t)
		} else {
			unsupported = append(unsupported, t)
		}
	}
	return importable, unsupported
}

// importAll detects every AI CLI present in root and imports from each,
// then folds a hand-written root AGENTS.md into AGNOSTIC_AI.md.
func importAll(root string, cfg *config.Config) error {
	return importer{}.importAll(root, cfg)
}

func (im importer) importAll(root string, cfg *config.Config) error {
	files := im.files
	detected, unsupported := detectImportSourcesWithAccess(root, files)
	for _, t := range unsupported {
		_, _ = fmt.Fprintf(os.Stdout, "- skipping %s: detected, but there is no importer for it\n", t)
	}
	importAllSkippedEntryFiles, importAllRoot = map[string]bool{}, root
	defer func() { importAllSkippedEntryFiles, importAllRoot = nil, "" }()
	if len(detected) == 0 {
		folded, err := im.foldRootAgentsMainFile(root)
		if err != nil {
			return err
		}
		if !folded {
			fmt.Println("no importable AI CLI configs detected")
		}
		return nil
	}
	imported, importErr := im.importEach(root, detected, cfg)
	if _, err := im.foldRootAgentsMainFile(root); err != nil {
		return err
	}
	if imported {
		im.printImportNextSteps(root, detected...)
	}
	return importErr
}

// importConfigError returns a config load failure as the import command
// reports it. A missing config stays the coded error every command
// prints, code first, whose fix line gives the init advice once, or
// points at the enclosing project. Any other failure names the step.
func importConfigError(err error) error {
	if errs.CodeOf(err) == errs.CodeConfigMissing {
		return err
	}
	return fmt.Errorf("load config: %w", err)
}
