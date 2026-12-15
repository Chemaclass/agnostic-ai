package cli

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/spf13/cobra"

	"github.com/chemaclass/agnostic-ai/internal/adapters"
	"github.com/chemaclass/agnostic-ai/internal/atomicfile"
	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/english"
	"github.com/chemaclass/agnostic-ai/internal/errs"
	"github.com/chemaclass/agnostic-ai/internal/filealias"
	"github.com/chemaclass/agnostic-ai/internal/gitquery"
	"github.com/chemaclass/agnostic-ai/internal/importer"
	"github.com/chemaclass/agnostic-ai/internal/ledger"
	"github.com/chemaclass/agnostic-ai/internal/projectfs"
	"github.com/chemaclass/agnostic-ai/internal/spec"
	"github.com/chemaclass/agnostic-ai/internal/term"
)

// usePreview is what a dry run of `use` found in the preview copy.
type usePreview struct {
	// created is true when the run creates the config.
	created bool
	// added are the tools the run adds to targets; targets is the list
	// the config holds after the run.
	added, targets []string
	// configFile is the name of the config file the run writes.
	configFile string
	// imported reports whether the run imported anything: a tool's
	// config, or a root AGENTS.md folded into AGNOSTIC_AI.md without one.
	imported bool
	// config are the files the run writes besides the import's, such as
	// the scaffold of a new project, in the shape "<verb> <path>".
	config  []string
	imports importer.ImportPreview
	// importWrites are the files the import writes, by the name its plan
	// gives each and, for one written through a link, by the file the
	// link leads to in the project.
	importWrites map[string]bool
	// sync are the files the sync would create, change or remove, in the
	// shape "<verb> <path>".
	sync         []string
	appliedPacks []string
}

// useGitignorePrompt asks whether a new project ignores the generated
// files. A dry run asks before it enters the preview copy and answers
// the run there with that choice.
var useGitignorePrompt = promptGitignoreEnable

// previewUse prints what `use tools` would do and writes nothing. It runs
// the real flow, useTools then the sync plan, in a copy of the project
// (see RunImportInCopy), so the plan is what the real run computes:
// the config change, the import plan as `import --dry-run` prints it,
// and the sync plan, the files `sync --dry-run` would write.
func previewUse(cmd *cobra.Command, tools []string) error {
	out := os.Stdout
	command := "agnostic-ai use " + strings.Join(tools, " ")
	// A new project asks its one question here, where the prompt shows.
	if _, _, err := config.ResolveConfigPath("."); errors.Is(err, os.ErrNotExist) || errs.CodeOf(err) == errs.CodeConfigMissing {
		// The copy lives elsewhere, so the project's parents are asked
		// here, as the real run asks them.
		if err := refuseNestedProject("use"); err != nil {
			return err
		}
		answer, err := useGitignorePrompt(cmd.InOrStdin())
		if err != nil {
			return err
		}
		prompt := useGitignorePrompt
		useGitignorePrompt = func(io.Reader) (bool, error) { return answer, nil }
		defer func() { useGitignorePrompt = prompt }()
	}
	var p usePreview
	ran := false
	_, err := importer.RunImportInCopy(&cliImportHost{requirements: requirementsFor(cmd)}, outputFor(cmd), cliImportFiles(), func(access importer.ImportPreviewAccess) error {
		err := p.run(cmd, tools, access)
		ran = err == nil
		// The real run would stop. What it undoes on the way out is not
		// part of a run that never started.
		if note, ok := errors.AsType[*useRollbackNote](err); ok {
			err = note.err
		}
		return err
	}, nil, func(access importer.ImportPreviewAccess, rec *importer.ImportRecorder) error {
		if !ran {
			return nil
		}
		var err error
		p.imports, err = importer.BuildImportPreview(access, rec)
		p.imported = p.imported || p.imports.Writes() > 0
		p.importWrites = importWriteNames(access.Shadow, p.imports)
		return err
	})
	if err != nil {
		if _, werr := fmt.Fprintf(out, "dry-run: %s would fail; nothing was written\n", command); werr != nil {
			return errors.Join(err, fmt.Errorf("write dry-run output: %w", werr))
		}
		return err
	}
	if err := p.print(out, command); err != nil {
		return fmt.Errorf("write dry-run output: %w", err)
	}
	return nil
}

