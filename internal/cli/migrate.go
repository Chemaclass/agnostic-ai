package cli

import (
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"

	"github.com/spf13/cobra"

	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/errs"
	"github.com/chemaclass/agnostic-ai/internal/filealias"
	"github.com/chemaclass/agnostic-ai/internal/preview"
	"github.com/chemaclass/agnostic-ai/internal/spec"
	"github.com/chemaclass/agnostic-ai/internal/term"
	"github.com/chemaclass/agnostic-ai/internal/textedit"
)

// specMigration rewrites one old spec form into its replacement without
// changing what sync writes for the targets a spec already reaches. Plan
// reads the scope and returns the edits plus a reason for each entry it
// leaves alone; it never writes.
type specMigration struct {
	ID      string
	Group   string
	Release string
	Summary string
	// ProjectOnly marks an old form the user source never had, such as
	// the legacy config file name.
	ProjectOnly bool
	Plan        func(s migrationScope) ([]migrationChange, []migrationSkip, error)
	// Note, when set, returns a line printed once after the migration's
	// rewrites, such as what the new form does not cover yet.
	Note func(s migrationScope) string
}

// migrationScope is the spec tree a migration reads and writes: the
// project at root, or the user source at root that sync --scope user reads.
type migrationScope struct {
	output       runOutput
	requirements requirementOptions
	root         string
	userLevel    bool
	// project, when set, holds the project at root once loaded, so the
	// migrations of one plan read it once instead of each loading it.
	project *loadedProject
}

// loadedProject is a project loaded once, plus each of its layers loaded
// on its own once. Its methods are safe for concurrent use: doctor plans
// migrations while lint reads the same project.
type loadedProject struct {
	once   sync.Once
	cfg    *config.Config
	bundle spec.Bundle
	err    error

	mu     sync.Mutex
	layers map[string]spec.Bundle
}

// projectMigrationScope is the project at root, loaded on first use.
func projectMigrationScopeWithRequirements(root string, requirements requirementOptions, outputs ...runOutput) migrationScope {
	return migrationScope{root: root, project: &loadedProject{}, output: selectOutput(outputs), requirements: requirements}
}

// loadedMigrationScope is the project at root, already loaded as cfg and b.
func loadedMigrationScope(root string, cfg *config.Config, b spec.Bundle) migrationScope {
	p := &loadedProject{cfg: cfg, bundle: b}
	p.once.Do(func() {})
	return migrationScope{root: root, project: p}
}

// loadProject loads the project at root, once per scope when it holds
// one.
func (s migrationScope) loadProject() (*config.Config, spec.Bundle, error) {
	p := s.project
	if p == nil {
		return loadProjectWithRequirements(s.root, s.requirements, s.output.OrDefault(defaultOutput))
	}
	p.once.Do(func() {
		p.cfg, p.bundle, p.err = loadProjectWithRequirements(s.root, s.requirements, s.output.OrDefault(defaultOutput))
	})
	return p.cfg, p.bundle, p.err
}

// loadLayer loads one layer on its own, once per scope when it holds a
// project.
func (s migrationScope) loadLayer(layer spec.Layer) (spec.Bundle, error) {
	p := s.project
	if p == nil {
		return spec.LoadLayered([]spec.Layer{layer})
	}
	key := layer.Name + "\x00" + layer.Root
	p.mu.Lock()
	defer p.mu.Unlock()
	if b, ok := p.layers[key]; ok {
		return b, nil
	}
	b, err := spec.LoadLayered([]spec.Layer{layer})
	if err != nil {
		return b, err
	}
	if p.layers == nil {
		p.layers = map[string]spec.Bundle{}
	}
	p.layers[key] = b
	return b, nil
}

// migrationChange is one file edit: new content for Path, written to
// NewPath when the migration also renames the file. Remove deletes Path
// instead, once NewPath, the file that stays, still holds the same bytes,
// such as after an interrupted rename. realPath is the file Path resolved
// to when the registry checked it, so a symlink retargeted since then
// fails instead of writing somewhere unchecked.
type migrationChange struct {
	Path     string
	NewPath  string
	Before   string
	After    string
	Remove   bool
	realPath string
	// removedLiterals names each credential the rewrite takes out of the
	// file with no copy kept, as `<field> <key>`, never by value. It is
	// recorded with the rewrite, so the report and the write share one
	// read of the file.
	removedLiterals []string
}

// migrationSkip is an entry a migration leaves as written. Actionable
// marks one the user should change by hand; the rest are fine as they
// are, so doctor does not ask about them. Pack names the pack that holds
// the file, which --list tells the user to update.
type migrationSkip struct {
	Path       string
	Reason     string
	Actionable bool
	Pack       string
}

// packSkip is a skip for a file in a pack, which migrate never rewrites.
func packSkip(path, pack string) migrationSkip {
	return migrationSkip{Path: path, Pack: pack, Reason: "is in pack " + pack + ", which migrate never rewrites; update the pack once its author migrates it"}
}

