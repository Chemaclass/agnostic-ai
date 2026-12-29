package cli

import (
	"embed"
	"fmt"
	"io"
	"path/filepath"
	"slices"
	"strings"

	"github.com/charmbracelet/huh"
	"github.com/spf13/cobra"

	"github.com/chemaclass/agnostic-ai/internal/atomicfile"
	"github.com/chemaclass/agnostic-ai/internal/companionapp"
	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/errs"
	"github.com/chemaclass/agnostic-ai/internal/importer"
	"github.com/chemaclass/agnostic-ai/internal/projectfs"
)

// defaultBaseDir is the default parent directory for scaffolded source
// folders (agents, skills, rules, hooks, mcps, commands).
const defaultBaseDir = projectfs.SourceBaseDir

// demoFS holds the example specs `init --demo` seeds: one minimal sample
// per source kind, plus the memory-curator skill and the script the demo
// hook runs. A fresh project can run `sync` immediately and see what each
// adapter produces.
//
//go:embed initdata/agents/* initdata/skills/* initdata/rules/* initdata/hooks/* initdata/mcps/* initdata/scripts/*
var demoFS embed.FS

type initFlags struct {
	demo, all, dryRun, memory bool
	gitignore                 switchValue
	preset, fromCLI           string
}

func newInitCmd() *cobra.Command {
	flags := initFlags{gitignore: switchValue(true)}
	cmd := &cobra.Command{
		Use:   "init [dir]",
		Short: "Scaffold an agnostic-ai project in the current directory.",
		Long: "Creates agnostic-ai.yaml, the managed .gitignore block, and a placeholder .agnostic-ai/AGNOSTIC_AI.md when none exists. " +
			"The default base dir is .agnostic-ai/, where each source folder is created on first use, by new, import, --demo or --preset. " +
			"Pass a positional argument to use another folder inside the project: init then creates the source folders up front " +
			"(use \".\" for the legacy root-level layout). " +
			"When stdin is a terminal, init prompts for which targets to enable " +
			"and whether to keep a managed .gitignore block of every emitted target path (default yes); " +
			"pipe a comma-separated list to skip the target prompt, or pass --all / -a " +
			"to skip both prompts and enable every supported target. " +
			"The prompt starts with the CLIs the project already uses ticked, else the CLIs found on PATH, " +
			"else claude and codex. With no terminal and nothing piped, init enables that same set and prints which it picked. " +
			"In a terminal, when the project has existing tool config, init offers to import it as --from all does. " +
			"The managed .gitignore block is on by default; pass --gitignore=off to commit generated outputs instead. " +
			"Pass --demo to seed example specs: a minimal one per source folder, the spec guard hooks, plus the memory-curator skill. " +
			"Pass --memory to enable shared memory, with repo mode for Git projects that ignore generated outputs. " +
			"Pass --preset <name> to seed idiomatic specs for a stack (go, ts-react, python). " +
			"Pass --from <cli> to scaffold and then import existing CLI config in one step.",
		Example: `  # Default: scaffold under .agnostic-ai/, prompt for targets when TTY
  agnostic-ai init

  # Scaffold and import existing Claude Code config in one step
  agnostic-ai init --from claude

  # Scaffold and import from every detected AI CLI
  agnostic-ai init --from all

  # Skip the prompt, enable every supported target
  agnostic-ai init --all

  # Share personal memory across worktrees
  agnostic-ai init --memory

  # Non-interactive: pipe the target list
  echo "claude,codex" | agnostic-ai init

  # Commit generated outputs instead of ignoring them
  agnostic-ai init --all --gitignore=off

  # Seed example specs, one per source folder plus the memory-curator skill
  agnostic-ai init --demo

  # Seed idiomatic specs for a stack
  agnostic-ai init --preset go
  agnostic-ai init --preset ts-react

  # Preview what would be scaffolded without writing
  agnostic-ai init --dry-run --all

  # Legacy root-level layout (agents/, skills/, rules/, ... at project root)
  agnostic-ai init .

  # Custom base directory
  agnostic-ai init config/ai`,
		Args: func(cmd *cobra.Command, args []string) error {
			// --gitignore is a switch, so `--gitignore off` leaves off as
			// the [dir] argument. Which word was meant is ambiguous, so
			// ask for the = form instead of guessing.
			if cmd.Flags().Changed("gitignore") {
				for _, a := range args {
					if _, err := parseSwitch(a); err == nil {
						return errs.Coded(errs.CodeFlagConflict, "%q after --gitignore is ambiguous: pass the value as --gitignore=on or --gitignore=off, or the folder as ./%s", a, a)
					}
				}
			}
			return cobra.MaximumNArgs(1)(cmd, args)
		},
		// The flag is checked before the folders are, so a typo in
		// --preset reads the same wherever init runs, and before the
		// guided upgrade can ask anything in RunE.
		PreRunE: func(*cobra.Command, []string) error {
			if flags.preset != "" {
				if err := validatePresetName(flags.preset); err != nil {
					return errs.Coded(errs.CodeFlagConflict, "%w", err)
				}
			}
			// Checked up front like the preset: the import runs after the
			// scaffold, and a typo there left a project the corrected
			// run then refused as already existing.
			if flags.fromCLI != "" && flags.fromCLI != "all" && !importer.IsKnownImportSource(flags.fromCLI) {
				if err := config.ClosedTargetError("", flags.fromCLI, ""); err != nil {
					return err
				}
				return errs.Coded(errs.CodeImportFileUnknown,
					"unknown source: %q (supported: %s, all)", flags.fromCLI, importSources())
			}
			return nil
		},
		RunE: flags.run,
	}
	cmd.Flags().BoolVar(&flags.demo, "demo", false,
		"Seed example specs, one per source folder plus the memory-curator skill.")
	cmd.Flags().BoolVar(&flags.memory, "memory", false,
		"Enable shared memory; use repo mode in Git projects with managed ignores.")
	cmd.Flags().BoolVarP(&flags.all, "all", "a", false,
		"Skip the target picker and enable every supported target.")
	cmd.Flags().StringVar(&flags.preset, "preset", "",
		"Seed stack-flavored starter specs (go, ts-react, python). Composes with --demo and --all.")
	cmd.Flags().BoolVar(&flags.dryRun, "dry-run", false,
		"Print files that would be scaffolded without writing.")
	cmd.Flags().StringVar(&flags.fromCLI, "from", "",
		"After scaffolding, import existing config from this CLI (e.g. claude, cursor, all).")
	cmd.Flags().Var(&flags.gitignore, "gitignore",
		"on or off: on sets gitignore.enabled, so sync keeps a managed .gitignore block of every emitted target path; off commits generated outputs instead. Without the flag, init asks in a terminal.")
	cmd.Flags().Lookup("gitignore").NoOptDefVal = "on"
	_ = cmd.RegisterFlagCompletionFunc("preset", func(_ *cobra.Command, _ []string, _ string) ([]string, cobra.ShellCompDirective) {
		return availablePresets(), cobra.ShellCompDirectiveNoFileComp
	})
	return cmd
}

