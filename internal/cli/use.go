package cli

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/spf13/cobra"
	"go.yaml.in/yaml/v3"

	"github.com/chemaclass/agnostic-ai/internal/adapters"
	"github.com/chemaclass/agnostic-ai/internal/adapters/header"
	"github.com/chemaclass/agnostic-ai/internal/companionapp"
	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/errs"
	"github.com/chemaclass/agnostic-ai/internal/gitquery"
	"github.com/chemaclass/agnostic-ai/internal/projectfs"
	"github.com/chemaclass/agnostic-ai/internal/spec"
	"github.com/chemaclass/agnostic-ai/internal/suggest"
	"github.com/chemaclass/agnostic-ai/internal/term"
)

func newUseCmd() *cobra.Command {
	var dryRun bool
	cmd := &cobra.Command{
		Use:   "use <tool>...",
		Short: "Set a project up for an AI tool: add it to targets, import its config, sync.",
		Long: "Adds each named tool to targets in agnostic-ai.yaml, imports that tool's own existing " +
			"config into .agnostic-ai/ first, syncs, and shows what the tool now reads. It does not " +
			"start the tool.\n\n" +
			"When the project has no agnostic-ai.yaml yet, use creates it for the named tools and " +
			"the tools it detects, and imports the instructions, skills, agents, hooks, and MCP " +
			"servers they already have.\n\n" +
			"When an applied pack still owns native entries, use imports the other entries and " +
			"postpones sync. It shows how to remove the applied entries and install the pack before syncing.\n\n" +
			"The sync writes each target's native files from .agnostic-ai/, replacing what they " +
			"held; files under sync.unmanaged are left alone. A new project also gets a managed " +
			".gitignore block. Without a terminal that block ignores the generated files; set " +
			"gitignore.enabled: false in agnostic-ai.yaml to commit them.\n\n" +
			"With --dry-run, use runs in a copy of the project and prints what it would do: the " +
			"change to agnostic-ai.yaml, the import plan, and the sync plan. It writes nothing. " +
			"Tools: " + strings.Join(adapters.Names(), ", ") + ".",
		Example: `  # Switching to Codex this month
  agnostic-ai use codex

  # A team on several tools
  agnostic-ai use claude codex cursor

  # See what use would write, without writing anything
  agnostic-ai use claude --dry-run`,
		Args:      cobra.MinimumNArgs(1),
		ValidArgs: adapters.Names(),
		RunE: func(cmd *cobra.Command, args []string) error {
			if dryRun {
				if err := refuseDryRunFlags(outputFor(cmd)); err != nil {
					return err
				}
			}
			if err := refuseUserSource(".", userHomeSpecsRemedy); err != nil {
				return err
			}
			tools, err := knownTools(args)
			if err != nil {
				return err
			}
			if err := stopOnMissingPacks("."); err != nil {
				return err
			}
			if err := checkImportSourceFolders("."); err != nil {
				return err
			}
			if dryRun {
				if err := checkProjectLockPath("."); err != nil {
					return err
				}
				return previewUse(cmd, tools)
			}
			if err := checkUseConfigLoads("."); err != nil {
				return err
			}
			lock, undoLock, err := acquireUndoableLedgerLock(".", "use")
			if err != nil {
				return err
			}
			defer func() { _ = lock.Close() }()
			appliedPacks, err := liveAppliedPackNames(".")
			if err != nil {
				return errors.Join(err, undoLock())
			}
			_, _, noConfig := config.ResolveConfigPath(".")
			// The targets before this run, none when it starts the project.
			var before []string
			if cfg, err := config.Load("."); err == nil {
				before = cfg.Targets
			}
			added, imported, err := useTools(cmd, tools, importPreviewAccess{})
			if err != nil {
				// A start refused before it wrote the project takes back
				// what the lock wrote, as its dry run writes nothing.
				if _, _, still := config.ResolveConfigPath("."); noConfig != nil && still != nil {
					return errors.Join(err, undoLock())
				}
				return err
			}
			if len(appliedPacks) > 0 {
				outputFor(cmd).Keptf("%s\n", appliedPackSyncDeferred(appliedPacks))
				return nil
			}
			listedBefore := readStateFile(".").Listed
			// Always sync, a no-op when nothing changed, so a run that
			// stopped halfway finishes on the next try.
			if err := runSyncPass(".", nil, syncRunOptions{output: outputFor(cmd), requirements: requirementsFor(cmd), imported: imported}); err != nil {
				return err
			}
			if len(added) == 0 {
				reads := "it reads"
				if len(tools) > 1 {
					reads = "they read"
				}
				outputFor(cmd).Summaryf("%s %s already in use; edit .agnostic-ai/ and run agnostic-ai sync to change what %s\n", outputFor(cmd).Tick(), strings.Join(tools, ", "), reads)
				return nil
			}
			// The sync lists a tool the first time it writes for it, so use
			// lists only the added tools it did not.
			listedNow := readStateFile(".").Listed
			added = slices.DeleteFunc(added, func(t string) bool {
				return slices.Contains(listedNow, t) && !slices.Contains(listedBefore, t)
			})
			if outputFor(cmd).Verbosity < levelDefault {
				// A quiet sync leaves the list for the next sync to show.
				// The user asked this run to stay quiet about the tools
				// it added, so a later run about another tool must not
				// list them. A list left for an earlier target stays.
				return markTargetsListed(before)
			}
			if len(added) == 0 {
				return nil
			}
			out := outputFor(cmd)
			cfg, b, err := loadProjectWithRequirements(".", requirementsFor(cmd), out)
			if err != nil {
				return err
			}
			printToolReads(out.Out, cfg, b, added, out.Notes)
			return nil
		},
	}
	cmd.Flags().BoolVar(&dryRun, "dry-run", false,
		"Print the config change, import plan, and sync plan without writing anything")
	return cmd
}