// specMigrations is the registry, in release order. Each entry is
// idempotent: it plans nothing once its old form is gone.
var specMigrations = []specMigration{configFileNameMigration, hooksPortableEventsMigration, secretsMCPLiteralsMigration, capabilitiesAgentToolsMigration, capabilitiesSettingsPermissionsMigration, capabilitiesSkillToolsMigration, mcpsCodexEnvironmentIDMigration}

// pendingMigration is a migration that applies here, or whose plan
// failed with planErr.
type pendingMigration struct {
	specMigration
	changes []migrationChange
	skips   []migrationSkip
	planErr error
	note    string
	// wrote holds the Path of each change applyMigrations has written.
	wrote map[string]bool
}

// warningLine says which credentials leave their files with no copy
// kept: for a dry run every planned one, else those in the files the run
// wrote, which are fewer than planned when a write failed. The user
// needs the line to judge the run, so -q prints it too.
func (p pendingMigration) warningLine(dryRun bool) string {
	var names []string
	for _, c := range p.changes {
		if !dryRun && !p.wrote[c.Path] {
			continue
		}
		for _, what := range c.removedLiterals {
			names = append(names, what+" in "+term.Printable(filepath.ToSlash(c.Path)))
		}
	}
	switch {
	case len(names) == 0:
		return ""
	case dryRun:
		return "applying this removes the literal value of " + preview.AndList(names) + " and keeps no copy; save each value first"
	}
	return "removed the literal value of " + preview.AndList(names) + " and kept no copy; if you did not save it, recover it from version control or issue a new one"
}

// printWrittenWarnings prints, after a run that failed part way, the
// warning for the files it wrote before the failure. A second run could
// not: it finds those files already rewritten.
func printWrittenWarnings(out io.Writer, pending []pendingMigration) {
	for _, p := range pending {
		if warning := p.warningLine(false); warning != "" {
			_, _ = fmt.Fprintf(out, "%s: note: %s\n", p.ID, warning)
		}
	}
}

// needsUser reports whether the migration rewrites something or asks the
// user to change something by hand.
func (p pendingMigration) needsUser() bool {
	return p.planErr == nil && (len(p.changes) > 0 || slices.ContainsFunc(p.skips, func(s migrationSkip) bool { return s.Actionable }))
}

func newMigrateCmd() *cobra.Command {
	var dryRun, list, userLevel bool
	var only []string
	cmd := &cobra.Command{
		Use:   "migrate",
		Short: "Rewrite old spec forms into their current replacements.",
		Long: "migrate applies every pending spec migration: a rewrite of an old spec\n" +
			"form, such as a renamed field or file, into its replacement. A migration\n" +
			"never changes what sync writes for the targets a spec already reaches,\n" +
			"so `sync --check` stays clean after it, except where a literal MCP\n" +
			"credential becomes a ${NAME} reference. Old forms keep working, so\n" +
			"running it is never required to sync.",
		Example: `  # Show which migrations apply to this project
  agnostic-ai migrate --list

  # Preview the rewrites
  agnostic-ai migrate --dry-run

  # Apply every pending migration, or one group
  agnostic-ai migrate
  agnostic-ai migrate --only config

  # Rewrite the user specs sync --scope user reads
  agnostic-ai migrate --scope user`,
		// A group or migration name given as an argument used to be
		// ignored, so every pending migration ran.
		Args: func(cmd *cobra.Command, args []string) error {
			if len(args) > 0 {
				for _, m := range specMigrations {
					if args[0] == m.Group || args[0] == m.ID {
						return fmt.Errorf("unknown command %q for %q; did you mean --only %s?", args[0], cmd.CommandPath(), m.Group)
					}
				}
			}
			return cobra.NoArgs(cmd, args)
		},
		// Flag checks run in PreRunE, before the guided upgrade can ask
		// anything in RunE.
		PreRunE: func(cmd *cobra.Command, _ []string) error {
			if list && dryRun {
				return errs.Coded(errs.CodeFlagConflict, "--list cannot be combined with --dry-run")
			}
			_, err := selectMigrations(cmd.Flags().Changed("only"), only)
			return err
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			scope, err := resolveMigrationScopeWithRequirements(userLevel, requirementsFor(cmd), outputFor(cmd))
			if err != nil {
				return err
			}
			selected, err := selectMigrations(cmd.Flags().Changed("only"), only)
			if err != nil {
				return err
			}
			if userLevel {
				selected = slices.DeleteFunc(slices.Clone(selected), func(m specMigration) bool { return m.ProjectOnly })
			}
			pending := planMigrations(scope, selected)
			out := cmd.OutOrStdout()
			if list {
				printMigrationList(out, selected, pending)
				return nil
			}
			quiet := outputFor(cmd).Verbosity < levelDefault
			if len(pending) == 0 {
				if !quiet {
					_, _ = fmt.Fprintln(out, "no migrations apply")
				}
				return nil
			}
			if !userLevel {
				if err := checkSpecFolderForLock("."); err != nil {
					return err
				}
			}
			var flags string
			if userLevel {
				flags = " --scope user"
			}
			if dryRun {
				if !userLevel {
					if err := checkProjectLockPath("."); err != nil {
						return err
					}
				}
				printMigrationPlan(out, pending, true, quiet)
				if cmd.Flags().Changed("only") {
					flags += " --only " + strings.Join(only, ",")
				}
				if line := migrationClosingLine(pending, true, flags); line != "" && !quiet {
					_, _ = fmt.Fprintln(out, line)
				}
				return planFailures(pending)
			}
			if !userLevel {
				lock, err := acquireProjectLock(".", "migrate")
				if err != nil {
					return err
				}
				defer func() { _ = lock.Close() }()
			}
			if err := applyMigrations(scope, pending); err != nil {
				printWrittenWarnings(out, pending)
				return err
			}
			printMigrationPlan(out, pending, false, quiet)
			if line := migrationClosingLine(pending, false, flags); line != "" && !quiet {
				_, _ = fmt.Fprintln(out, line)
			}
			return planFailures(pending)
		},
	}
	cmd.Flags().BoolVar(&dryRun, "dry-run", false, "Print the rewrites without writing them.")
	cmd.Flags().BoolVar(&list, "list", false, "List every migration and whether it applies here.")
	cmd.Flags().StringSliceVar(&only, "only", nil, "Run only these migration groups (comma-separated).")
	addScopeFlag(cmd, &userLevel, "Rewrite the user specs in $AGNOSTIC_AI_HOME (default ~/.agnostic-ai) and its local/ layer, checked against the targets sync --scope user writes.")
	return cmd
}