func (flags *initFlags) run(cmd *cobra.Command, args []string) error {
	if err := refuseUserSource(".", userHomeSpecsRemedy); err != nil {
		return err
	}
	if _, _, missing := config.ResolveConfigPath("."); missing != nil {
		if err := refuseNestedProject(""); err != nil {
			return err
		}
	}
	base := defaultBaseDir
	if len(args) == 1 {
		base = args[0]
	}
	if err := validateInitBase(base); err != nil {
		return err
	}
	if err := checkScaffoldLinks(".", base, flags.preset, flags.demo, flags.memory); err != nil {
		return err
	}
	var piped []string
	pipedRead := false
	// A dry run runs these checks in the real run's order, without the
	// lock. Refuse before taking the lock when no lock file exists yet:
	// taking it would create the specs folder and its .gitignore lines,
	// and a refused init must leave the project as it found it. With a
	// lock file present another command may be running, and the lock
	// names it.
	if !projectfs.FileExists(filepath.Join(defaultBaseDir, projectLockName)) {
		if err := ensureNoExistingConfig(".", config.ConfigFileName); err != nil {
			return err
		}
	}
	// A piped target list is read before the lock is taken, so
	// a name init rejects leaves no specs folder or .gitignore
	// lines behind. A terminal is asked later, under the lock.
	if !flags.all && !stdinIsTerminal(cmd.InOrStdin()) {
		var err error
		if piped, err = selectTargetsForSync(cmd.InOrStdin(), nil); err != nil {
			return err
		}
		pipedRead = true
	}
	if flags.dryRun {
		if err := checkProjectLockPath("."); err != nil {
			return err
		}
	} else {
		lock, err := acquireProjectLock(".", "init")
		if err != nil {
			return err
		}
		defer func() { _ = lock.Close() }()
	}
	// Again under the lock, in case another init won the race.
	// Stop before the target picker, which prompts or prints
	// its choice for a project init will not write.
	if err := ensureNoExistingConfig(".", config.ConfigFileName); err != nil {
		return err
	}
	targets := allTargetNames()
	if !flags.all {
		defaults, kind := initDefaultTargets(".")
		picked := piped
		if !pipedRead {
			var err error
			if picked, err = selectTargetsForSync(cmd.InOrStdin(), defaults); err != nil {
				return err
			}
		}
		targets = picked
		if len(targets) == 0 {
			targets = fallbackInitTargets(cmd.ErrOrStderr(), defaults, kind, outputFor(cmd))
		}
	}
	gitignoreEnabled, gitignoreDefaulted, err := resolveGitignoreChoice(cmd, flags.all, bool(flags.gitignore))
	if err != nil {
		return err
	}
	if flags.fromCLI == "" && !flags.all && !flags.dryRun {
		flags.fromCLI, err = offerExistingImport(".", stdinIsTerminal(cmd.InOrStdin()), promptImportExisting)
		if err != nil {
			return err
		}
	}
	// The scaffold writes agnostic-ai.yaml, so only the personal file can
	// name a source folder the import that follows writes into.
	if flags.fromCLI != "" {
		if err := importer.CheckLocalSourceFolders("."); err != nil {
			return err
		}
	}
	opts := scaffoldOptions{
		output:           outputFor(cmd),
		Root:             ".",
		Base:             base,
		Targets:          targets,
		Preset:           flags.preset,
		Demo:             flags.demo,
		DryRun:           flags.dryRun,
		GitignoreEnabled: gitignoreEnabled,
		MemoryEnabled:    flags.memory,
		ImportFollows:    flags.fromCLI != "",
		Version:          cmd.Root().Version,
	}
	if err := scaffold(opts); err != nil {
		return err
	}
	if gitignoreDefaulted && !flags.dryRun && outputFor(cmd).Verbosity >= levelDefault {
		_, _ = fmt.Fprintln(cmd.ErrOrStderr(), gitignoreDefaultNote)
	}
	if gitignoreEnabled && !flags.dryRun && outputFor(cmd).Verbosity >= levelDefault {
		for _, note := range ignoredOutputNotes(targets) {
			_, _ = fmt.Fprintln(cmd.ErrOrStderr(), note)
		}
	}
	if release, stable := companionapp.StableReleaseVersion(opts.Version); stable && !gitignoreEnabled && !flags.dryRun && outputFor(cmd).Verbosity >= levelDefault {
		_, _ = fmt.Fprintln(cmd.ErrOrStderr(), requiresExactPinNote(release))
	}
	return flags.importAfterInit(cmd, opts)
}