// checkUseConfigLoads returns the error of loading the config at root,
// before use takes the lock and writes .gitignore. A project with no
// config is not an error: use starts it.
func checkUseConfigLoads(root string) error {
	if _, _, err := config.ResolveConfigPath(root); err != nil {
		if errors.Is(err, os.ErrNotExist) || errs.CodeOf(err) == errs.CodeConfigMissing {
			return nil
		}
		return err
	}
	_, err := config.Load(root)
	return err
}

// knownTools checks each name against the built-in targets, with a
// did-you-mean for a likely typo, or the names use takes.
func knownTools(args []string) ([]string, error) {
	var tools []string
	for _, a := range args {
		if !slices.Contains(adapters.Names(), a) {
			if s := suggest.Name(a, adapters.Names()); s != "" {
				return nil, errs.Coded(errs.CodeSyncTargetUnknown, "unknown tool %q (did you mean %s?)", a, s)
			}
			return nil, errs.Coded(errs.CodeSyncTargetUnknown, "unknown tool %q; use takes one of: %s; see https://agnostic-ai.org/docs/targets/", a, strings.Join(adapters.Names(), ", "))
		}
		if !slices.Contains(tools, a) {
			tools = append(tools, a)
		}
	}
	return tools, nil
}

// useTools sets the project up or extends it so it emits for tools, and
// returns the tools it added and the tools whose own config it imported.
// A new project enables the tools it detects too and imports what they
// already have. An existing one imports each added tool's own config
// before the sync would write over it.
func useTools(cmd *cobra.Command, tools []string, access importPreviewAccess) (added, imported []string, err error) {
	im := importer{files: access.planned}
	path, _, err := config.ResolveConfigPath(".")
	if err != nil {
		if !errors.Is(err, os.ErrNotExist) && errs.CodeOf(err) != errs.CodeConfigMissing {
			return nil, nil, err
		}
		if err := refuseNestedProject("use"); err != nil {
			return nil, nil, err
		}
		imported, err = startProject(cmd, tools, access)
		return tools, imported, err
	}
	if err := readLedgerWithAccess(".", access.planned).refuseNewer(); err != nil {
		return nil, nil, err
	}
	cfg, _, err := config.LoadWithAccess(".", access.planned)
	if err != nil {
		return nil, nil, err
	}
	for _, t := range tools {
		if !slices.Contains(cfg.Targets, t) {
			added = append(added, t)
		}
	}
	// Tools an interrupted run added before importing them count as new.
	pending := readStateFileWithAccess(".", access.planned).PendingImports
	importing := slices.Clone(added)
	for _, t := range pending {
		if slices.Contains(cfg.Targets, t) && !slices.Contains(importing, t) {
			importing = append(importing, t)
		}
	}
	if len(added) > 0 {
		// The local file's targets win over the committed list, so a
		// tool added to the committed list would never sync.
		if sets, err := localSetsTargets(access.planned); err != nil {
			return nil, nil, err
		} else if sets {
			return nil, nil, fmt.Errorf("%s sets targets, which win over %s; add %s there", config.LocalOverrideFileName, filepath.Base(path), strings.Join(added, ", "))
		}
		if err := refuseUnmanagedImport(cfg, added, false, access.planned); err != nil {
			return nil, nil, err
		}
		if err := refuseImportLinksFirst(cfg, append(slices.Clone(cfg.Targets), added...), importing, access.planned); err != nil {
			return nil, nil, err
		}
		if err := setPendingImports(importing, access.planned); err != nil {
			return nil, nil, err
		}
		if err := config.PersistTargetsWithAccess(".", append(slices.Clone(cfg.Targets), added...), access.planned); err != nil {
			return nil, nil, fmt.Errorf("add %s to targets: %w", strings.Join(added, ", "), err)
		}
		if cfg, _, err = config.LoadWithAccess(".", access.planned); err != nil {
			return nil, nil, err
		}
	}
	// Only an added tool's own config is imported, so a rerun never
	// replaces spec edits with native config imported before. Another
	// target's hand-written instructions file would stop the sync, so it
	// is imported too.
	var sources []string
	for _, t := range cfg.Targets {
		if slices.Contains(importing, t) && im.hasOwnConfig(cfg, t) || uncapturedInstructionsWithAccess(cfg, t, access.planned) {
			sources = append(sources, t)
		}
	}
	failed, err := importToolConfig(cfg, sources, access, requirementsFor(cmd), outputFor(cmd))
	failedNew := intersect(failed, importing)
	if err != nil {
		err = leaveOut(cfg, failedNew, err, access.planned)
	}
	// Said only now, so a tool whose import failed and was taken out
	// again is never reported as added. On a failure it names the
	// added tools that stay in targets.
	stays := slices.DeleteFunc(slices.Clone(added), func(t string) bool { return slices.Contains(failedNew, t) })
	if len(stays) > 0 {
		outputFor(cmd).Summaryf("→ added %s to targets in %s\n", strings.Join(stays, ", "), filepath.Base(path))
	}
	if perr := setPendingImports(stillConfiguredWithAccess(failedNew, access.planned), access.planned); perr != nil {
		return nil, nil, errors.Join(err, perr)
	}
	if err != nil {
		return nil, nil, err
	}
	return added, sources, nil
}