// resolveMigrationScope is the user source with --scope user, else the
// project in the working directory.
func resolveMigrationScope(userLevel bool, outputs ...runOutput) (migrationScope, error) {
	return resolveMigrationScopeWithRequirements(userLevel, requirementOptions{}, outputs...)
}

func resolveMigrationScopeWithRequirements(userLevel bool, requirements requirementOptions, outputs ...runOutput) (migrationScope, error) {
	if userLevel {
		source, err := userSourceRoot(os.Getenv)
		if err != nil {
			return migrationScope{}, err
		}
		return migrationScope{root: source, userLevel: true, output: selectOutput(outputs), requirements: requirements}, nil
	}
	if err := refuseUserSource(".", userHomeMigrateRemedy); err != nil {
		return migrationScope{}, err
	}
	if _, _, err := config.ResolveConfigPath("."); err != nil {
		return migrationScope{}, err
	}
	return projectMigrationScopeWithRequirements(".", requirements, outputs...), nil
}

func selectMigrations(set bool, only []string) ([]specMigration, error) {
	if !set {
		return specMigrations, nil
	}
	var groups []string
	for _, m := range specMigrations {
		groups = append(groups, m.Group)
	}
	var out []specMigration
	if len(only) == 0 {
		only = []string{""}
	}
	for _, g := range only {
		if !slices.Contains(groups, g) {
			return nil, errs.Coded(errs.CodeFlagConflict, "--only: no migration group %q; groups: %s", g, strings.Join(slices.Compact(slices.Sorted(slices.Values(groups))), ", "))
		}
	}
	for _, m := range specMigrations {
		if slices.Contains(only, m.Group) {
			out = append(out, m)
		}
	}
	return out, nil
}

// loadSpecs loads the specs the scope syncs and the layers they come
// from: the project with its packs and local/ layer, or the user source
// and its local/ layer.
func (s migrationScope) loadSpecs() (spec.Bundle, []spec.Layer, error) {
	if s.userLevel {
		return s.loadUserSpecs()
	}
	cfg, b, err := s.loadProject()
	if err != nil {
		return spec.Bundle{}, nil, err
	}
	b.MCPs = b.AuthoredMCPs()
	layers, err := resolveLayers(s.root, cfg)
	return withoutBuiltinEntries(b), withoutBuiltinLayers(layers), err
}

// loadUserSpecs loads the user layers as sync --scope user reads them,
// after the home config's requires holds.
func (s migrationScope) loadUserSpecs() (spec.Bundle, []spec.Layer, error) {
	if err := requireUserVersionWithOptions(s.root, nil, s.requirements, s.output.OrDefault(defaultOutput)); err != nil {
		return spec.Bundle{}, nil, err
	}
	names, err := loadUserBuiltins(s.root, nil)
	if err != nil {
		return spec.Bundle{}, nil, err
	}
	layers, err := userLayers(s.root, names)
	if err != nil {
		return spec.Bundle{}, nil, err
	}
	layers = withoutBuiltinLayers(layers)
	b, err := spec.LoadLayered(layers)
	return b, layers, err
}

// planMigrations plans each selected migration. One whose plan fails is
// kept with its error, so the others still run.
func planMigrations(s migrationScope, selected []specMigration) []pendingMigration {
	var pending []pendingMigration
	for _, m := range selected {
		changes, skips, err := m.Plan(s)
		if err != nil {
			// A plan that fails part way may hold the rewrites it built
			// before the failure. A failed plan writes nothing.
			changes, skips = nil, nil
		}
		if err == nil {
			var outside []migrationSkip
			changes, outside = s.keepInSpecRoots(changes)
			skips = append(skips, outside...)
		}
		if err != nil || len(changes)+len(skips) > 0 {
			p := pendingMigration{specMigration: m, changes: changes, skips: skips, planErr: err}
			if err == nil && len(changes) > 0 && m.Note != nil {
				p.note = m.Note(s)
			}
			pending = append(pending, p)
		}
	}
	return pending
}