func (flags *initFlags) importAfterInit(cmd *cobra.Command, opts scaffoldOptions) error {
	if flags.fromCLI == "" {
		return nil
	}
	if flags.dryRun {
		opts.DryRun = false
		prepare := func(writer atomicfile.Writer) error {
			files := projectfs.Access{Writer: writer}
			lock, err := acquireProjectLockWithAccess(".", "init", files)
			if err != nil {
				return err
			}
			defer func() { _ = lock.Close() }()
			opts.Files = files
			return scaffoldSilently(opts)
		}
		return dryRunImport([]string{flags.fromCLI}, prepare, false, requirementsFor(cmd), outputFor(cmd))
	}
	cfg, err := config.Load(".")
	if err != nil {
		return fmt.Errorf("load config after init: %w", err)
	}
	run := func(access importer.ImportPreviewAccess) error {
		im := access.Importer().WithImportTree(".")
		return im.WithImportViewGuard(".", access, func(im importer.Importer) error {
			return im.WithLocalImportGuard(".", cfg, func(im importer.Importer) error {
				return runImportWithImporter(im, ".", flags.fromCLI, cfg)
			})
		})
	}
	steps := &importer.ImportNextSteps{}
	out := outputFor(cmd)
	access := importer.NewImportPreviewAccess(&cliImportHost{requirements: requirementsFor(cmd)}, out, cliImportFiles())
	access.NextSteps = steps
	if err := importer.RunGuardedImport(false, func([]string) string {
		return importer.ImportOverwriteRemedy([]string{flags.fromCLI})
	}, run, access, out); err != nil {
		return err
	}
	// The scaffold left its next steps to the import. An import
	// that found no tool config prints none, so print them here:
	// a successful init always ends with one block.
	if !steps.Printed && outputFor(cmd).Verbosity >= levelDefault {
		im := importer.Importer{Run: &importer.ImportRun{Out: defaultOutput()}}
		im.PrintImportNextSteps(".")
	}
	return nil
}