// refuseImportLinksFirst runs the link check import runs, before use
// changes the project, when the run imports one of targets, picked as
// useTools picks them. A run that imports nothing reads no tool file.
func refuseImportLinksFirst(cfg *config.Config, targets, importing []string, files projectfs.Access) error {
	im := importer{files: files}
	if !slices.ContainsFunc(targets, func(t string) bool {
		return slices.Contains(importSourceNames, t) && (slices.Contains(importing, t) && im.hasOwnConfig(cfg, t) || uncapturedInstructionsWithAccess(cfg, t, files))
	}) {
		return nil
	}
	return checkImportNativeLinksWithAccess(".", cfg, files)
}

// uncapturedInstructions reports whether target's instructions file holds
// hand-written text AGNOSTIC_AI.md does not have, which sync stops on. An
// unmanaged file stays its tool's own, so it is never imported.
func uncapturedInstructions(cfg *config.Config, target string) bool {
	return uncapturedInstructionsWithAccess(cfg, target, projectfs.Access{})
}

func uncapturedInstructionsWithAccess(cfg *config.Config, target string, files projectfs.Access) bool {
	path := adapters.EntryPointPath(cfg, target)
	if path == "" || cfg.IsUnmanaged(path) {
		return false
	}
	captured := ""
	sess := newProjectSessionWithAccess(files, adapters.DiscardNotes)
	if data, err := sess.ReadInstructionsFile(".", adapters.AgnosticEntryPointPath); err == nil {
		captured = header.Strip(string(data))
	}
	held, err := heldInstructionsWithSession(sess, captured)
	if err != nil {
		return false
	}
	// A preview copy holds a link into .git as a link to nothing, so the
	// project's file answers.
	if original, ok := files.PreviewOriginal(path); ok {
		path = original
	}
	uncaptured, err := handWrittenUncapturedWithAccess(path, held, files)
	return err == nil && uncaptured
}