// run is the dry run inside the preview copy: the real config change and
// import, then the plan of the sync that follows them.
func (p *usePreview) run(cmd *cobra.Command, tools []string, access importer.ImportPreviewAccess) error {
	_, _, cfgErr := config.ResolveConfigPath(".")
	p.created = cfgErr != nil
	before, err := snapshotPreviewTree(".")
	if err != nil {
		return err
	}
	// The real run takes the lock first, which checks the root .gitignore
	// and adds the fixed runtime entries to it.
	lock, err := acquireLedgerLockWithAccess(".", "use", access.Planned)
	if err != nil {
		return err
	}
	defer func() { _ = lock.Close() }()
	p.appliedPacks, err = liveAppliedPackNames(".", access.PackModes)
	if err != nil {
		return err
	}
	var added, imported []string
	err = withDiscardedStatus(access.Run, func() error {
		ctx := cmd.Context()
		// The import's summary goes to the log withDiscardedStatus holds,
		// which keeps its warnings.
		output := outputFor(cmd)
		output.Out = logOut
		cmd.SetContext(withRunOutput(ctx, output))
		defer cmd.SetContext(ctx)
		previous := access.Run.Out
		access.Run.Out = defaultOutput()
		defer func() { access.Run.Out = previous }()
		var err error
		added, imported, err = useTools(cmd, tools, access)
		return err
	})
	if err != nil {
		return err
	}
	p.added, p.imported = added, len(imported) > 0
	after, err := snapshotPreviewTree(".")
	if err != nil {
		return err
	}
	// The config file has its own line.
	configFile := config.ConfigFileName
	if path, _, err := config.ResolveConfigPath("."); err == nil {
		configFile = filepath.Base(path)
	}
	p.configFile = configFile
	p.config = slices.DeleteFunc(before.changes(after), func(line string) bool {
		_, path, _ := strings.Cut(line, " ")
		return path == configFile
	})
	if len(p.appliedPacks) > 0 {
		cfg, _, err := config.LoadWithAccess(".", access.Planned)
		if err != nil {
			return err
		}
		p.targets = cfg.Targets
		return nil
	}
	return p.planSync(cmd, access, imported)
}