// validateInitBase refuses a [dir] the scaffold cannot use as written.
// The value goes into `sources:` as given and is joined under the project
// root, so it has to name a folder inside the project. An absolute path,
// or one that climbs out with "..", would point the config at folders
// init did not create. The config file's own name would collide with the
// file init writes.
func validateInitBase(base string) error {
	clean := filepath.ToSlash(filepath.Clean(base))
	first, _, _ := strings.Cut(clean, "/")
	const remedy = "pass a folder inside the project, such as config/ai"
	switch {
	case filepath.IsAbs(base) || filepath.VolumeName(base) != "" || strings.HasPrefix(clean, "/"):
		return fmt.Errorf("[dir] %q is an absolute path: %s", base, remedy)
	case first == "..":
		return fmt.Errorf("[dir] %q is outside the project: %s", base, remedy)
	}
	// The local override counts too: a folder of that name makes the next
	// sync fail when it reads the override.
	for _, name := range []string{config.ConfigFileName, config.LegacyConfigFileName, config.LocalOverrideFileName} {
		if strings.EqualFold(first, name) {
			return fmt.Errorf("[dir] %q uses %s, the name of a config file: %s", base, name, remedy)
		}
	}
	return nil
}

// initDefaultTargets picks the targets init starts from when the user
// names none: the CLIs the project already uses, else the CLIs found on
// PATH, else claude and codex. kind names the tier for the notice. The
// terminal picker pre-ticks this set and the non-terminal path enables
// it, so both start from the same choice.
func initDefaultTargets(root string) (targets []string, kind string) {
	if detected := detectExistingTargets(root); len(detected) > 0 {
		return detected, "detected"
	}
	if installed := installedCLITargets(); len(installed) > 0 {
		return installed, "installed"
	}
	return []string{"claude", "codex"}, "default"
}