// refuseUnmanagedImport stops `use` from adding a tool whose own config
// exists while its instructions file is in sync.unmanaged: the importer
// would copy that file to every tool, and skipping the import would let
// the sync write over the tool's other files.
// A new project has no config for `import` to run against yet, so its
// remedy starts with `init`.
func refuseUnmanagedImport(cfg *config.Config, added []string, newProject bool, files projectfs.Access) error {
	detected := detectExistingTargetsWithAccess(".", files)
	first := ""
	if newProject {
		first = "run agnostic-ai init, then "
	}
	for _, t := range added {
		path := adapters.EntryPointPath(cfg, t)
		if path != "" && cfg.IsUnmanaged(path) && slices.Contains(detected, t) {
			return fmt.Errorf("%s is in sync.unmanaged, so use cannot import %s without copying it to every tool; "+
				"%sagnostic-ai import %s, remove what only %s should read from .agnostic-ai/AGNOSTIC_AI.md, and add %s to targets",
				path, t, first, t, t, t)
		}
	}
	return nil
}

// localSetsTargets reports whether agnostic-ai.local.yaml sets targets.
func localSetsTargets(files projectfs.Access) (bool, error) {
	// The loader's read, on the loader's terms, so a pipe is refused in
	// its words, not waited on.
	if !config.PersonalConfigPresentWithAccess(config.LocalOverrideFileName, files) {
		return false, nil
	}
	data, err := config.ReadConfigFileWithAccess(".", config.LocalOverrideFileName, files)
	if err != nil {
		return false, fmt.Errorf("load config: %w", err)
	}
	// A file that is not YAML is refused here, in the loader's words,
	// before use writes the project. Any other shape is the loader's to
	// refuse.
	var doc any
	if err := yaml.Unmarshal(data, &doc); err != nil {
		return false, fmt.Errorf("load config: %w", errs.Coded(errs.CodeConfigDecode, "parse %s: %w", config.LocalOverrideFileName, errs.YAMLLine(err, data)))
	}
	// Key presence, not value: `targets: null` still replaces the list.
	local, _ := doc.(map[string]any)
	_, ok := local["targets"]
	return ok, nil
}

// refuseNestedProject stops a command from starting a second project
// inside one an enclosing directory already holds.
func refuseNestedProject(command string) error {
	cwd, err := os.Getwd()
	if err != nil {
		return err
	}
	if dir, ok := enclosingProject(cwd); ok {
		return errors.New(insideProjectHint(dir, command))
	}
	return nil
}

// insideProjectHint names the project that encloses the working
// directory and the command to run there; an empty command means the
// one that failed.
func insideProjectHint(dir, command string) string {
	run := "the command"
	if command != "" {
		run = "agnostic-ai " + command
	}
	return fmt.Sprintf("this directory is inside the agnostic-ai project at %s; run %s from there", dir, run)
}

// enclosingProject returns the nearest directory above dir that holds an
// agnostic-ai config, other than the user source, up to the Git root, or
// up to the filesystem root outside Git.
func enclosingProject(dir string) (string, bool) {
	if abs, err := filepath.Abs(dir); err == nil {
		dir = abs
	}
	if resolved, err := filepath.EvalSymlinks(dir); err == nil {
		dir = resolved
	}
	top := ""
	// A git hook or rebase --exec sets GIT_DIR and GIT_WORK_TREE; the walk
	// needs the repository around dir, not the one they name.
	cmd := exec.Command("git", gitquery.Args("-C", dir, "rev-parse", "--show-toplevel")...)
	cmd.Env = gitquery.IsolatedEnv(os.Environ())
	if out, err := cmd.Output(); err == nil {
		top, _ = filepath.EvalSymlinks(strings.TrimSpace(string(out)))
	}
	var home os.FileInfo
	if source, err := userSourceRoot(); err == nil {
		home, _ = os.Stat(source)
	}
	for dir != top && filepath.Dir(dir) != dir {
		dir = filepath.Dir(dir)
		if _, _, err := config.ResolveConfigPath(dir); err != nil {
			continue
		}
		// The user source holds a config too, but it is no project.
		if info, err := os.Stat(dir); err == nil && home != nil && os.SameFile(info, home) {
			continue
		}
		return dir, true
	}
	return "", false
}