func (p *usePreview) planSync(cmd *cobra.Command, access importer.ImportPreviewAccess, imported []string) error {
	out := outputFor(cmd)
	cfg, b, err := loadPreviewProject(out, requirementsFor(cmd), access)
	if err != nil {
		return err
	}
	p.targets = cfg.Targets
	project, files := access.Project, access.ForRender()
	if project != "" {
		files = files.WithRenderRoot(access.Shadow, project)
		gitquery.Reset()
		defer gitquery.Reset()
	}
	ledger := readLedgerWithAccess(".", files)
	// A real sync makes writes capture skips, such as moving a generated
	// file at a legacy path to a backup. The emitter notes each one it
	// would make.
	stopSideWrites := adapters.PlanSideWrites()
	// The plan reads each generated file to compare it; the real sync
	// writes without reading, so what it cannot write it learns in the
	// pass below, with the modes back.
	restoreModes, err := readableInCopy(".")
	if err != nil {
		return err
	}
	reports, _, notesErr, err := previewDrift(cfg, b, nil, false, "", ledger, previewOptions{output: out, files: files, builtins: importPreviewBuiltins(access)})
	side := stopSideWrites()
	if restoreErr := restoreModes(); err == nil {
		err = restoreErr
	}
	if err != nil {
		return err
	}
	if resolveGitignore(cfg, "") {
		ignoreCfg := *cfg
		ignoreCfg.Gitignore.Enabled = true
		ignores, err := planIgnoreFilesWithAccess(".", &ignoreCfg, b, nil, reports, ledger, files, importPreviewBuiltins(access))
		if err != nil {
			return err
		}
		reports = withIgnorePlan(reports, ignores)
	}
	// What the sync does with a hand edit is asked of a session set up
	// as the real pass sets up its own, so the emitter's checks decide.
	renders := newTargetRendersWithAccess(cfg, b, out.Notes, files)
	unledgered := unledgeredMCPFiles(renders, cfg, cfg.Targets, ledger.State.Outputs)
	edits := editGuardFor(false, ledger.State).backingUpMCPFiles(unledgered).
		trustingImportedMCPFiles(importedMCPBaselines(unledgered, renders, cfg, cfg.Targets, imported))
	sess := newMainSession(cfg, false, edits, out)
	sess.SetProjectFileAccess(files)
	if project != "" {
		// The copy has no .git, so the version Git holds comes from the
		// project.
		sess.SetCommittedSum(committedSumIn(project))
	}
	// File bytes can be current while sync.shared-skills still swaps a
	// skill folder for a link, or a link back for a folder.
	shared, err := planSharedSkills(cfg, renders, cfg.Targets)
	if err != nil {
		return err
	}
	held := holdsAnEdit(reports)
	p.sync = syncPlanLinesWithAccess(withoutFilesIn(reports, shared.pendingLinkFolders(held)), sess.PlanEditBackup, files)
	p.sync = append(p.sync, shared.planLinkChanges(ledger.State.Outputs, ledger.State, held)...)
	for _, m := range side.Moves {
		if m.Backup == "" {
			return fmt.Errorf("%s: could not find a free backup name for %s; the sync would stop", m.Target, m.Path)
		}
		from := filepath.FromSlash(filepath.ToSlash(filepath.Clean(m.Path)))
		p.sync = slices.DeleteFunc(p.sync, func(line string) bool { return line == "remove "+from })
		p.sync = append(p.sync, fmt.Sprintf("move %s to %s", from, filepath.Clean(m.Backup)))
	}
	for _, v := range side.ValueBackups {
		_, name, _ := writtenFile(v.Path, files)
		path := filepath.FromSlash(name)
		if v.Backup == "" {
			p.sync = append(p.sync, fmt.Sprintf("replace the value you wrote in %s without a backup: %s.bak already exists", path, path))
			continue
		}
		p.sync = append(p.sync, fmt.Sprintf("save the value you wrote in %s as %s", path, filepath.Clean(v.Backup)))
	}
	slices.SortStableFunc(p.sync, func(a, b string) int { return strings.Compare(planLinePath(a), planLinePath(b)) })
	if project != "" {
		// Writes the sync makes outside the project come last.
		p.sync = append(p.sync, planGitExclusions(project, side.GitExclusions)...)
		p.sync = append(p.sync, planPersonalMemorySeeds(project, cfg)...)
	}
	if notesErr != nil {
		return notesErr
	}
	skipped, err := trySyncInCopy(outputFor(cmd), imported, files, importPreviewBuiltins(access))
	if err != nil {
		return err
	}
	if project != "" {
		lines := planSkippedWrites(project, skipped)
		// Targets record their skips concurrently; a folder comes before
		// what goes in it.
		slices.SortStableFunc(lines, func(a, b string) int {
			if ca, cb := strings.HasPrefix(a, "create "), strings.HasPrefix(b, "create "); ca != cb {
				if ca {
					return -1
				}
				return 1
			}
			return strings.Compare(a, b)
		})
		for _, line := range lines {
			if !slices.Contains(p.sync, line) {
				p.sync = append(p.sync, line)
			}
		}
	}
	return nil
}