// fallbackInitTargets returns the initDefaultTargets choice for an init
// that got no selection: stdin is not a terminal and nothing was piped.
// Never every target: --all is the explicit opt-in for that. One stderr
// line names the choice so a CI log shows what was enabled and how to
// change it. A root AGENTS.md adds a hint to enable codex, which owns
// that file.
func fallbackInitTargets(stderr io.Writer, targets []string, kind string, outputs ...runOutput) []string {
	if selectOutput(outputs).Verbosity < levelDefault {
		return targets // --quiet: errors only
	}
	noun := "targets"
	if len(targets) == 1 {
		noun = "target"
	}
	_, _ = fmt.Fprintf(stderr,
		"no target list piped; enabled %d %s %s: %s (pass --all, or pipe \"claude,codex\")\n",
		len(targets), kind, noun, strings.Join(targets, ", "))
	if !slices.Contains(targets, "codex") && regularFileInside(".", importer.ClaudeAgentsMainFile) {
		_, _ = fmt.Fprintf(stderr, "  hint: %s exists; enable codex so sync manages it (pipe %q)\n",
			importer.ClaudeAgentsMainFile, strings.Join(append(slices.Clone(targets), "codex"), ","))
	}
	return targets
}

// offerExistingImport returns "all" when the user agrees to import the
// tool config the project already has, as init --from all does. Without
// a terminal it never imports: the scaffold summary lists the import
// commands instead, so a CI run does not copy config nobody reviewed.
func offerExistingImport(root string, terminal bool, confirm func(sources []string) (bool, error)) (string, error) {
	if !terminal {
		return "", nil
	}
	sources, _ := importer.DetectImportSources(root)
	if len(sources) == 0 && regularFileInside(root, filepath.Join(root, importer.ClaudeAgentsMainFile)) {
		sources = []string{importer.ClaudeAgentsMainFile}
	}
	if len(sources) == 0 {
		return "", nil
	}
	ok, err := confirm(sources)
	if err != nil || !ok {
		return "", err
	}
	return "all", nil
}

// promptImportExisting asks whether init should import the config it
// found, defaulting to yes.
func promptImportExisting(sources []string) (bool, error) {
	picked := true
	form := huh.NewConfirm().
		Title("Import existing config from " + strings.Join(sources, ", ") + "?").
		Description("Same as agnostic-ai init --from all: copies it into specs under the source folders.").
		Affirmative("Import").
		Negative("Skip").
		Value(&picked)
	if err := form.Run(); err != nil {
		return false, err
	}
	return picked, nil
}

// resolveGitignoreChoice picks the effective gitignore.enabled value
// for a single init invocation, and whether it took the default without
// asking. An explicit --gitignore wins; otherwise a terminal asks, and
// --all or no terminal takes the default (ignore), which init then names,
// since the choice decides what a fresh clone holds.
func resolveGitignoreChoice(cmd *cobra.Command, all, flagValue bool) (enabled, defaulted bool, err error) {
	if cmd.Flags().Changed("gitignore") {
		return flagValue, false, nil
	}
	if all || !stdinIsTerminal(cmd.InOrStdin()) {
		return true, true, nil
	}
	enabled, err = promptGitignoreEnable(cmd.InOrStdin())
	return enabled, false, err
}

func requiresExactPinNote(release string) string {
	return "if CI installs the latest release and runs sync --check on the committed files, pin one release with requires: \"" + release + "\""
}

const gitignoreDefaultNote = "generated files are git-ignored, so each clone needs agnostic-ai sync (pass --gitignore=off to commit them, so a clone works without the tool)"

// ignoredOutputFreshnessNote says how to keep ignored outputs current.
const ignoredOutputFreshnessNote = "to sync after each pull and branch switch: agnostic-ai install-hook --post-checkout"

// ignoredOutputCloudNote says hosted agents read only committed files.
const ignoredOutputCloudNote = "cloud agents read only committed files; to commit their instruction files, see " + gitignoreCommitDocs

// ignoredOutputNotes are the closing notes for ignored outputs: how to
// keep them current, and, with a target that has a hosted agent, that
// the agent reads only what is committed.
func ignoredOutputNotes(targets []string) []string {
	notes := []string{ignoredOutputFreshnessNote}
	if hasCloudInstructionTarget(targets) {
		notes = append(notes, ignoredOutputCloudNote)
	}
	return notes
}