// startProject writes agnostic-ai.yaml for the detected tools plus
// tools, then imports everything the project already has. It returns
// the tools it imported.
func startProject(cmd *cobra.Command, tools []string, access importPreviewAccess) (imported []string, err error) {
	im := importer{files: access.planned}
	if sets, err := localSetsTargets(access.planned); err != nil {
		return nil, err
	} else if sets {
		return nil, fmt.Errorf("%s sets targets, which win over %s; add %s there", config.LocalOverrideFileName, config.ConfigFileName, strings.Join(tools, ", "))
	}
	// A start that leaves no config takes back the state file it made, so
	// a later init and first sync see a project with no ledger.
	if _, serr := os.Stat(stateFilePath(".")); errors.Is(serr, os.ErrNotExist) {
		defer func() {
			if _, cerr := os.Stat(config.ConfigFileName); err != nil && errors.Is(cerr, os.ErrNotExist) {
				_ = access.planned.Writer.Remove(stateFilePath("."))
			}
		}()
	}
	detected := detectExistingTargetsWithAccess(".", access.planned)
	targets := slices.Clone(detected)
	for _, t := range tools {
		if !slices.Contains(targets, t) {
			targets = append(targets, t)
		}
	}
	gitignoreOn, err := useGitignorePrompt(cmd.InOrStdin())
	if err != nil {
		return nil, err
	}
	if err := refuseImportLinksFirst(&config.Config{Targets: targets}, targets, targets, access.planned); err != nil {
		return nil, err
	}
	opts := scaffoldOptions{
		Files:            access.planned,
		Root:             ".",
		Base:             defaultBaseDir,
		Targets:          targets,
		GitignoreEnabled: gitignoreOn,
		Version:          cmd.Root().Version,
	}
	// The load after the scaffold, run first, so a personal config it
	// refuses stops use before it writes the project.
	planned := renderConfig(opts.Base, opts.Targets, opts.GitignoreEnabled, opts.Version, opts.MemoryEnabled)
	plannedCfg, err := config.LoadPlannedWithAccess(".", []byte(planned), access.planned)
	if err != nil {
		return nil, fmt.Errorf("load config: %w", err)
	}
	// agnostic-ai.local.yaml can list an instructions file as unmanaged
	// before the project exists.
	if err := refuseUnmanagedImport(plannedCfg, targets, true, access.planned); err != nil {
		return nil, err
	}
	if err := setPendingImports(targets, access.planned); err != nil {
		return nil, err
	}
	if err := scaffoldSilently(opts); err != nil {
		return nil, err
	}
	outputFor(cmd).Summaryf("→ created %s with targets: %s\n", config.ConfigFileName, strings.Join(targets, ", "))
	if !stdinIsTerminal(cmd.InOrStdin()) {
		outputFor(cmd).Summaryf("  generated files are git-ignored, so each clone needs agnostic-ai sync (set gitignore.enabled: false in %s to commit them)\n", config.ConfigFileName)
	}
	cfg, _, err := config.LoadWithAccess(".", access.planned)
	if err != nil {
		return nil, fmt.Errorf("load config: %w", err)
	}
	if release, stable := companionapp.StableReleaseVersion(cmd.Root().Version); stable && !gitignoreOn && outputFor(cmd).Verbosity >= levelDefault {
		_, _ = fmt.Fprintln(cmd.ErrOrStderr(), requiresExactPinNote(release))
	}
	var sources []string
	for _, t := range targets {
		if im.hasOwnConfig(cfg, t) {
			sources = append(sources, t)
		}
	}
	failed, err := importToolConfig(cfg, sources, access, requirementsFor(cmd), outputFor(cmd))
	if err != nil {
		err = leaveOut(cfg, failed, err, access.planned)
	}
	if perr := setPendingImports(stillConfiguredWithAccess(failed, access.planned), access.planned); perr != nil {
		return nil, errors.Join(err, perr)
	}
	if err != nil {
		return nil, err
	}
	return sources, nil
}

// leaveOut takes the tools whose import failed back out of targets, so a
// retry of `use` for them imports again, while the tools that imported
// stay and are not imported over later spec edits. With no target left,
// it removes the config, so a retry starts the project again. What it
// undid is the last line of the error, on its own.
func leaveOut(cfg *config.Config, failed []string, err error, files projectfs.Access) error {
	if len(failed) == 0 {
		return err
	}
	kept := slices.DeleteFunc(slices.Clone(cfg.Targets), func(t string) bool {
		return slices.Contains(failed, t)
	})
	if len(kept) == 0 {
		if rerr := files.Writer.Remove(config.ConfigFileName); rerr != nil {
			return errors.Join(err, rerr)
		}
		return &useRollbackNote{err: err, note: fmt.Sprintf("removed %s; fix this and run agnostic-ai use again", config.ConfigFileName)}
	}
	if rerr := config.PersistTargetsWithAccess(".", kept, files); rerr != nil {
		return errors.Join(err, rerr)
	}
	names := strings.Join(failed, " ")
	return &useRollbackNote{err: err, note: fmt.Sprintf("left %s out of targets; fix this and run agnostic-ai use %s", strings.Join(failed, ", "), names)}
}