// keepInSpecRoots moves each change whose file resolves outside the
// scope's spec roots, such as a symlink into a pack, to the skips. The
// registry checks this once, so no migration can write there.
func (s migrationScope) keepInSpecRoots(changes []migrationChange) ([]migrationChange, []migrationSkip) {
	roots, packs := s.specRoots()
	var kept []migrationChange
	var skips []migrationSkip
	for _, c := range changes {
		if skip, outside := s.outsideSpecRoots(c, roots, packs); outside {
			skips = append(skips, skip)
			continue
		}
		if c.NewPath == "" {
			c.realPath, _ = filealias.RealAbs(c.Path)
		}
		kept = append(kept, c)
	}
	return kept, skips
}

// specRoots resolves the directories a migration may write in, and the
// directory of each pack by name. Packs sit inside the project, but
// migrate never rewrites them. A user source kept as a project's source
// dir holds its packs under packs/.
func (s migrationScope) specRoots() ([]string, map[string]string) {
	local := filepath.Join(s.root, defaultProjectUser)
	packDirs := []string{filepath.Join(s.root, packsDir)}
	if s.userLevel {
		local = filepath.Join(s.root, "local")
		packDirs = append(packDirs, filepath.Join(s.root, filepath.Base(packsDir)))
	}
	var roots []string
	for _, dir := range []string{s.root, local} {
		if real, err := filealias.RealAbs(dir); err == nil {
			roots = append(roots, real)
		}
	}
	packs := map[string]string{}
	for _, dir := range packDirs {
		entries, _ := os.ReadDir(dir)
		for _, e := range entries {
			if real, err := filealias.RealAbs(filepath.Join(dir, e.Name())); err == nil {
				packs[e.Name()] = real
			}
		}
	}
	return roots, packs
}

// outsideSpecRoots returns the skip for a change whose file, or the
// directory a rename writes into, resolves into a pack or outside roots.
func (s migrationScope) outsideSpecRoots(c migrationChange, roots []string, packs map[string]string) (migrationSkip, bool) {
	paths := []string{c.Path}
	if c.NewPath != "" && !c.Remove {
		paths = append(paths, filepath.Dir(c.NewPath))
	}
	where := "the project"
	if s.userLevel {
		where = "the user source"
	}
	for _, path := range paths {
		real, err := filealias.RealAbs(path)
		if err != nil {
			return migrationSkip{Path: c.Path, Reason: "cannot resolve its real path: " + err.Error()}, true
		}
		for _, name := range slices.Sorted(maps.Keys(packs)) {
			if filealias.PathWithin(packs[name], real) {
				return packSkip(c.Path, name), true
			}
		}
		if !slices.ContainsFunc(roots, func(root string) bool { return filealias.PathWithin(root, real) }) {
			return migrationSkip{Path: c.Path, Reason: "resolves outside " + where}, true
		}
	}
	return migrationSkip{}, false
}

// planFailures is the command's error when a plan failed, after the
// other migrations ran.
func planFailures(pending []pendingMigration) error {
	var ids []string
	for _, p := range pending {
		if p.planErr != nil {
			ids = append(ids, p.ID)
		}
	}
	if len(ids) == 0 {
		return nil
	}
	return fmt.Errorf("%d %s could not plan: %s", len(ids), migrationWord(len(ids), "migration", "migrations"), strings.Join(ids, ", "))
}

// planErrorText is a plan error on one line, with the values a parse
// error may quote redacted.
func planErrorText(err error) string { return migrationLine(err.Error()) }

// migrationLine is text for one output line, such as a skip reason that
// quotes a parse error, with the values it may quote redacted.
func migrationLine(text string) string {
	lines := redactMigrationLines(strings.Split(text, "\n"))
	for i, line := range lines {
		lines[i] = strings.TrimSpace(line)
	}
	return strings.Join(lines, " ")
}

// printMigrationList prints one line per migration, the state first, in
// aligned columns: state, ID, the group --only takes, release, summary.
func printMigrationList(out io.Writer, selected []specMigration, pending []pendingMigration) {
	applies := map[string]pendingMigration{}
	for _, p := range pending {
		applies[p.ID] = p
	}
	rows := make([][5]string, len(selected))
	var width [4]int
	for i, m := range selected {
		state, summary := "does not apply", m.Summary
		if p, ok := applies[m.ID]; ok {
			_, skips := keptInRewrites(p.changes, p.skips)
			state = fmt.Sprintf("%d to %s, %d skipped", len(p.changes), migrationListVerb(p.changes), len(skips))
			if packs := skippedPacks(p.skips); len(packs) > 0 {
				state += fmt.Sprintf("; update %s %s", migrationWord(len(packs), "pack", "packs"), strings.Join(packs, ", "))
			}
			if p.planErr != nil {
				state, summary = "cannot plan", summary+" ("+planErrorText(p.planErr)+")"
			}
		}
		rows[i] = [5]string{state, m.ID, m.Group, m.Release, summary}
		for col := range width {
			width[col] = max(width[col], len(rows[i][col]))
		}
	}
	for _, r := range rows {
		_, _ = fmt.Fprintf(out, "%-*s  %-*s  %-*s  %-*s  %s\n", width[0], r[0], width[1], r[1], width[2], r[2], width[3], r[3], r[4])
	}
}