// readableInCopy lets the owner read every file and list every folder
// under root, a folder of the preview copy, and returns the func that
// gives each back its mode, the deepest first.
func readableInCopy(root string) (restore func() error, err error) {
	type changed struct {
		path string
		perm fs.FileMode
	}
	var modes []changed
	restore = func() error {
		var errs []error
		for _, m := range slices.Backward(modes) {
			errs = append(errs, os.Chmod(m.path, m.perm))
		}
		return errors.Join(errs...)
	}
	var walk func(path string) error
	walk = func(path string) error {
		info, err := os.Lstat(path)
		if err != nil {
			return err
		}
		perm := info.Mode().Perm()
		switch {
		case info.IsDir():
			if perm&0o500 != 0o500 {
				if err := os.Chmod(path, perm|0o500); err != nil {
					return err
				}
				modes = append(modes, changed{path, perm})
			}
			entries, err := os.ReadDir(path)
			if err != nil {
				return err
			}
			for _, e := range entries {
				if err := walk(filepath.Join(path, e.Name())); err != nil {
					return err
				}
			}
		case info.Mode().IsRegular() && perm&0o400 == 0:
			if err := os.Chmod(path, perm|0o400); err != nil {
				return err
			}
			modes = append(modes, changed{path, perm})
		}
		return nil
	}
	if err := walk(root); err != nil {
		return nil, errors.Join(err, restore())
	}
	return restore, nil
}

// trySyncInCopy runs the sync the real run makes after the plan, in the
// preview copy, so a write the real sync cannot make stops the preview
// with the same error. The copy holds the project's modes; it returns the
// writes outside the project the pass left alone, for the plan to list.
func trySyncInCopy(out runOutput, imported []string, files projectfs.Access, builtins *builtinLayerResolver) ([]adapters.SkippedWrite, error) {
	out.Out, out.Err, out.Warn = io.Discard, io.Discard, io.Discard
	// Coverage policy still needs the notes collected by this pass.
	out.Notes = adapters.NewNotes(io.Discard)
	err := runSyncPass(".", nil, syncRunOptions{
		output: out, processWarnings: out.Err, files: files, builtins: builtins,
		requirements: requirementOptions{warned: &sync.Map{}}, imported: imported, skipWritesOutsideProject: true,
	})
	return adapters.TakeSkippedWrites(), err
}

// planLinePath returns the path a sync plan line is about, the one the
// plan sorts by: the file a backup line saves sorts with that file.
func planLinePath(line string) string {
	for _, prefix := range []string{"save the hand edit to ", "save the value you wrote in ", "replace the value you wrote in ", "replace the link ", "link ", "keep ", "move "} {
		if rest, ok := strings.CutPrefix(line, prefix); ok {
			for _, sep := range []string{" as ", " to ", " without ", " with "} {
				if path, _, ok := strings.Cut(rest, sep); ok {
					return path
				}
			}
		}
	}
	_, path, _ := strings.Cut(line, " ")
	return path
}

// loadPreviewProject loads the project in the preview copy, the way the
// sync loads it, with each absolute source folder read from its copy:
// the import wrote there, and the real sync reads what it wrote.
func loadPreviewProject(out runOutput, requirements requirementOptions, access importer.ImportPreviewAccess) (*config.Config, spec.Bundle, error) {
	im := access.Importer()
	files := im.Files
	cfg, _, err := loadValidConfigWarningWithAccess(".", out.Err, requirements, out, files)
	if err != nil {
		return nil, spec.Bundle{}, err
	}
	mapped := *cfg
	for _, field := range []*string{
		&mapped.Sources.Agents, &mapped.Sources.Skills, &mapped.Sources.Rules, &mapped.Sources.Hooks,
		&mapped.Sources.MCPs, &mapped.Sources.Commands, &mapped.Sources.Settings, &mapped.Sources.Reviews,
		&mapped.Sources.Environments, &mapped.Sources.Ignore,
	} {
		if filepath.IsAbs(*field) {
			*field = im.ImportPreviewSourcePath(*field)
		}
	}
	_, stderr := im.Streams()
	layers, err := resolveLayersWithBuiltins(".", &mapped, importPreviewBuiltins(access), stderr)
	if err != nil {
		return nil, spec.Bundle{}, err
	}
	b, err := spec.LoadLayeredWithAccess(layers, files)
	if err != nil {
		return nil, spec.Bundle{}, err
	}
	resolveProjectMCPCommands(im.ImportProjectFilesRoot("."), &b, out)
	b.ApplyModelTiers(mapped.Models)
	return &mapped, b, nil
}