// useRollbackNote is the error of a failed run with the line that says
// what the run undid. A dry run, which undid nothing, drops the line.
type useRollbackNote struct {
	err  error
	note string
}

func (e *useRollbackNote) Error() string { return e.err.Error() + "\n" + e.note }

func (e *useRollbackNote) Unwrap() error { return e.err }

func intersect(a, b []string) []string {
	var out []string
	for _, x := range a {
		if slices.Contains(b, x) {
			out = append(out, x)
		}
	}
	return out
}

// hasOwnConfig reports whether the project already holds config for
// target that sync would otherwise write over: a marker init detects, or
// its instructions file written by hand. A tool whose instructions file
// is in sync.unmanaged has none.
func hasOwnConfig(cfg *config.Config, target string) bool {
	return importer{}.hasOwnConfig(cfg, target)
}

func (im importer) hasOwnConfig(cfg *config.Config, target string) bool {
	path := adapters.EntryPointPath(cfg, target)
	// The importer reads the instructions file even when unmanaged, so a
	// tool whose file stays its own is not imported at all.
	if path != "" && cfg.IsUnmanaged(path) {
		return false
	}
	if slices.Contains(detectExistingTargetsWithAccess(".", im.files), target) {
		return true
	}
	if path == "" {
		return false
	}
	data, err := im.readBounded(path)
	if _, big := errors.AsType[*projectfs.FileTooLargeError](err); big {
		return true
	}
	return err == nil && strings.TrimSpace(string(data)) != "" && !header.Has(string(data))
}

// importToolConfig imports each tool that has an importer, one at a
// time, and returns the ones that failed. A tool without one, such as
// jules, reads the root AGENTS.md, which is folded in for every run.
func importToolConfig(cfg *config.Config, tools []string, access importPreviewAccess, requirements requirementOptions, outputs ...runOutput) (failed []string, err error) {
	var sources []string
	for _, t := range tools {
		if slices.Contains(importSourceNames, t) {
			sources = append(sources, t)
		}
	}
	// A hand-written root AGENTS.md no source above reads, such as a
	// Codex setup with no .codex/ folder, is folded in as `import all`
	// does; text already held is left alone, and an unmanaged one stays
	// its tool's own.
	defer func() {
		if err == nil && !cfg.IsUnmanaged(claudeAgentsMainFile) {
			_, err = foldRootAgentsMainFile(".", access.planned)
		}
	}()
	if len(sources) == 0 {
		return nil, nil
	}
	importNextStepsOff = true
	defer func() { importNextStepsOff = false }()
	setImportRunSources(sources)
	defer setImportRunSources(nil)
	run := func(failed *[]string) error {
		return withImportTree(".", func() error {
			return withImportViewGuardAccess(".", access, func() error {
				return withLocalImportGuardAccess(".", cfg, access.planned, func() error {
					// As importEach does, a refused link stops the run
					// before any source writes.
					if err := checkImportNativeLinksWithAccess(".", cfg, access.planned); err != nil {
						return err
					}
					var failures []error
					// Like import, a run of several sources settles the
					// entry point warnings once every source has run.
					if len(sources) > 1 {
						defer holdEntryPointWarnings(".", access.planned)()
					}
					for _, s := range sources {
						if len(sources) > 1 {
							_, _ = fmt.Fprintf(os.Stdout, "→ importing from %s\n", s)
						}
						if err := runImportWithAccess(".", s, cfg, access.planned); err != nil {
							_, _ = fmt.Fprintf(os.Stderr, "! %s: %v\n", s, previewPathsInError(err))
							*failed = append(*failed, s)
							failures = append(failures, err)
						}
					}
					if len(*failed) > 0 {
						return importFailedError(*failed, failures)
					}
					return nil
				})
			})
		})
	}
	err = runGuardedImportWithAccess(false, importOverwriteRemedy, func() error { return run(&failed) }, requirements, access.planned, outputs...)
	if errs.CodeOf(err) == errs.CodeImportWouldReplace {
		return sources, err
	}
	if err != nil && len(failed) == 0 {
		failed = sources
	}
	return failed, err
}