// migrationListVerb is rename when every change only renames its file.
func migrationListVerb(changes []migrationChange) string {
	if len(changes) > 0 && !slices.ContainsFunc(changes, func(c migrationChange) bool {
		return c.Remove || c.NewPath == "" || c.Before != c.After
	}) {
		return "rename"
	}
	return "rewrite"
}

func skippedPacks(skips []migrationSkip) []string {
	var packs []string
	for _, s := range skips {
		if s.Pack != "" {
			packs = append(packs, s.Pack)
		}
	}
	return slices.Compact(slices.Sorted(slices.Values(packs)))
}

// printMigrationPlan prints each rewrite and skip; under -q only the skips,
// since they need the user.
func printMigrationPlan(out io.Writer, pending []pendingMigration, dryRun, quiet bool) {
	verb, rename, remove := "rewrote", "renamed", "removed"
	if dryRun {
		verb, rename, remove = "would rewrite", "would rename", "would remove"
	}
	for _, p := range pending {
		if p.planErr != nil {
			_, _ = fmt.Fprintf(out, "%s: cannot plan: %s\n", p.ID, planErrorText(p.planErr))
			continue
		}
		kept, skips := keptInRewrites(p.changes, p.skips)
		warning := p.warningLine(dryRun)
		if quiet {
			for _, c := range p.changes {
				for _, reason := range kept[c.Path] {
					_, _ = fmt.Fprintf(out, "%s: %s %s, %s\n", p.ID, verb, term.Printable(filepath.ToSlash(c.target())), migrationLine(reason))
				}
			}
			for _, s := range skips {
				_, _ = fmt.Fprintf(out, "%s: skipped %s: %s\n", p.ID, term.Printable(filepath.ToSlash(s.Path)), migrationLine(s.Reason))
			}
			if warning != "" {
				_, _ = fmt.Fprintf(out, "%s: note: %s\n", p.ID, warning)
			}
			continue
		}
		_, _ = fmt.Fprintf(out, "%s: %s\n", p.ID, p.Summary)
		for _, c := range p.changes {
			switch {
			case c.Remove:
				_, _ = fmt.Fprintf(out, "  %s %s\n", remove, filepath.ToSlash(c.Path))
			case c.NewPath != "" && c.Before == c.After:
				_, _ = fmt.Fprintf(out, "  %s %s -> %s\n", rename, term.Printable(filepath.ToSlash(c.Path)), term.Printable(filepath.ToSlash(c.NewPath)))
			default:
				_, _ = fmt.Fprintf(out, "  %s %s\n", verb, term.Printable(filepath.ToSlash(c.target())))
				for _, reason := range kept[c.Path] {
					_, _ = fmt.Fprintf(out, "    %s\n", migrationLine(reason))
				}
				if dryRun {
					_, _ = fmt.Fprint(out, indent(textedit.QuotedLabeledDiff(term.Printable(filepath.ToSlash(c.Path)), term.Printable(filepath.ToSlash(c.target())),
						redactMigrationLines(textedit.SplitLines(c.Before)), redactMigrationLines(textedit.SplitLines(c.After)), 200, term.SafeLines)))
				}
			}
		}
		for _, s := range skips {
			_, _ = fmt.Fprintf(out, "  skipped %s: %s\n", term.Printable(filepath.ToSlash(s.Path)), migrationLine(s.Reason))
		}
		if warning != "" {
			_, _ = fmt.Fprintf(out, "  note: %s\n", warning)
		}
		if p.note != "" {
			_, _ = fmt.Fprintf(out, "  note: %s\n", p.note)
		}
	}
}

// migrationClosingLine sums up a run that changes files and names the
// next command, with the flags it needs to act on the same specs. It is
// "" when no file changes, so a run of skips alone ends as before.
func migrationClosingLine(pending []pendingMigration, dryRun bool, flags string) string {
	files := map[string]bool{}
	var migrations, manual int
	for _, p := range pending {
		if p.planErr != nil {
			continue
		}
		if len(p.changes) > 0 {
			migrations++
		}
		for _, c := range p.changes {
			files[c.target()] = true
		}
		for _, s := range p.skips {
			if s.Actionable {
				manual++
			}
		}
	}
	if len(files) == 0 {
		return ""
	}
	sum := fmt.Sprintf("%d %s in %d %s", len(files), migrationWord(len(files), "file", "files"), migrations, migrationWord(migrations, "migration", "migrations"))
	var byHand string
	if manual > 0 {
		byHand = fmt.Sprintf(", %d skipped %s a change by hand", manual, migrationWord(manual, "needs", "need"))
	}
	if dryRun {
		return fmt.Sprintf("%s would change%s; run agnostic-ai migrate%s to apply", sum, byHand, flags)
	}
	return fmt.Sprintf("migrated %s%s; run agnostic-ai sync%s", sum, byHand, flags)
}