// print writes the plan: the config change, the import plan, the sync
// plan, then the command that writes it.
func (p *usePreview) print(w io.Writer, command string) error {
	var buf bytes.Buffer
	switch {
	case p.created:
		fmt.Fprintf(&buf, "would create %s with targets: %s\n", p.configFile, strings.Join(p.targets, ", "))
	case len(p.added) > 0:
		fmt.Fprintf(&buf, "would add %s to targets in %s\n", strings.Join(p.added, ", "), p.configFile)
	default:
		fmt.Fprintf(&buf, "would leave targets in %s as they are\n", p.configFile)
	}
	for _, line := range p.config {
		if _, path, _ := strings.Cut(line, " "); !p.importWrites[filepath.ToSlash(path)] {
			fmt.Fprintf(&buf, "  would %s\n", printablePlanLine(line))
		}
	}
	if p.imported {
		fmt.Fprintln(&buf, "import plan:")
		printImportPlan(&buf, p.imports)
	} else {
		fmt.Fprintln(&buf, "import plan: no tool config to import")
	}
	if len(p.appliedPacks) > 0 {
		fmt.Fprintln(&buf, appliedPackSyncDeferred(p.appliedPacks))
	} else {
		fmt.Fprintln(&buf, "sync plan:")
		for _, line := range p.sync {
			fmt.Fprintf(&buf, "  would %s\n", printablePlanLine(line))
		}
		fmt.Fprintf(&buf, "%s would sync %d target%s\n", term.Tick(w), len(p.targets), english.Plural(len(p.targets)))
	}
	fmt.Fprintf(&buf, "nothing was written; run %s to write this plan\n", command)
	_, err := w.Write(buf.Bytes())
	return err
}

// printablePlanLine quotes each file name in a plan line that holds a
// character a terminal acts on, such as a control in a file name. A name
// it cannot find leaves the whole text after the verb quoted.
func printablePlanLine(line string) string {
	if term.Printable(line) == line {
		return line
	}
	var names []string
	if first := planLinePath(line); !strings.HasPrefix(line, "add ") {
		names = append(names, first+".bak", first)
	}
	for prefix, sep := range map[string]string{"move ": " to ", "link ": " to ", "save ": " as ", "add ": " to "} {
		if !strings.HasPrefix(line, prefix) {
			continue
		}
		if i := strings.LastIndex(line, sep); i >= 0 {
			if prefix == "add " {
				names = append(names, line[len(prefix):i])
			} else {
				names = append(names, line[i+len(sep):])
			}
		}
	}
	slices.SortFunc(names, func(a, b string) int { return len(b) - len(a) })
	pairs := make([]string, 0, 2*len(names))
	for _, name := range names {
		if quoted := term.Printable(name); name != "" && quoted != name {
			pairs = append(pairs, name, quoted)
		}
	}
	if quoted := strings.NewReplacer(pairs...).Replace(line); term.Printable(quoted) == quoted {
		return quoted
	}
	verb, rest, _ := strings.Cut(line, " ")
	return verb + " " + term.Printable(rest)
}

// importWriteNames returns the names of the files the import plan
// writes in the copy at shadow: each entry's own, and the file in the
// copy that an entry written through a link leads to.
func importWriteNames(shadow string, imports importer.ImportPreview) map[string]bool {
	names := map[string]bool{}
	root, rootErr := filepath.EvalSymlinks(shadow)
	for _, e := range imports.Entries {
		names[e.Path] = true
		if rootErr != nil || filepath.IsAbs(e.Path) {
			continue
		}
		real, err := filepath.EvalSymlinks(filepath.Join(shadow, filepath.FromSlash(e.Path)))
		if err != nil {
			continue
		}
		if rel, err := filepath.Rel(root, real); err == nil && filepath.IsLocal(rel) {
			names[filepath.ToSlash(rel)] = true
		}
	}
	return names
}