// printToolReads shows what each tool now reads from .agnostic-ai/: its
// instructions file, then each kind of spec it got, with where it lives.
// A spec the last sync pass left out for a tool is not listed for it.
// The location column is as wide as the longest location of any tool,
// so every name starts in one column, and a kind's only file in a tool
// folder is shown as that folder. A tool with nothing to list gets no
// heading.
func printToolReads(w io.Writer, cfg *config.Config, b spec.Bundle, tools []string, notes *adapters.Notes) {
	type block struct {
		tool, instructions string
		rows               [][3]string
	}
	var blocks []block
	width := toolReadsLocationWidth
	for _, t := range tools {
		mine := adapters.FlatCommandNames(b.For(t), t)
		if adapters.WritesCommandsAsSkills(cfg, t) {
			commands := slices.DeleteFunc(slices.Clone(mine.Commands), func(e spec.Entry) bool {
				return notes.OmittedEntry(t, spec.KindCommand, e.Name)
			})
			mine.Skills = append(slices.Clone(mine.Skills), commands...)
			mine.Commands = nil
		}
		blk := block{tool: t, instructions: adapters.EntryPointPath(cfg, t)}
		// Where the tool keeps each kind, when its adapter says so.
		where := map[string]string{}
		split := map[string]bool{}
		for _, a := range adapters.NativeArtifactsFor(t, cfg) {
			if _, seen := where[strings.ToLower(a.Label)]; !seen {
				where[strings.ToLower(a.Label)] = a.Location
				split[strings.ToLower(a.Label)] = a.SplitAcrossEntryPoint
			}
		}
		// A kind the adapter does not declare is skipped with a warning,
		// so the tool does not read it. A plugin adapter declares none and
		// gets the whole bundle.
		var supports []spec.Kind
		if a, err := adapters.Resolve(t); err == nil {
			supports = a.Capabilities()
		}
		for _, kind := range []string{"Rules", "Skills", "Agents", "Commands", "Hooks", "MCP servers"} {
			entries := slices.DeleteFunc(slices.Clone(entriesFor(mine, kind)), func(e spec.Entry) bool {
				return notes.OmittedEntry(t, kindOf(kind), e.Name) || e.Kind == spec.KindHook && !hookReaches(e, t)
			})
			if len(entries) == 0 || supports != nil && !slices.Contains(supports, kindOf(kind)) {
				continue
			}
			location := where[strings.ToLower(kind)]
			if location == "" || split[strings.ToLower(kind)] {
				if landed := landingLocation(cfg, b, t, entries, true); landed != "" {
					location = landed
				}
			}
			location = term.Printable(location)
			width = max(width, utf8.RuneCountInString(location))
			blk.rows = append(blk.rows, [3]string{fmt.Sprintf("%d %s", len(entries), countLabel(kind, len(entries))), location, entryNames(entries)})
		}
		if blk.instructions != "" || len(blk.rows) > 0 {
			blocks = append(blocks, blk)
		}
	}
	for _, blk := range blocks {
		_, _ = fmt.Fprintf(w, "%s %s now reads, from .agnostic-ai/:\n", term.Tick(w), blk.tool)
		if blk.instructions != "" {
			_, _ = fmt.Fprintf(w, "    %-16s %s\n", "instructions", blk.instructions)
		}
		for _, row := range blk.rows {
			_, _ = fmt.Fprintf(w, "    %-16s %-*s %s\n", row[0], width, row[1], row[2])
		}
	}
	_, _ = fmt.Fprintln(w, "  edit .agnostic-ai/ and run agnostic-ai sync to change what every tool reads")
}

// hookReaches reports whether a hook lands in target's file: it needs a
// handler and an event, portable or as target sees it.
func hookReaches(e spec.Entry, target string) bool {
	if !hookRunnable(e) {
		return false
	}
	if spec.IsPortableHook(e.Meta) {
		return true
	}
	event, _ := adapters.ResolveMeta(e.Meta, target)["event"].(string)
	return event != ""
}

// countLabel lowercases a native artifact label for a count, keeping an
// acronym such as MCP, and drops the plural for one.
func countLabel(label string, n int) string {
	if !strings.HasPrefix(label, "MCP") {
		label = strings.ToLower(label)
	}
	if n == 1 {
		label = strings.TrimSuffix(label, "s")
	}
	return label
}

// kindOf returns the spec kind a native artifact label lists.
func kindOf(label string) spec.Kind {
	switch strings.ToLower(label) {
	case "skills":
		return spec.KindSkill
	case "agents":
		return spec.KindAgent
	case "rules":
		return spec.KindRule
	case "commands":
		return spec.KindCommand
	case "hooks":
		return spec.KindHook
	case "mcp servers":
		return spec.KindMCP
	}
	return ""
}

