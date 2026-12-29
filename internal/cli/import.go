package cli

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/spf13/cobra"

	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/errs"
	"github.com/chemaclass/agnostic-ai/internal/importer"
	"github.com/chemaclass/agnostic-ai/internal/ledger"
	"github.com/chemaclass/agnostic-ai/internal/projectfs"
	"github.com/chemaclass/agnostic-ai/internal/suggest"
)

// importSources lists every source the import command accepts, used in
// help text and error messages.
func importSources() string {
	names := append([]string(nil), importer.ImportSourceNames...)
	slices.Sort(names)
	return strings.Join(names, ", ")
}

// completeImportSources offers each source not yet on the command line.
func completeImportSources(_ *cobra.Command, args []string, toComplete string) ([]cobra.Completion, cobra.ShellCompDirective) {
	var out []cobra.Completion
	for _, name := range append(slices.Sorted(slices.Values(importer.ImportSourceNames)), "all") {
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
			if err := importer.CheckImportSourceFolders("."); err != nil {
				return err
			}
			cfg, err := config.Load(".")
			if err != nil {
				return importConfigError(err)
			}
			if slices.Contains(args, "vibe") || slices.Contains(args, "all") {
				var im importer.Importer
				if err := im.ValidateVibeImport(".", cfg); err != nil {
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
			if errors.Is(err, importer.ErrImportUndone) {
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
// set (see RunGuardedImport).
func runImportArgs(args []string, overwrite bool, requirements requirementOptions, outputs ...runOutput) error {
	run := func(access importer.ImportPreviewAccess) error { return importArgsWithAccess(args, access) }
	out := selectOutput(outputs)
	access := importer.NewImportPreviewAccess(&cliImportHost{requirements: requirements}, out, cliImportFiles())
	access.NextSteps = &importer.ImportNextSteps{ReportsNoChange: true}
	return importer.RunGuardedImport(overwrite, func([]string) string { return importer.ImportOverwriteRemedy(args) }, run, access, out)
}

// importArgs loads the project config from the working directory and
// imports every named source in order.
func importArgs(args []string) error {
	return importArgsWithAccess(args, importer.NewImportPreviewAccess(&cliImportHost{}, defaultOutput(), cliImportFiles()))
}

func importArgsWithAccess(args []string, access importer.ImportPreviewAccess) error {
	cfg, _, err := config.LoadWithAccess(".", access.Planned)
	if err != nil {
		return importConfigError(err)
	}
	im := access.Importer().WithImportTree(".")
	return im.WithImportViewGuard(".", access, func(im importer.Importer) error {
		return im.WithLocalImportGuard(".", cfg, func(im importer.Importer) error {
			if len(args) == 1 {
				return runImportWithImporter(im, ".", args[0], cfg)
			}
			return runImportMany(im, ".", args, cfg)
		})
	})
}

func runImportWithImporter(im importer.Importer, root, source string, cfg *config.Config) error {
	im, err := im.RestrictImportWrites(root, cfg.Sources)
	if err != nil {
		return err
	}
	if err := runImportSource(im, root, source, cfg); err != nil {
		return err
	}
	if source != "all" {
		im.EndImportSummary(source, cfg)
	}
	if err := im.ImportInlinedEntryPointRules(root, source, cfg); err != nil {
		return err
	}
	if source != "all" && len(im.SourceScope().Sources) == 0 {
		im.PrintImportNextSteps(root, source)
	}
	return nil
}

// runImportSource dispatches to the per-source importer.
func runImportSource(im importer.Importer, root, source string, cfg *config.Config) error {
	if rec := im.Recorder(); rec != nil && source != "all" {
		rec.BeginSource(source)
	}
	if source != "all" {
		guards := im.GuardScope()
		guards.Local.BeginSource(source)
		guards.View.BeginSource(source)
	}
	scope := im.SourceScope()
	scope.Config = cfg
	scope.ModelAliases = ledger.ReadStateFileWithAccess(root, im.Files).ModelAliases
	if source != "all" {
		scope.Target = source
	}
	im = im.WithSourceScope(scope)
	// A run of several sources checks them all first (see importEach).
	if source != "all" && len(scope.Sources) == 0 {
		if err := im.CheckImportNativeLinks(root, cfg); err != nil {
			return err
		}
	}
	src := cfg.Sources
	switch source {
	case "all":
		return importAllWithImporter(im, root, cfg)
	case "codebuddy":
		return im.ImportFromCodebuddy(root, cfg)
	case "claude":
		return im.ImportFromClaude(root, src, importer.ClaudeLayoutFor(cfg))
	case "codex":
		return im.ImportFromCodex(root, src, importer.ImportCodexOpts{
			Shred:     cfg.Import.Codex.Shred,
			RulesFile: importer.CodexRulesFileFromCfg(cfg),
			SyncRoots: importer.ImportSyncRoots(root),
		})
	case "cursor":
		return im.ImportFromCursor(root, src)
	case "cline":
		return im.ImportFromCline(root, src)
	case "aider":
		return im.ImportFromAider(root, src, cfg)
	case "pi":
		return im.ImportFromPi(root, cfg)
	case "amp":
		return im.ImportFromAmp(root, src, cfg)
	case "warp":
		return im.ImportFromWarp(root, src)
	case "qwen":
		return im.ImportFromQwen(root, src)
	case "gemini":
		return im.ImportFromGemini(root, src)
	case "copilot":
		return im.ImportFromCopilot(root, src, cfg)
	case "opencode":
		return im.ImportFromOpencode(root, src)
	case "zed":
		return im.ImportFromZed(root, src)
	case "antigravity":
		return im.ImportFromAntigravity(root, src, cfg)
	case "augment":
		return im.ImportFromAugment(root, src)
	case "continue":
		return im.ImportFromContinue(root, src)
	case "kiro":
		return im.ImportFromKiro(root, cfg)
	case "kilo":
		return im.ImportKiloIgnore(root, src)
	case "crush":
		return im.ImportFromCrush(root, src)
	case "windsurf":
		return im.ImportFromWindsurf(root, src, cfg)
	case "trae":
		return im.ImportFromTrae(root, src)
	case "junie":
		return im.ImportFromJunie(root, src)
	case "kimi":
		return im.ImportFromKimi(root, src, cfg)
	case "vibe":
		return im.ImportFromVibe(root, src, cfg)
	case "qoder":
		return im.ImportFromQoder(root, cfg)
	case "goose":
		return im.ImportFromGoose(root, src)
	case "openhands":
		return im.ImportFromOpenhands(root, src)
	case "factory":
		return im.ImportFromFactory(root, src)
	case "grok":
		return im.ImportFromGrok(root, src, cfg)
	case "ellipsis":
		return im.ImportFromEllipsis(root, src, cfg)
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
	names := append(slices.Clone(importer.ImportSourceNames), "all")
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
			if err := config.ClosedTargetError("", s, ""); err != nil {
				return nil, err
			}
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
func runImportMany(im importer.Importer, root string, sources []string, cfg *config.Config) error {
	sources, err := checkImportSources(sources)
	if err != nil {
		return err
	}
	imported, err := importEach(im, root, sources, cfg)
	if imported {
		im.PrintImportNextSteps(root, sources...)
	}
	return err
}

// importEach imports from each source in order as one run, reports
// whether at least one succeeded, and returns ImportFailedError naming
// the ones that failed.
func importEach(im importer.Importer, root string, sources []string, cfg *config.Config) (imported bool, err error) {
	// A refused link stops the whole run before any source writes, so
	// no other tool's specs land beside a half import.
	if err := im.CheckImportNativeLinks(root, cfg); err != nil {
		return false, err
	}
	scope := im.SourceScope()
	scope.Sources = slices.Clone(sources)
	im, flushWarnings := im.WithSourceScope(scope).HoldEntryPointWarnings(root)
	var failed []string
	var failures []error
	stdout, stderr := im.Streams()
	for _, s := range sources {
		_, _ = fmt.Fprintf(stdout, "→ importing from %s\n", s)
		if err := runImportWithImporter(im, root, s, cfg); err != nil {
			_, _ = fmt.Fprintf(stderr, "! %s: %v\n", s, im.PreviewPathsInError(err))
			failed = append(failed, s)
			failures = append(failures, err)
		}
	}
	flushWarnings()
	imported = len(failed) < len(sources)
	if len(failed) > 0 {
		if imported {
			return imported, fmt.Errorf("%w%w", importer.ImportFailedError(failed, failures), importer.ErrImportKeepsOthers)
		}
		// Every source failed, so the run drops what it printed, the
		// reasons included. A link refusal names the link to replace, so
		// the error carries it.
		err := importer.ImportFailedError(failed, failures)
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

func importAllWithImporter(im importer.Importer, root string, cfg *config.Config) error {
	files := im.Files
	detected, unsupported := importer.DetectImportSourcesWithAccess(root, files)
	stdout, _ := im.Streams()
	for _, t := range unsupported {
		_, _ = fmt.Fprintf(stdout, "- skipping %s: detected, but there is no importer for it\n", t)
	}
	im = im.WithImportAll(root)
	if len(detected) == 0 {
		folded, err := im.FoldRootAgentsMainFile(root)
		if err != nil {
			return err
		}
		if !folded {
			_, _ = fmt.Fprintln(stdout, "no importable AI CLI configs detected")
		}
		return nil
	}
	imported, importErr := importEach(im, root, detected, cfg)
	if _, err := im.FoldRootAgentsMainFile(root); err != nil {
		return err
	}
	if imported {
		im.PrintImportNextSteps(root, detected...)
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