// withoutFilesIn drops the missing and stale files under folders from
// reports: the sync makes each folder a link to the shared copy instead
// of writing them there.
func withoutFilesIn(reports []driftReport, folders []string) []driftReport {
	if len(folders) == 0 {
		return reports
	}
	inLink := func(f adapters.CapturedFile) bool {
		return slices.ContainsFunc(folders, func(dir string) bool {
			rel, inside := filealias.PathBelow(dir, f.Path)
			return inside && rel != "."
		})
	}
	out := make([]driftReport, len(reports))
	for i, r := range reports {
		r.Missing = slices.DeleteFunc(slices.Clone(r.Missing), inLink)
		r.Stale = slices.DeleteFunc(slices.Clone(r.Stale), inLink)
		out[i] = r
	}
	return out
}

// holdsAnEdit reports whether a folder holds a file a report lists as
// hand edited.
func holdsAnEdit(reports []driftReport) func(folder string) bool {
	return func(folder string) bool {
		for _, r := range reports {
			for _, f := range r.Edited {
				if rel, inside := filealias.PathBelow(folder, f.Path); inside && rel != "." {
					return true
				}
			}
		}
		return false
	}
}

// syncPlanLines lists each path the sync plan creates, changes or
// removes once, sorted, as "<verb> <path>". plan says what the write of
// a changed file does with a hand edit there: a changed file the sync
// saves first is followed by that copy's line, and one it leaves as it
// is, since its backup holds an earlier edit, is listed as kept.
func syncPlanLines(reports []driftReport, plan func(path, content string) (string, bool)) []string {
	return syncPlanLinesWithAccess(reports, plan, projectfs.Access{})
}

func syncPlanLinesWithAccess(reports []driftReport, plan func(path, content string) (string, bool), access projectfs.Access) []string {
	verbs := map[string]string{}
	names := map[string]string{}
	backups := map[string][]string{}
	keptBackups := map[string]string{}
	changed := map[string]bool{}
	// Writes through links can land on one file, so each entry is the
	// file a write changes, named by a write that reaches it without a
	// link of its own when there is one.
	set := func(path, verb string) string {
		key, name, linked := writtenFile(path, access)
		if _, seen := verbs[key]; !seen {
			verbs[key] = verb
		}
		if _, named := names[key]; !named || !linked {
			names[key] = name
		}
		return key
	}
	for _, r := range foldSharedDrift(reports) {
		for _, f := range r.Missing {
			set(f.Path, "create")
		}
		for _, f := range r.changed() {
			key := set(f.Path, "change")
			// A merged write keeps the keys the user wrote, so the write
			// makes no whole-file backup; a value it replaces is planned
			// with the other side writes.
			if f.Merged {
				changed[key] = true
				continue
			}
			switch backup, kept := plan(f.Path, f.Content); {
			case kept:
				if keptBackups[key] == "" {
					keptBackups[key] = filepath.Clean(f.Path) + ".bak"
				}
			case backup != "":
				// Each write saves its own backup, beside its own name.
				if backup = filepath.Clean(backup); !slices.Contains(backups[key], backup) {
					backups[key] = append(backups[key], backup)
				}
			default:
				changed[key] = true
			}
		}
		if !r.Unledgered {
			for _, path := range r.Leftover {
				path = filepath.ToSlash(filepath.Clean(path))
				if _, seen := verbs[path]; !seen {
					verbs[path], names[path] = "remove", path
				}
			}
		}
	}
	paths := slices.Sorted(maps.Keys(verbs))
	lines := make([]string, 0, len(paths))
	for _, key := range paths {
		native := filepath.FromSlash(names[key])
		// The sync leaves a file as it is only when every write to it
		// does.
		switch verb := verbs[key]; {
		case verb == "change" && keptBackups[key] != "" && len(backups[key]) == 0 && !changed[key]:
			lines = append(lines, fmt.Sprintf("keep %s as it is: it holds a hand edit, and %s holds an earlier one", native, keptBackups[key]))
		case verb == "change" && len(backups[key]) > 0:
			lines = append(lines, verb+" "+native)
			for _, backup := range backups[key] {
				lines = append(lines, fmt.Sprintf("save the hand edit to %s as %s", native, backup))
			}
		default:
			lines = append(lines, verb+" "+native)
		}
	}
	return lines
}