// entriesFor returns the specs a native artifact label lists.
func entriesFor(b spec.Bundle, label string) []spec.Entry {
	switch strings.ToLower(label) {
	case "skills":
		return b.Skills
	case "agents":
		return b.Agents
	case "rules":
		return b.Rules
	case "commands":
		return b.Commands
	case "hooks":
		return b.Hooks
	case "mcp servers":
		return b.MCPs
	}
	return nil
}

func entryNames(entries []spec.Entry) string {
	const shown = 3
	names := make([]string, 0, shown)
	for i, e := range entries {
		if i == shown {
			return strings.Join(names, ", ") + fmt.Sprintf(", +%d", len(entries)-shown)
		}
		names = append(names, term.Printable(e.Name))
	}
	return strings.Join(names, ", ")
}

// stopOnPendingImports stops a sync while `use` has tools in targets
// whose own config it has not imported yet. A pending tool no longer in
// targets has nothing for the sync to write over.
func stopOnPendingImports(state syncStateFile, cfg *config.Config) error {
	var pending []string
	for _, t := range state.PendingImports {
		if slices.Contains(cfg.Targets, t) {
			pending = append(pending, t)
		}
	}
	if len(pending) > 0 {
		return fmt.Errorf("agnostic-ai use stopped before importing the config of %s; run agnostic-ai use %s before syncing",
			strings.Join(pending, ", "), strings.Join(pending, " "))
	}
	return nil
}

// stillConfigured returns the failed tools a rollback did not take out
// of targets, which stay pending so sync keeps off their native files.
// With the config gone, none are.
func stillConfigured(failed []string) []string {
	return stillConfiguredWithAccess(failed, projectfs.Access{})
}

func stillConfiguredWithAccess(failed []string, files projectfs.Access) []string {
	if len(failed) == 0 {
		return nil
	}
	cfg, _, err := config.LoadWithAccess(".", files)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) || errs.CodeOf(err) == errs.CodeConfigMissing {
			return nil
		}
		return failed
	}
	return intersect(failed, cfg.Targets)
}

// markTargetsListed records each target that is not in before, so one
// this run added, as one whose "now reads" list was shown, in the state
// file, which keeps every other field.
func markTargetsListed(before []string) error {
	cfg, err := config.Load(".")
	if err != nil {
		return err
	}
	state, err := readStateFileStrict(".")
	if err != nil {
		return err
	}
	unlisted := slices.DeleteFunc(unlistedTargets(state, cfg.Targets), func(t string) bool {
		return slices.Contains(before, t)
	})
	if len(unlisted) == 0 {
		return nil
	}
	state.Listed = append(slices.Clone(state.Listed), unlisted...)
	return replaceStateFile(".", state)
}

// setPendingImports records the tools whose import has not finished in
// the state file, which keeps every other field.
func setPendingImports(tools []string, access projectfs.Access) error {
	// Writing over a ledger that does not parse would lose it, and the
	// marker this writes is what keeps a sync off unimported config.
	state, err := readStateFileStrictWithAccess(".", access)
	if newer := new(newerLedgerError); errors.As(err, &newer) {
		return err
	}
	if err != nil {
		return fmt.Errorf("%w; fix or delete it, then run agnostic-ai use again", err)
	}
	if slices.Equal(state.PendingImports, tools) {
		return nil
	}
	state.PendingImports = tools
	return replaceStateFileWithAccess(".", state, access)
}

// replaceStateFile writes state as the state file under root whole.
func replaceStateFile(root string, state syncStateFile) error {
	return replaceStateFileWithAccess(root, state, projectfs.Access{})
}

func replaceStateFileWithAccess(root string, state syncStateFile, access projectfs.Access) error {
	p := stateFilePath(root)
	if err := access.CheckBookkeepingPath(root, p); err != nil {
		return err
	}
	if err := adapters.RefuseWriteOutsideCopyWithWriter(p, access.Writer); err != nil {
		return err
	}
	if err := access.Writer.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return fmt.Errorf("%s: %w", filepath.Dir(p), err)
	}
	data, err := json.Marshal(state)
	if err != nil {
		return fmt.Errorf("marshal %s: %w", p, err)
	}
	// A rename replaces the file whole, so a stop mid-write never leaves
	// a state that reads as nothing pending.
	if err := access.Writer.Replace(p, data, 0o644); err != nil {
		return fmt.Errorf("replace %w", err)
	}
	return nil
}