// keptInRewrites splits off the notes on a file the migration also
// rewrites, such as an alias it keeps, so the report names that file
// once, as rewritten, instead of also as skipped.
func keptInRewrites(changes []migrationChange, skips []migrationSkip) (map[string][]string, []migrationSkip) {
	rewritten := map[string]bool{}
	for _, c := range changes {
		if !c.Remove {
			rewritten[c.Path] = true
		}
	}
	kept := map[string][]string{}
	var rest []migrationSkip
	for _, s := range skips {
		if rewritten[s.Path] && !s.Actionable {
			kept[s.Path] = append(kept[s.Path], s.Reason)
			continue
		}
		rest = append(rest, s)
	}
	return kept, rest
}

func (c migrationChange) target() string {
	if c.NewPath != "" {
		return c.NewPath
	}
	return c.Path
}

func indent(text string) string {
	if text == "" {
		return ""
	}
	return "    " + strings.ReplaceAll(strings.TrimSuffix(text, "\n"), "\n", "\n    ") + "\n"
}

// migrationValueLine is a YAML `key: value` line or list item, in a spec
// body or in frontmatter. A URL's scheme is not a key.
var migrationValueLine = regexp.MustCompile(`^(\s*-?\s*["']?([A-Za-z0-9_.-]+)["']?\s*:(?:\s+|$))(.*)$`)

var migrationListItem = regexp.MustCompile(`^(\s*-\s+)(.*)$`)

// migrationNodeProps is the anchor and tag a YAML value may start with,
// such as `&a` or `!!seq`, which leave the value itself on the next lines.
var migrationNodeProps = regexp.MustCompile(`^(?:[&!]\S*(?:\s+|$))+`)

// migrationValueKeys hold values a diff prints only as a reference: each
// value under env: or headers:, and each item of args:.
var migrationValueKeys = map[string]bool{"env": true, "headers": true, "args": true}

var migrationURL = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9+.-]*://`)

// redactMigrationLines hides the values a diff could leak. It reads YAML
// line by line, so it errs toward hiding: every value under env: or
// headers:, every item of args:, and every URL, including a flow value
// that runs over the next lines; a value under a credential-named key,
// including the lines of a `|` or `>` block under one; a value import
// reads as a credential; a list item that follows a credential flag; and
// a flow sequence that holds either. A ${NAME} reference, with or without
// `Bearer `, and a `!literal` tag stay.
func redactMigrationLines(lines []string) []string {
	out := make([]string, len(lines))
	blockIndent, valuesIndent := -1, -1
	afterFlag := false
	for i, line := range lines {
		out[i] = line
		trimmed := strings.TrimSpace(line)
		indentWidth := len(line) - len(strings.TrimLeft(line, " \t"))
		if blockIndent >= 0 {
			if trimmed == "" || indentWidth > blockIndent {
				out[i] = strings.Repeat(" ", indentWidth) + "<redacted>"
				continue
			}
			blockIndent = -1
		}
		if valuesIndent >= 0 {
			// A block sequence may sit at its key's own indent.
			if trimmed == "" || indentWidth > valuesIndent || indentWidth == valuesIndent && strings.HasPrefix(trimmed, "-") {
				out[i] = redactedValueLine(line, indentWidth)
				continue
			}
			valuesIndent = -1
		}
		if m := migrationValueLine.FindStringSubmatch(line); m != nil {
			afterFlag = false
			tag, value := migrationLineValue(m[3])
			switch {
			case migrationValueKeys[m[2]]:
				// The value, or the rest of a flow value, may sit on the
				// lines below.
				valuesIndent = strings.Index(line, m[2])
				if value != "" && !preview.PureReference(value) {
					out[i] = m[1] + tag + "<redacted>"
				}
			case preview.CredentialKey(m[2]) && (value == "" || strings.HasPrefix(value, "|") || strings.HasPrefix(value, ">")):
				blockIndent = indentWidth
				if value != "" {
					out[i] = m[1] + tag + "<redacted>"
				}
			case value == "" || preview.PureReference(value):
			case preview.CredentialKey(m[2]) || migrationSecretText(value) || migrationURLText(value):
				out[i] = m[1] + tag + "<redacted>"
			}
			continue
		}
		if m := migrationListItem.FindStringSubmatch(line); m != nil {
			item := strings.Trim(strings.TrimSpace(m[2]), `"'`)
			_, _, flagHasValue := preview.CredentialFlag(item)
			isFlag := strings.HasPrefix(item, "--") && preview.CredentialName(strings.SplitN(strings.TrimPrefix(item, "--"), "=", 2)[0])
			switch {
			case preview.PureReference(item):
			case afterFlag || migrationSecretText(item) || migrationURLText(item) || isFlag && flagHasValue:
				out[i] = m[1] + "<redacted>"
			}
			afterFlag = isFlag && !flagHasValue
			continue
		}
		afterFlag = false
		if migrationSecretText(line) {
			out[i] = "<redacted>"
		}
	}
	return out
}