// writtenFile returns the file a write to path changes, as a key from the
// project root, and the name the plan gives it: path itself, or the file
// its link leads to when path is a link (linked), since the write goes
// through the link and leaves it as it is. Links are followed as the write
// follows them, in the project, since the preview copy holds some links
// differently. A file outside the project keeps path.
func writtenFile(path string, access projectfs.Access) (key, name string, linked bool) {
	name = filepath.ToSlash(filepath.Clean(path))
	at, root := path, "."
	if original, ok := access.PreviewPath(path); ok {
		if projectRoot, ok := access.PreviewPath("."); ok {
			at, root = original, projectRoot
		}
	}
	abs, err := filepath.Abs(at)
	if err != nil {
		return name, name, false
	}
	target, err := atomicfile.Target(abs)
	if err != nil {
		return name, name, false
	}
	if root, err = filepath.Abs(root); err != nil {
		return name, name, false
	}
	if real, err := filepath.EvalSymlinks(root); err == nil {
		root = real
	}
	rel, err := filepath.Rel(root, target)
	if err != nil || !filepath.IsLocal(rel) {
		return name, name, false
	}
	key = filepath.ToSlash(rel)
	if projectfs.IsLink(at) {
		return key, key, true
	}
	return key, name, false
}

// committedSumIn is committedSum for a file of the preview copy, asked
// of the project's Git.
func committedSumIn(project string) func(string) string {
	return func(path string) string {
		if fi, err := os.Lstat(path); err != nil || fi.Mode()&os.ModeSymlink != 0 {
			return ""
		}
		blob, ok := runGitWithin(project, 10*time.Second, "show", "HEAD:./"+filepath.ToSlash(path))
		if !ok {
			return ""
		}
		return adapters.ContentSum(blob)
	}
}

// withDiscardedStatus runs fn with the run's stdout and the summary log
// held back in one file, so their lines keep their order, then prints the
// held warnings (see warningLines) to the log: the flow says what it did,
// and in a preview it did nothing, but its warnings hold for the real run
// too. Standard error stays. Without a file to hold them in, stdout is
// dropped and only the log is held.
func withDiscardedStatus(run *importer.ImportRun, fn func() error) error {
	log := logOut
	prevOut, prevErr := run.Stdout, run.Stderr
	_, stderr := importer.Importer{Run: run}.Streams()
	var data []byte
	runErr := func() error {
		defer func() { run.Stdout, run.Stderr, logOut = prevOut, prevErr, log }()
		held, err := os.CreateTemp("", "agnostic-ai-use-plan-")
		if err != nil {
			var heldLog bytes.Buffer
			defer func() { data = heldLog.Bytes() }()
			run.Stdout, run.Stderr, logOut = io.Discard, stderr, &heldLog
			return fn()
		}
		defer func() { _ = held.Close(); _ = os.Remove(held.Name()) }()
		defer func() { data, _ = os.ReadFile(held.Name()) }()
		run.Stdout, run.Stderr, logOut = held, stderr, held
		return fn()
	}()
	for _, line := range warningLines(string(data)) {
		_, _ = fmt.Fprintln(log, line)
	}
	return runErr
}