// migrationLineValue splits a YAML value into its `!literal` tag, which a
// diff keeps, and the value without quotes, anchors, other tags, or a
// trailing-only comment.
func migrationLineValue(text string) (tag, value string) {
	tag, raw := cutLiteralTag(strings.TrimSpace(text))
	raw = migrationNodeProps.ReplaceAllString(raw, "")
	if strings.HasPrefix(raw, "#") {
		return tag, ""
	}
	return tag, strings.Trim(raw, `"'`)
}

// redactedValueLine is a line under env:, headers:, or args: with its
// value hidden unless it is a reference.
func redactedValueLine(line string, indentWidth int) string {
	if strings.TrimSpace(line) == "" {
		return line
	}
	if m := migrationValueLine.FindStringSubmatch(line); m != nil {
		tag, value := migrationLineValue(m[3])
		if value == "" || preview.PureReference(value) {
			return line
		}
		return m[1] + tag + "<redacted>"
	}
	if m := migrationListItem.FindStringSubmatch(line); m != nil {
		if preview.PureReference(strings.Trim(strings.TrimSpace(m[2]), `"'`)) {
			return line
		}
		return m[1] + "<redacted>"
	}
	return strings.Repeat(" ", indentWidth) + "<redacted>"
}

// migrationURLText reports a URL, or a flow collection that holds one.
func migrationURLText(value string) bool {
	if migrationURL.MatchString(value) {
		return true
	}
	return (strings.HasPrefix(value, "[") || strings.HasPrefix(value, "{")) && strings.Contains(value, "://")
}

// migrationSecretText reports a value import's detector reads as a
// credential, reading a flow sequence item by item.
func migrationSecretText(value string) bool {
	if preview.CredentialDetected(value) {
		return true
	}
	if !strings.HasPrefix(value, "[") {
		return false
	}
	items := strings.Split(strings.Trim(value, "[]"), ",")
	for i, item := range items {
		item = strings.Trim(strings.TrimSpace(item), `"'`)
		if preview.CredentialDetected(item) {
			return true
		}
		if _, _, hasValue := preview.CredentialFlag(item); hasValue && !envRefOnly(strings.SplitN(item, "=", 2)[1]) {
			return true
		}
		if strings.HasPrefix(item, "--") && preview.CredentialName(strings.TrimPrefix(item, "--")) && i+1 < len(items) && !envRefOnly(strings.Trim(strings.TrimSpace(items[i+1]), `"'`)) {
			return true
		}
	}
	return false
}

// cutLiteralTag splits a leading `!literal ` tag off a YAML value.
func cutLiteralTag(value string) (tag, rest string) {
	if rest, ok := strings.CutPrefix(value, spec.LiteralTag+" "); ok {
		return spec.LiteralTag + " ", strings.TrimSpace(rest)
	}
	return "", value
}

var migrationEnvRef = regexp.MustCompile(`^\$\{[A-Za-z_][A-Za-z0-9_]*(:-[^}]*)?\}$`)

func envRefOnly(value string) bool { return migrationEnvRef.MatchString(value) }

// applyMigrations writes each change atomically and keeps the file mode.
// A rename writes the new path first and removes the old one after, so an
// interrupted run leaves both, which the loader resolves to the new one and
// the next run finishes.
//
// Every migration is planned from the files as they were. When an earlier
// one has already rewritten a file a later one wants, the later plan no
// longer matches the disk, so that migration is planned again from what
// is there now. pending is updated in place, so the report shows what was
// written.
func applyMigrations(s migrationScope, pending []pendingMigration) error {
	written := map[string]bool{}
	touched := func(c migrationChange) bool { return written[c.Path] }
	for i := range pending {
		p := &pending[i]
		if p.planErr != nil {
			continue
		}
		if slices.ContainsFunc(p.changes, touched) {
			if err := replanWrittenFiles(s, p, touched); err != nil {
				return fmt.Errorf("migration %s: %w", p.ID, err)
			}
		}
		for _, c := range p.changes {
			if err := writeMigrationChange(c); err != nil {
				return fmt.Errorf("migration %s: %w", p.ID, err)
			}
			written[c.Path] = true
			if p.wrote == nil {
				p.wrote = map[string]bool{}
			}
			p.wrote[c.Path] = true
			if c.NewPath != "" {
				written[c.NewPath] = true
			}
		}
	}
	return nil
}

// replanWrittenFiles plans p again and takes the new change for each
// file an earlier migration wrote. A file no migration has written keeps
// its first plan, whose Before still guards it against an edit made
// since: a fresh plan there would read that edit as its starting point.
// The specs are loaded again, not read from the scope's cache, which
// holds them as they were before this run wrote anything.
func replanWrittenFiles(s migrationScope, p *pendingMigration, touched func(migrationChange) bool) error {
	fresh := s
	fresh.project = nil
	var again pendingMigration
	if replanned := planMigrations(fresh, []specMigration{p.specMigration}); len(replanned) > 0 {
		again = replanned[0]
	}
	if again.planErr != nil {
		return again.planErr
	}
	byPath := map[string]migrationChange{}
	for _, c := range again.changes {
		byPath[c.Path] = c
	}
	kept := p.changes[:0:0]
	for _, c := range p.changes {
		if !touched(c) {
			kept = append(kept, c)
		} else if now, ok := byPath[c.Path]; ok {
			kept = append(kept, now)
		}
	}
	p.changes = kept
	for _, skip := range again.skips {
		if touched(migrationChange{Path: skip.Path}) {
			p.skips = append(p.skips, skip)
		}
	}
	return nil
}

func writeMigrationChange(c migrationChange) error {
	info, err := os.Stat(c.Path)
	if err != nil {
		return err
	}
	current, err := os.ReadFile(c.Path)
	if err != nil {
		return err
	}
	if string(current) != c.Before {
		return fmt.Errorf("%s changed since the plan; run migrate again", filepath.ToSlash(c.Path))
	}
	if c.Remove {
		kept, err := os.Lstat(c.NewPath)
		if err != nil || !kept.Mode().IsRegular() {
			return fmt.Errorf("%s is gone or no longer a regular file; run migrate again", filepath.ToSlash(c.NewPath))
		}
		if body, err := os.ReadFile(c.NewPath); err != nil || string(body) != c.Before {
			return fmt.Errorf("%s changed since the plan; run migrate again", filepath.ToSlash(c.NewPath))
		}
		return os.Remove(c.Path)
	}
	target := c.target()
	if c.NewPath == "" {
		// Writing the file a symlink resolves to keeps the symlink.
		if target, err = filealias.RealAbs(c.Path); err != nil {
			return err
		}
		if c.realPath != "" && target != c.realPath {
			return fmt.Errorf("%s now resolves to %s, not the file the plan checked; run migrate again", filepath.ToSlash(c.Path), filepath.ToSlash(target))
		}
	} else if _, err := os.Lstat(c.NewPath); err == nil {
		return fmt.Errorf("%s already exists", filepath.ToSlash(c.NewPath))
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(target), ".agnostic-ai-migrate-*")
	if err != nil {
		return err
	}
	defer func() { _ = os.Remove(tmp.Name()) }()
	_, werr := tmp.WriteString(c.After)
	if err := errors.Join(werr, tmp.Sync(), tmp.Close()); err != nil {
		return fmt.Errorf("%s: %w", tmp.Name(), err)
	}
	if err := os.Chmod(tmp.Name(), info.Mode().Perm()); err != nil {
		return err
	}
	if c.NewPath != "" {
		// A hard link fails when the target exists, so a file another
		// program created since the check above is never replaced. A
		// filesystem without hard links has no portable no-replace rename,
		// and writing the target in place could leave it half written.
		if err := os.Link(tmp.Name(), target); errors.Is(err, os.ErrExist) {
			return err
		} else if err != nil {
			return fmt.Errorf("%w; rename %s to %s by hand", err, filepath.ToSlash(c.Path), filepath.ToSlash(target))
		}
		// A save to the old file while the copy was written must not be
		// deleted with it.
		if now, err := os.ReadFile(c.Path); err != nil || string(now) != c.Before {
			_ = os.Remove(target)
			return fmt.Errorf("%s changed during the migration; run migrate again", filepath.ToSlash(c.Path))
		}
		return os.Remove(c.Path)
	}
	return os.Rename(tmp.Name(), target)
}

// pendingMigrationHint is the line doctor and upgrade --requires print
// when migrations apply here, or "" when none do. A migration whose plan
// fails is left out. One that only skips needs a manual step when a skip
// is actionable, and says so; other skips need nothing.
func pendingMigrationHint(s migrationScope) string {
	var apply, manual []string
	for _, p := range planMigrations(s, specMigrations) {
		switch {
		case !p.needsUser():
		case len(p.changes) > 0:
			apply = append(apply, p.ID)
		default:
			manual = append(manual, p.ID)
		}
	}
	if len(apply)+len(manual) == 0 {
		return ""
	}
	var parts []string
	if len(apply) > 0 {
		parts = append(parts, fmt.Sprintf("%d spec %s (%s)", len(apply), migrationWord(len(apply), "migration applies", "migrations apply"), strings.Join(apply, ", ")))
	}
	if len(manual) > 0 {
		parts = append(parts, fmt.Sprintf("%d spec %s a manual step (%s)", len(manual), migrationWord(len(manual), "migration needs", "migrations need"), strings.Join(manual, ", ")))
	}
	return strings.Join(parts, "; ") + ". Preview: agnostic-ai migrate --dry-run"
}

func migrationWord(n int, one, many string) string {
	if n == 1 {
		return one
	}
	return many
}