// warningLines returns the warnings in out, in order: each line that
// starts with "!", "warning:" or "note:", and the lines indented under it,
// such as the files a warning lists, less a status line (an arrow).
func warningLines(out string) []string {
	var lines []string
	depth := -1
	for line := range strings.SplitSeq(out, "\n") {
		text := strings.TrimSpace(line)
		indent := len(line) - len(strings.TrimLeft(line, " "))
		switch {
		case strings.HasPrefix(text, "!") || strings.HasPrefix(text, "warning:") || strings.HasPrefix(text, "note:"):
			lines, depth = append(lines, line), indent
		case depth >= 0 && text != "" && indent > depth && !strings.HasPrefix(text, "\u2192"):
			lines = append(lines, line)
		default:
			depth = -1
		}
	}
	return lines
}

// previewTree maps each file of a preview copy, slash-separated and
// relative to its root, to a sum of its content.
type previewTree map[string][sha256.Size]byte

// The preview holds the command lock while taking its second snapshot.
// Windows refuses to read that lock until the command releases it.
func snapshotPreviewTree(root string) (previewTree, error) {
	tree := previewTree{}
	bookkeeping := []string{ledger.StateFilePath(root), filepath.Join(root, defaultBaseDir, projectLockName)}
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			// The copy holds a folder the user cannot list as one the run
			// cannot list either; the run stops there itself if it reads it.
			if path != root && d != nil && d.IsDir() && errors.Is(err, fs.ErrPermission) {
				return nil
			}
			return err
		}
		if d.IsDir() {
			return nil
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		if slices.ContainsFunc(bookkeeping, func(file string) bool {
			return strings.EqualFold(d.Name(), filepath.Base(file)) && sameFileOnDisk(path, file)
		}) {
			return nil
		}
		var data []byte
		if d.Type()&fs.ModeSymlink != 0 {
			target, err := os.Readlink(path)
			if errors.Is(err, fs.ErrPermission) {
				// In a folder that lists but does not open, which no run
				// writes into either.
				target = "unreadable"
			} else if err != nil {
				return fmt.Errorf("%s: %w", path, err)
			}
			data = []byte("link:" + target)
		} else if d.Type().IsRegular() {
			data, err = os.ReadFile(path)
			if errors.Is(err, fs.ErrPermission) {
				data = unreadableStamp(path)
			} else if err != nil {
				return fmt.Errorf("%s: %w", path, err)
			}
		} else {
			return nil
		}
		tree[filepath.ToSlash(rel)] = sha256.Sum256(data)
		return nil
	})
	return tree, err
}

// unreadableStamp stands for the content of a file the user cannot read.
// The run stops on it itself when it reads it, and a write changes its
// size or time.
func unreadableStamp(path string) []byte {
	info, err := os.Lstat(path)
	if err != nil {
		return []byte("unreadable")
	}
	return fmt.Appendf(nil, "unreadable %v %d %d", info.Mode(), info.Size(), info.ModTime().UnixNano())
}

// changes lists, sorted, the files after creates, changes or removes
// against t, as "<verb> <path>", leaving out the run's bookkeeping.
func (t previewTree) changes(after previewTree) []string {
	var lines []string
	add := func(verb, path string) {
		lines = append(lines, verb+" "+filepath.FromSlash(path))
	}
	for path, sum := range after {
		prior, ok := t[path]
		switch {
		case !ok:
			add("create", path)
		case prior != sum:
			add("change", path)
		}
	}
	for path := range t {
		if _, ok := after[path]; !ok {
			add("remove", path)
		}
	}
	sort.Slice(lines, func(i, j int) bool {
		_, a, _ := strings.Cut(lines[i], " ")
		_, b, _ := strings.Cut(lines[j], " ")
		return a < b
	})
	return lines
}

// refuseDryRunFlags stops flags a dry run cannot honor.
func refuseDryRunFlags(outputs ...runOutput) error {
	if selectOutput(outputs).Verbosity < levelDefault {
		return errs.Coded(errs.CodeFlagConflict, "--dry-run cannot be combined with --quiet: the plan is the output")
	}
	return nil
}
