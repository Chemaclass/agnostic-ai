package cli

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"slices"
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/chemaclass/agnostic-ai/internal/adapters"
	"github.com/chemaclass/agnostic-ai/internal/atomicfile"
	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/english"
	"github.com/chemaclass/agnostic-ai/internal/filealias"
	"github.com/chemaclass/agnostic-ai/internal/gitquery"
	"github.com/chemaclass/agnostic-ai/internal/projectfs"
	"github.com/chemaclass/agnostic-ai/internal/spec"
	"github.com/chemaclass/agnostic-ai/internal/term"
)

// importPreviewDirPrefix names the temporary project copy an import
// preview runs in. Cleanup refuses any directory without it.
const importPreviewDirPrefix = "agnostic-ai-import-preview-"

// importPreviewEntry is one destination an import would write.
type importPreviewEntry struct {
	path     string   // slash-form, relative to the project root
	existed  bool     // the destination exists before the import
	before   []byte   // current bytes, nil when !existed
	after    []byte   // bytes the sequential import leaves
	sources  []string // sources that wrote it, in import order
	holders  []string
	conflict bool   // two or more sources proposed different bytes
	winner   string // source whose write a real import keeps
	replaced bool   // a write replaced the file instead of merging into it
	// overwrites marks an existing spec whose replacement stops a real
	// import without --overwrite (see replacesSpec).
	overwrites bool
	// heldBy names, as "<sync|import>:<tools>", where the current bytes
	// came from, when a record still matches them.
	heldBy string
	// drops names what the new bytes lose that the writing tools'
	// files cannot carry.
	drops []string
	// linked marks current bytes read through a link out of the project
	// or to a file Git ignores: the import compares them, and no diff
	// prints them.
	linked bool
}

// importPreview is the plan an `import --dry-run --diff` run reports.
type importPreview struct {
	order     []string
	entries   []importPreviewEntry // sorted by path
	overwrite bool                 // the import runs with --overwrite
	// command is the command line that writes the plan, or "" when the
	// preview is not of the import command.
	command string
}

// previewImport prints the plan of `import --dry-run --diff` for args.
func previewImport(args []string, overwrite bool, requirements requirementOptions, outputs ...runOutput) error {
	return reportImportPlan(args, nil, overwrite, true, requirements, outputs...)
}

// dryRunImport prints the plan of `import --dry-run` for args: one line
// per path the import would write, sorted and listed once however many
// stages write it, ending with a count. Equivalent in shape to
// `sync --plan`. prepare, when set, runs in the copy before the import,
// as the scaffold of `init --from` does.
func dryRunImport(args []string, prepare func(atomicfile.Writer) error, overwrite bool, requirements requirementOptions, outputs ...runOutput) error {
	return reportImportPlan(args, prepare, overwrite, false, requirements, outputs...)
}

// reportImportPlan computes the plan of an import once and prints it in
// the short form or, with diff, the long one. Both read the same
// entries, the ones a real run checks before it keeps its writes, so the
// two views and the real run cannot disagree. A failure a real run
// answers by undoing its writes prints an empty plan; a failed source of
// several still prints what the others planned, then returns the error,
// as a real multi-source import does. Existing specs the import would replace
// fail the preview as they fail a real run without overwrite.
func reportImportPlan(args []string, prepare func(atomicfile.Writer) error, overwrite, diff bool, requirements requirementOptions, outputs ...runOutput) error {
	preview, err := planImport(args, prepare, requirements, outputs...)
	preview.overwrite = overwrite
	if prepare == nil {
		// The command that writes this plan. `init --from` previews through
		// here too, and its own output names its command.
		preview.command = "agnostic-ai import " + strings.Join(args, " ")
		if overwrite {
			preview.command += " --overwrite"
		}
	}
	if err != nil {
		// A real run that fails this way undoes its writes, so the plan
		// is empty; one that keeps the other sources' writes still fails,
		// so the plan ends without the command.
		if importUndoesWrites(err) {
			preview.entries = nil
		}
		preview.command = ""
	}
	if diff {
		printImportPreview(os.Stdout, preview)
	} else {
		printImportPlan(os.Stdout, preview)
	}
	if blocked := preview.blocked(); len(blocked) > 0 {
		return errors.Join(err, importOverwriteErrorf(blocked, func([]string) string { return importOverwriteRemedy(args) }, "so the import would stop before it writes any spec"))
	}
	return err
}

// blocked returns the existing specs a real run of the plan would stop
// on: the ones it replaces with different content, unless the run passes
// --overwrite.
func (p importPreview) blocked() []importPreviewEntry {
	if p.overwrite {
		return nil
	}
	return p.overwrites()
}

// printImportStop ends a plan a real run would not carry out. It is the
// last line, so a reader of the total cannot take the plan for a clean
// import.
func printImportStop(w io.Writer, blocked int) {
	verb := "need"
	if blocked == 1 {
		verb = "needs"
	}
	_, _ = fmt.Fprintf(w, "dry-run: the import would stop: %d existing spec%s %s --overwrite to be replaced; nothing was written\n",
		blocked, english.Plural(blocked), verb)
}

// printImportPlan writes the short report: the paths the import would
// create or change and a closing count. A destination the import leaves
// as it is counts as unchanged and is not listed, as a real re-import
// reports no change for it. A plan a real run would stop on marks each
// spec that stops it and ends by saying so instead of counting writes.
func printImportPlan(w io.Writer, p importPreview) {
	blocked := p.blocked()
	for _, e := range p.entries {
		switch {
		case e.status() == "unchanged":
		case e.overwrites && !p.overwrite:
			_, _ = fmt.Fprintf(w, "  would replace %s (needs --overwrite)\n", term.Printable(filepath.FromSlash(e.path)))
		default:
			_, _ = fmt.Fprintf(w, "  would write %s\n", term.Printable(filepath.FromSlash(e.path)))
		}
	}
	if len(blocked) > 0 {
		printImportStop(w, len(blocked))
		return
	}
	printImportOverwrites(w, p.overwrites())
	writes, unchanged := p.writes(), len(p.entries)-p.writes()
	switch {
	case writes == 0 && unchanged > 0:
		_, _ = fmt.Fprintf(w, "dry-run: no file would change (%d unchanged)\n", unchanged)
	case unchanged > 0:
		_, _ = fmt.Fprintf(w, "dry-run: %d file%s would be written (%d unchanged)\n", writes, english.Plural(writes), unchanged)
	default:
		_, _ = fmt.Fprintf(w, "dry-run: %d file%s would be written\n", writes, english.Plural(writes))
	}
	if p.command != "" && writes > 0 {
		_, _ = fmt.Fprintf(w, "nothing was written; run %s to write this plan\n", p.command)
	}
}

// writes counts the destinations the import would create or change.
func (p importPreview) writes() int {
	n := 0
	for _, e := range p.entries {
		if e.status() != "unchanged" {
			n++
		}
	}
	return n
}

// planImportPreview runs the import in a copy of the project and
// compares the result with the project.
func planImportPreview(args []string) (importPreview, error) {
	return planImport(args, nil, requirementOptions{})
}

// planImport is planImportPreview with prepare run in the copy first.
// The importers print as they do in a real run, which reads as a
// finished import, so their output is held and only the lines a plan
// needs are printed (see withPlanOutput).
func planImport(args []string, prepare func(atomicfile.Writer) error, requirements requirementOptions, outputs ...runOutput) (importPreview, error) {
	var preview importPreview
	run := func(access importPreviewAccess) error {
		// An import takes the project lock first, which writes the lock
		// file and the fixed runtime entries of the root .gitignore, so a
		// project where it cannot stops there. `init --from` takes its own
		// in prepare.
		if prepare == nil {
			lock, err := acquireLedgerLockWithAccess(".", "import", access.planned)
			if err != nil {
				return err
			}
			defer func() { _ = lock.Close() }()
		} else if _, _, err := config.LoadWithAccess(".", access.planned); err != nil {
			// `init --from` loads the project it made before it imports,
			// here with the read checks on the project's files in place.
			return fmt.Errorf("load config after init: %w", err)
		}
		return withPlanOutput(access.run, selectOutput(outputs), requirements, func() error { return importArgsWithAccess(args, access) })
	}
	rec, err := runImportInCopy(run, prepare, func(access importPreviewAccess, rec *importRecorder) error {
		var err error
		preview, err = buildImportPreview(access, rec)
		return err
	})
	if preview.order == nil {
		preview.order = rec.order
	}
	return preview, err
}

// withPlanOutput runs fn, the importers of a preview, with the run's
// stdout, stderr and summary log held back, then prints the held lines
// except the ones that report progress, which start with an arrow, such
// as "→ importing from claude" and "→ AGNOSTIC_AI.md seeded from
// CLAUDE.md". Those say what an import did, and a preview did nothing.
// Warnings and notes stay. Output it cannot hold prints as it comes.
func withPlanOutput(run *importRun, output runOutput, requirements requirementOptions, fn func() error) error {
	run.out = output
	run.requirements = requirements
	held, err := os.CreateTemp("", "agnostic-ai-import-plan-")
	if err != nil {
		return fn()
	}
	defer func() { _ = held.Close(); _ = os.Remove(held.Name()) }()
	heldErr, err := os.CreateTemp("", "agnostic-ai-import-plan-err-")
	if err != nil {
		return fn()
	}
	defer func() { _ = heldErr.Close(); _ = os.Remove(heldErr.Name()) }()
	stdout, stderr := importer{run: run}.streams()
	log, diagnostics := output.Out, output.Err
	var logBuf, diagnosticsBuf bytes.Buffer
	if log == stdout {
		output.Out = held
	} else {
		output.Out = &logBuf
	}
	if diagnostics == stderr {
		output.Err = heldErr
	} else {
		output.Err = &diagnosticsBuf
	}
	run.out = output
	prevOut, prevErr := run.stdout, run.stderr
	run.stdout, run.stderr = held, heldErr
	runErr := func() error {
		defer func() { run.stdout, run.stderr = prevOut, prevErr }()
		return fn()
	}()
	// The real run drops what it printed when it undoes its writes (see
	// runGuardedImport), and ends with its error alone.
	if importUndoesWrites(runErr) {
		return runErr
	}
	if _, err := heldErr.Seek(0, io.SeekStart); err == nil {
		_, _ = io.Copy(stderr, heldErr)
	}
	_, _ = diagnostics.Write(diagnosticsBuf.Bytes())
	if _, err := held.Seek(0, io.SeekStart); err == nil {
		if data, err := io.ReadAll(held); err == nil {
			writePlanLines(stdout, data)
		}
	}
	writePlanLines(log, logBuf.Bytes())
	return runErr
}

// writePlanLines writes the lines of data a preview keeps.
func writePlanLines(w io.Writer, data []byte) {
	for _, line := range strings.Split(string(data), "\n") {
		if text := strings.TrimSpace(line); text != "" && !strings.HasPrefix(text, "\U00002192") {
			_, _ = fmt.Fprintln(w, line)
		}
	}
}

type importPreviewAccess struct {
	project  string
	shadow   string
	planned  projectfs.Access
	builtins *builtinLayerResolver
	run      *importRun
	tree     *importTree
	// nextSteps goes on each run a guarded import builds from the access.
	nextSteps *importNextSteps
	// packModes are the project's file modes, by project path, which the
	// preview copy does not keep.
	packModes map[string]fs.FileMode
}

func (a importPreviewAccess) importer() importer {
	return importer{files: a.planned, builtins: a.builtins, run: a.run, tree: a.tree}
}

func (a importPreviewAccess) forRender() projectfs.Access {
	if a.shadow == "" {
		return a.planned
	}
	files := a.planned
	files.Git = files.Git.WithCopy(a.shadow, a.project)
	return files
}

// runImportInCopy copies the working directory (without .git) into a
// temporary directory, runs the import there with every write
// recorded, and calls inspect, when set, before the copy is removed. Running the
// ordinary import is what keeps a dry-run equal to a real one: a later
// stage reads what an earlier one wrote, frontmatter merges and fences
// included. The project itself is never written. An inspect error wins
// over an importer error, unless it is a file missing from the copy after
// the run stopped. prepare, when set, runs in the copy first,
// such as the scaffold `init --from` writes before it imports.
func runImportInCopy(run func(importPreviewAccess) error, prepare func(atomicfile.Writer) error, inspect func(importPreviewAccess, *importRecorder) error) (rec *importRecorder, resultErr error) {
	rec = &importRecorder{}
	builtinLayers := newPreviewBuiltinLayerResolver()
	defer func() {
		if err := builtinLayers.Close(); err != nil {
			resultErr = errors.Join(resultErr, err)
		}
	}()
	project, err := os.Getwd()
	if err != nil {
		return rec, fmt.Errorf("getwd: %w", err)
	}
	// The real run takes the project lock first.
	if err := checkProjectLockPath("."); err != nil {
		return rec, err
	}
	tmp, err := os.MkdirTemp("", importPreviewDirPrefix)
	if err != nil {
		return rec, fmt.Errorf("create preview dir: %w", err)
	}
	defer removeImportPreviewDir(tmp)
	// The copy is spelled as the source folders it is compared with are:
	// resolved, so a Windows temp folder named in short 8.3 form names
	// one folder with them.
	previewRoot := resolveImportSourceExisting(tmp)
	// The copy keeps the project's directory name: codex names the rule
	// it shreds from a root AGENTS.md after it.
	shadow := importPreviewProjectPath(project, previewRoot)
	if err := os.MkdirAll(shadow, 0o700); err != nil {
		return rec, fmt.Errorf("%s: %w", shadow, err)
	}
	defer holdPreviewRoots(project)()
	rec.specDirs = importSpecDirs(project)
	tree := loadImportTree(project)
	copied, err := copyImportPreviewTree(project, shadow, tree, importPreviewKeeps(project))
	if err != nil {
		if _, refused := errors.AsType[*projectfs.LinkRefusal](err); refused {
			return rec, err
		}
		return rec, fmt.Errorf("copy project for preview: %w", err)
	}
	copyRoot := shadow
	// From here on the real command runs in the copy: no write may leave
	// the temporary folder, whatever link it follows, and the builtins
	// cache in the user's folder stays as it is.
	writer := atomicfile.NewWriter(previewRoot)

	// Deferred after the cleanup above, so it runs first: the copy is
	// left before it is removed.
	if err := os.Chdir(shadow); err != nil {
		return rec, fmt.Errorf("%s: %w", shadow, err)
	}
	defer func() { _ = os.Chdir(project) }()
	// The copy has no .git, so repo memory resolves from the project's.
	git, hasGit, err := config.ReadProjectGit(project)
	if err != nil {
		return rec, err
	}
	var realGit *gitquery.Query
	if hasGit {
		realGit = realGit.WithProjectGit(shadow, git)
	}
	// The copy is filled, so it takes the project's modes: what follows
	// is the real run's work, and fails where the real run cannot write.
	if err := copied.modes.apply(); err != nil {
		return rec, fmt.Errorf("copy project for preview: %w", err)
	}
	if prepare != nil {
		if err := prepare(writer); err != nil {
			return rec, err
		}
	}
	// Read back through the working directory, as filepath.Abs does, so
	// the sandbox check compares like with like.
	sandbox, err := os.Getwd()
	if err != nil {
		return rec, fmt.Errorf("getwd: %w", err)
	}
	shadow = sandbox
	copies, err := copyImportAbsoluteSources(project, shadow, previewRoot, copied, realGit)
	if err != nil {
		return rec, err
	}
	if err := copied.modes.apply(); err != nil {
		return rec, fmt.Errorf("copy source for preview: %w", err)
	}
	sourceCopies := append(slices.Clip(copies), projectfs.PreviewSourceCopy{Original: project, Shadow: shadow, Physical: resolveImportSourceExisting(project), Project: true})
	// The copy has no .git, so Git ignores nothing there, and it holds a
	// plain file where a link leaves the project or leads into a folder
	// it leaves out. Each read check there runs on the project's file
	// first, so the run refuses what the real run refuses, in its words.
	originals := map[string]string{}
	for _, c := range sourceCopies {
		originals[c.Shadow] = c.Original
	}
	// A held copy of a linked folder stands for the project's link, so a
	// read root there is taken at the folder the link leads to.
	for holder, rel := range copied.held {
		originals[holder] = filepath.Join(project, filepath.FromSlash(rel))
	}
	sourceRoots := make([]string, 0, len(copies))
	for _, copy := range copies {
		sourceRoots = append(sourceRoots, copy.Shadow)
	}
	// The real run writes its runtime lines into the root .gitignore
	// before it loads, so Git answers with the one the copy holds.
	files := (projectfs.Access{Git: realGit.WithPlannedIgnore(shadow, project), Writer: writer}).
		WithPreviewCopies(originals).
		WithPreviewSourceCopies(sourceCopies).
		WithPreviewWriteScope(shadow, sourceRoots, copied.outsideFiles)
	// The copy holds some linked directories as ordinary folders. Use
	// the original ignore decisions and skip those copies in walks.
	tree.root, tree.nested, tree.links = sandbox, copied.nested, copied.links
	access := importPreviewAccess{
		project:   project,
		shadow:    shadow,
		builtins:  builtinLayers,
		planned:   files,
		run:       &importRun{recorder: rec},
		tree:      &tree,
		packModes: copied.modesBelow(copyRoot),
	}

	im := access.importer()
	runErr := im.previewPathsInError(run(access))
	for i := range rec.writes {
		rec.writes[i].path = filepath.ToSlash(im.importOriginalSourcePath(rec.writes[i].path))
	}
	if inspect != nil {
		if err := inspect(access, rec); err != nil {
			// A file the stopped run meant to write is missing from the
			// copy: the run's own error says why, as the import's does.
			if runErr != nil && errors.Is(err, fs.ErrNotExist) {
				return rec, runErr
			}
			return rec, im.previewPathsInError(err)
		}
	}
	return rec, runErr
}

// previewPathsInError names each copy in err, an error of a run in a
// preview copy, by the folder it copies, as the real run names it. A
// source folder outside the project is copied on its own, so a message
// with its absolute path would name the copy. Outside a preview it
// returns err.
func (im importer) previewPathsInError(err error) error {
	if err == nil || im.files.PreviewSourceCopyCount() == 0 {
		return err
	}
	if _, renamed := errors.AsType[previewPathError](err); renamed {
		return err
	}
	msg := err.Error()
	for index := range im.files.PreviewSourceCopyCount() {
		c := im.files.PreviewSourceCopyAt(index)
		spellings := []string{c.Shadow}
		if real, evalErr := filepath.EvalSymlinks(c.Shadow); evalErr == nil && real != c.Shadow {
			spellings = append(spellings, real)
		}
		for _, shadow := range spellings {
			msg = replacePathPrefix(msg, shadow, c.Original)
			// Some messages list paths in slash form, which differs on
			// Windows.
			if slash := filepath.ToSlash(shadow); slash != shadow {
				msg = replacePathPrefix(msg, slash, filepath.ToSlash(c.Original))
			}
		}
	}
	if msg == err.Error() {
		return err
	}
	return previewPathError{err: err, msg: msg}
}

// replacePathPrefix replaces dir in msg where it starts a path: followed
// by a path separator or by no further path character.
func replacePathPrefix(msg, dir, with string) string {
	var b strings.Builder
	for {
		i := strings.Index(msg, dir)
		if i < 0 {
			b.WriteString(msg)
			return b.String()
		}
		rest := msg[i+len(dir):]
		b.WriteString(msg[:i])
		if rest == "" || rest[0] == filepath.Separator || rest[0] == '/' || !isPathByte(rest[0]) {
			b.WriteString(with)
		} else {
			b.WriteString(dir)
		}
		msg = rest
	}
}

// isPathByte reports whether c can go on a file name in a message.
func isPathByte(c byte) bool {
	return c == '-' || c == '_' || c == '.' || c >= '0' && c <= '9' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z'
}

// previewPathError is an error with the preview copy's paths renamed. It
// unwraps to the original, so a check on its kind still sees it.
type previewPathError struct {
	err error
	msg string
}

func (e previewPathError) Error() string { return e.msg }
func (e previewPathError) Unwrap() error { return e.err }

// buildImportPreview folds the recorded writes into one entry per
// destination. The final bytes come from the preview copy, the current
// bytes from the project.
func buildImportPreview(access importPreviewAccess, rec *importRecorder) (importPreview, error) {
	im := access.importer()
	project, shadow := access.project, access.shadow
	preview := importPreview{order: rec.order}
	byPath := map[string]*importPreviewEntry{}
	proposals := map[string]map[string][]byte{} // path -> source -> last bytes
	for _, w := range rec.writes {
		e, ok := byPath[w.path]
		if !ok {
			e = &importPreviewEntry{path: w.path}
			byPath[w.path] = e
			proposals[w.path] = map[string][]byte{}
		}
		if _, seen := proposals[w.path][w.source]; !seen {
			e.sources = append(e.sources, w.source)
		}
		proposals[w.path][w.source] = w.data
		e.winner = w.source
		e.replaced = e.replaced || !w.merge
	}
	specDirs := slices.Clone(rec.specDirs)
	for _, dir := range rec.specDirs {
		if !filepath.IsAbs(dir) {
			specDirs = append(specDirs, filepath.ToSlash(importPreviewProjectFile(project, dir)))
		}
	}
	sums := readStateFile(project).SpecFileSums
	for path, sum := range maps.Clone(sums) {
		if !filepath.IsAbs(filepath.FromSlash(path)) {
			path = filepath.ToSlash(importPreviewProjectFile(project, filepath.FromSlash(path)))
			sums[path] = sum
		} else if copied, shadow, inside := im.importProjectSourcePath(project, filepath.FromSlash(path)); inside {
			// An import through a link keys a file of the project it reaches
			// by an absolute path, which the real run finds by its folder,
			// and from a path it is not below, before the relative key.
			sums[filepath.ToSlash(copied)] = sum
			if rel, ok := filealias.PathBelow(shadow, copied); ok && !isBelow(project, filepath.FromSlash(path)) {
				sums[filepath.ToSlash(rel)] = sum
			}
		}
		if copied := im.importSourceCopyPath(filepath.FromSlash(path)); copied != "" {
			sums[filepath.ToSlash(copied)] = sum
		}
	}
	// A relative source outside the project keeps its relative path in
	// the copy, where it names the source's copy.
	for index := range im.files.PreviewSourceCopyCount() {
		c := im.files.PreviewSourceCopyAt(index)
		if !c.Project {
			specDirs = append(specDirs, specPathForms(c.Shadow)...)
		}
	}
	for path, e := range byPath {
		native := filepath.FromSlash(path)
		after, afterErr := im.readRegular(im.importPreviewSourcePath(config.ResolveSourcePath(shadow, native)))
		projectFile := importPreviewProjectFile(project, native)
		before, err := readImportPreviewBefore(project, projectFile, specDirs, access.planned)
		if _, refused := errors.AsType[*projectfs.LinkRefusal](err); refused || (err == nil && linksOutOf(project, projectFile, access.planned)) {
			// The import reads such a file only to compare it, as
			// importTransaction.saveFile does.
			e.linked = true
			if before, err = im.readRegular(projectFile); projectfs.NamesFile(err) {
				return importPreview{}, projectfs.ReadError(native, err)
			}
		}
		if errors.Is(err, projectfs.ErrNotRegularFile) && !isNullDevice(projectFile) {
			return importPreview{}, projectfs.ReadError(native, projectfs.ErrNotRegularFile)
		}
		if afterErr != nil {
			// The copy holds a link to a pipe, socket or device as a link
			// to nothing, so the project's own error says more.
			if err != nil && !errors.Is(err, fs.ErrNotExist) {
				afterErr = err
			}
			return importPreview{}, fmt.Errorf("%s: %w", path, afterErr)
		}
		e.after = after
		switch {
		case err == nil:
			e.existed, e.before = true, before
		case errors.Is(err, fs.ErrNotExist):
			if info, linkErr := os.Lstat(importPreviewProjectFile(project, native)); linkErr == nil && info.Mode()&os.ModeSymlink != 0 {
				return importPreview{}, fmt.Errorf("%s: %w", path, err)
			}
		case !errors.Is(err, fs.ErrNotExist):
			return importPreview{}, fmt.Errorf("%s: %w", path, err)
		}
		e.conflict = distinctProposals(proposals[path]) > 1
		e.holders = importContentHolders(e.sources, proposals[path], e.after)
		e.overwrites = im.replacesSpec(e, specDirs, sums)
		preview.entries = append(preview.entries, *e)
	}
	sort.Slice(preview.entries, func(i, j int) bool {
		return preview.entries[i].path < preview.entries[j].path
	})
	return preview, nil
}

// linksOutOf reports whether file, a path inside project, leads through
// a link to a place outside project or to a file Git ignores.
func linksOutOf(project, file string, files projectfs.Access) bool {
	abs, err := filepath.Abs(file)
	if err != nil {
		return false
	}
	projectAbs, err := filepath.Abs(project)
	if err != nil {
		return false
	}
	if _, inside := filealias.PathBelow(projectAbs, abs); !inside {
		return false
	}
	real, err := filepath.EvalSymlinks(abs)
	if err != nil {
		return false
	}
	realProject, err := filepath.EvalSymlinks(projectAbs)
	if err != nil {
		return false
	}
	realRel, inside := filealias.PathBelow(realProject, real)
	if !inside {
		return true
	}
	rel, _ := filealias.PathBelow(projectAbs, abs)
	return realRel != rel && files.CheckIgnoredInclude(file) != nil
}

// readImportPreviewBefore reads the current bytes of the destination
// file, which the preview prints. A file in a spec directory that is a
// link leading outside the project and the spec directories is refused,
// as sync refuses it and a real import refuses to write through it: the
// copy may hold it as a plain file, as when a spec folder links to
// another folder of the project, so only this read sees the link.
func readImportPreviewBefore(project, file string, specDirs []string, files projectfs.Access) ([]byte, error) {
	if !inSpecDir(file, specDirs) {
		return os.ReadFile(file)
	}
	roots := []string{project, filepath.Join(project, defaultProjectUser), filepath.Join(project, agnosticOverlayDir)}
	for _, dir := range specDirs {
		if dir = filepath.FromSlash(dir); filepath.IsAbs(dir) {
			roots = append(roots, dir)
		}
	}
	return files.ReadLinkedFile(file, roots...)
}

func importContentHolders(sources []string, proposals map[string][]byte, content []byte) []string {
	var holders []string
	for _, source := range sources {
		if bytes.Equal(proposals[source], content) {
			holders = append(holders, source)
		}
	}
	return holders
}

// distinctProposals counts the different byte sequences sources proposed.
func distinctProposals(bySource map[string][]byte) int {
	seen := map[string]bool{}
	for _, data := range bySource {
		seen[string(data)] = true
	}
	return len(seen)
}

// status names what the import does to the destination.
func (e importPreviewEntry) status() string {
	switch {
	case !e.existed:
		return "create"
	case bytes.Equal(e.before, e.after):
		return "unchanged"
	default:
		return "change"
	}
}

// printImportPreview writes the report: import order, one line per
// destination with its writers, the conflicts, a diff per created or
// changed destination, and a closing count. A source conflict is two
// sources proposing different content for one destination. A spec a real
// run would stop on shows as `replace`, and the report then ends by
// saying the import would stop.
func printImportPreview(w io.Writer, p importPreview) {
	numbered := make([]string, len(p.order))
	for i, s := range p.order {
		numbered[i] = fmt.Sprintf("%d. %s", i+1, s)
	}
	_, _ = fmt.Fprintf(w, "import order: %s\n", strings.Join(numbered, ", "))

	counts := map[string]int{}
	conflicts := 0
	for _, e := range p.entries {
		counts[e.status()]++
		status := e.status()
		if e.overwrites && !p.overwrite {
			// A real run stops on this one instead of changing it.
			status = "replace"
		}
		_, _ = fmt.Fprintf(w, "  %-9s %s  (%s)\n", status, term.Printable(e.path), strings.Join(e.sources, ", "))
	}
	for _, e := range p.entries {
		if !e.conflict {
			continue
		}
		conflicts++
		_, _ = fmt.Fprintf(w, "  ! conflict %s: %s propose different content; %s (last) is kept\n",
			term.Printable(e.path), strings.Join(e.sources, ", "), e.winner)
	}
	if p.overwrite {
		printImportOverwrites(w, p.overwrites())
	}
	for _, e := range p.entries {
		if e.status() != "unchanged" {
			_, _ = fmt.Fprint(w, importPreviewDiff(e))
		}
	}
	_, _ = fmt.Fprintf(w, "dry-run: %d file%s checked (%d created, %d changed, %d unchanged), %d source conflict%s; nothing was written\n",
		len(p.entries), english.Plural(len(p.entries)), counts["create"], counts["change"], counts["unchanged"], conflicts, english.Plural(conflicts))
	if blocked := p.blocked(); len(blocked) > 0 {
		printImportStop(w, len(blocked))
		return
	}
	if p.command != "" && p.writes() > 0 {
		_, _ = fmt.Fprintf(w, "run %s to write this plan\n", p.command)
	}
}

// importPreviewDiff renders one destination's change. Binary content
// gets a size line instead of a diff.
func importPreviewDiff(e importPreviewEntry) string {
	name := term.Printable(e.path)
	if !e.linked && (isBinary(e.before) || isBinary(e.after)) {
		return fmt.Sprintf("binary %s: %d -> %d bytes\n", name, len(e.before), len(e.after))
	}
	afterLabel := name + " (after import)"
	if e.linked {
		return fmt.Sprintf("--- %s (current)\n+++ %s\n(linked file not shown)\n", name, afterLabel)
	}
	if !e.existed {
		return quotedDiff(e.path, "/dev/null", afterLabel, "", string(e.after), true, diffBodyMax, term.SafeLines)
	}
	return quotedDiff(e.path, name+" (current)", afterLabel, string(e.before), string(e.after), false, diffBodyMax, term.SafeLines)
}

// isBinary reports whether data is not printable as text.
func isBinary(data []byte) bool {
	return bytes.IndexByte(data, 0) >= 0 || !utf8.Valid(data)
}

// previewCopy is what copyImportPreviewTree reports about a copy.
type previewCopy struct {
	files map[previewFileKey][]previewCopiedFile
	dirs  previewDirectoryCopies
	// outsideFiles holds the copied files and directories that came from
	// outside the project, relative to the copy.
	outsideFiles map[string]bool
	// nested holds the directories, slash-form and relative to the copy,
	// whose own .git entry the copy dropped.
	nested map[string]bool
	// links holds the folders, slash-form and relative to the copy, that
	// the copy holds in place of a folder link of the project.
	links map[string]bool
	// held maps each held copy of a linked folder to the link's path,
	// slash-form and relative to the copy.
	held map[string]string
	// modes holds the project's modes the copy takes once it is filled.
	modes *previewModes
}

func (c previewCopy) modesBelow(root string) map[string]fs.FileMode {
	modes := map[string]fs.FileMode{}
	for _, copies := range c.files {
		for _, copy := range copies {
			if rel, err := filepath.Rel(root, copy.path); err == nil {
				modes[filepath.ToSlash(rel)] = copy.info.Mode().Perm()
			}
		}
	}
	return modes
}

// previewModes are copy folders and files with the mode of the project's
// own, which lacks owner bits the copy needs while it fills them. Once
// applied, a run in the copy cannot write where the real run cannot.
type previewModes struct {
	list    []previewMode
	applied int
}

type previewMode struct {
	path string
	perm fs.FileMode
}

// keepDir records the mode of a copied folder when its owner cannot
// list, enter or write it.
func (m *previewModes) keepDir(path string, perm fs.FileMode) {
	if m != nil && perm&0o700 != 0o700 {
		m.list = append(m.list, previewMode{path: path, perm: perm})
	}
}

// keepFile records the mode of a copied file its owner cannot write.
func (m *previewModes) keepFile(path string, perm fs.FileMode) {
	if perm&0o200 == 0 {
		m.keep(path, perm)
	}
}

func (m *previewModes) keep(path string, perm fs.FileMode) {
	if m != nil {
		m.list = append(m.list, previewMode{path: path, perm: perm})
	}
}

// lock gives a recorded path the mode the copier locked it with, so
// apply keeps the lock.
func (m *previewModes) lock(path string, perm fs.FileMode) {
	if m == nil {
		return
	}
	for i := range m.list {
		if m.list[i].path == path {
			m.list[i].perm = perm
		}
	}
}

// apply gives each path recorded since the last call its mode, the
// deepest first, since a folder is recorded before what it holds.
func (m *previewModes) apply() error {
	if m == nil {
		return nil
	}
	for i := len(m.list) - 1; i >= m.applied; i-- {
		// A link the copy holds may lead to a real folder: chmod would
		// follow it.
		if info, err := os.Lstat(m.list[i].path); err == nil && info.Mode()&fs.ModeSymlink != 0 {
			continue
		}
		if err := os.Chmod(m.list[i].path, m.list[i].perm); err != nil {
			return fmt.Errorf("%s: %w", m.list[i].path, err)
		}
	}
	m.applied = len(m.list)
	return nil
}

// copyImportPreviewTree keeps linked directories in the same shadow tree.
func copyImportPreviewTree(src, dst string, tree importTree, keep previewKeep) (previewCopy, error) {
	root, err := config.ResolveSourceAlias(src)
	if err != nil {
		return previewCopy{}, fmt.Errorf("%s: %w", src, err)
	}
	c := previewCopier{
		root: root, dstRoot: dst, tree: tree, keep: keep,
		visited: map[string]bool{}, outsideFiles: map[string]bool{}, nested: map[string]bool{}, links: map[string]bool{}, lockedDirs: map[string]bool{}, held: map[string]string{},
		files: map[previewFileKey][]previewCopiedFile{}, dirs: previewDirectoryCopies{root: dst},
		excluded: []string{resolveImportSourceExisting(dst)}, modes: &previewModes{},
	}
	return previewCopy{outsideFiles: c.outsideFiles, nested: c.nested, links: c.links, held: c.held, files: c.files, dirs: c.dirs, modes: c.modes}, c.copyDir(root, dst)
}

// previewKeep names what the preview copy keeps whole even when git
// ignores it, because an importer reads it by name.
type previewKeep struct {
	// paths are project-relative: the root tool folders, each target's
	// native paths under the project config, and the source directories.
	paths []string
	// toolDirs are tool folder names such as `.cursor`, kept at any depth
	// because sync writes scoped output into them.
	toolDirs map[string]bool
	// specDirs are the spec folder and the source directories: sync
	// reads a clone there as specs and leaves out only its history.
	specDirs []string
	// named are the paths an importer opens by name, without listing
	// the folder that holds them (see importNamedPaths).
	named []string
	// outsideSources are the source directories outside the project,
	// their links resolved: the import writes there.
	outsideSources []string
}

// importPreviewKeeps builds the previewKeep of the project.
func importPreviewKeeps(project string) previewKeep {
	cfg, err := config.Load(project)
	if err != nil {
		cfg = &config.Config{}
	}
	projectAbs, _ := filepath.Abs(project)
	paths := map[string]bool{}
	keep := previewKeep{toolDirs: map[string]bool{}}
	clean := func(p string) string {
		if p == "" {
			return ""
		}
		if filepath.IsAbs(p) {
			rel, inside := filealias.PathBelow(projectAbs, p)
			if !inside {
				rel, inside = filealias.PathBelow(resolveImportSourceExisting(projectAbs), resolveImportSourceExisting(p))
			}
			if !inside {
				return ""
			}
			p = rel
		}
		p = strings.TrimSuffix(filepath.ToSlash(filepath.Clean(p)), "/")
		if p == "." || p == ".." || strings.HasPrefix(p, "../") || strings.ContainsAny(p, "<>*?[{~$") {
			return ""
		}
		return p
	}
	add := func(p string) string {
		if p = clean(p); p != "" {
			paths[p] = true
		}
		return p
	}

	tool := func(p string) {
		if dir := firstSegment(p); strings.HasPrefix(dir, ".") {
			keep.toolDirs[dir] = true
			add(dir)
		}
	}
	keep.specDirs = append(keep.specDirs, add(config.SourceBaseDir))
	// The goose import reads each plugin folder, a Git clone too.
	add(goosePluginsDir)
	for _, markers := range targetMarkers {
		for _, m := range markers {
			tool(m)
		}
	}
	for _, dir := range sourceDirsByKind(cfg.Sources) {
		if p := add(dir); p != "" {
			keep.specDirs = append(keep.specDirs, p)
		} else if dir != "" {
			if !filepath.IsAbs(dir) {
				dir = filepath.Join(projectAbs, dir)
			}
			keep.outsideSources = append(keep.outsideSources, resolveImportSourceExisting(dir))
		}
	}
	for _, t := range allTargets {
		for _, a := range adapters.NativeArtifactsFor(t.Name, cfg) {
			tool(a.Location)
			add(a.Location)
		}
	}
	add(cfg.Gitignore.Path)
	for _, dir := range ruleScopeDirs(projectAbs, cfg) {
		add(dir)
	}
	keep.paths = slices.Sorted(maps.Keys(paths))
	named := map[string]bool{}
	for _, p := range importNamedPaths(cfg) {
		if p = clean(p); p != "" {
			named[p] = true
		}
	}
	keep.named = slices.Sorted(maps.Keys(named))
	return keep
}

// ruleScopeDirs lists the folders a rule may scope its output to: each
// folder below a rules folder and each frontmatter `scope`. The sync pass
// writes there, so a folder link on the way is held as a copy. Extra
// names only cost a copy; files that are not regular are not opened.
func ruleScopeDirs(project string, cfg *config.Config) []string {
	roots := []string{
		filepath.Join(project, config.SourceBaseDir, "rules"),
		filepath.Join(project, config.SourceBaseDir, "local", "rules"),
	}
	if dir := cfg.Sources.Rules; dir != "" {
		if !filepath.IsAbs(dir) {
			dir = filepath.Join(project, dir)
		}
		roots = append(roots, dir)
	}
	var out []string
	for _, root := range roots {
		// A rules folder may itself be a link, which WalkDir does not enter.
		if resolved, err := filepath.EvalSymlinks(root); err == nil {
			root = resolved
		}
		_ = filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				return nil //nolint:nilerr // an unreadable folder names no scope
			}
			if d.IsDir() {
				if rel, err := filepath.Rel(root, path); err == nil && rel != "." {
					out = append(out, rel)
				}
				return nil
			}
			if !d.Type().IsRegular() || !strings.HasSuffix(d.Name(), ".md") {
				return nil
			}
			data, err := projectfs.ReadRegularFile(path, 1<<20)
			if err != nil {
				return nil //nolint:nilerr // an unreadable rule names no scope
			}
			if _, meta, _, err := spec.SplitFrontmatter(data); err == nil {
				out = append(out, scopeFolders(meta)...)
				// A target's own block (x-codex and the like) may scope
				// the rule for that target.
				for key, v := range meta {
					if block, ok := v.(map[string]any); ok && strings.HasPrefix(key, "x-") {
						out = append(out, scopeFolders(block)...)
					}
				}
			}
			return nil
		})
	}
	return out
}

// scopeFolders lists the folders meta's `scope`, `paths` and `globs`
// name.
func scopeFolders(meta map[string]any) []string {
	var out []string
	if scope, ok := meta["scope"].(string); ok {
		out = append(out, scope)
	}
	for _, key := range []string{"paths", "globs"} {
		out = append(out, globFolders(meta[key])...)
	}
	return out
}

// globFolders lists, for each pattern in v (one string or a list), the
// folders before its first wildcard: a sync pass may write a nested
// instruction file there.
func globFolders(v any) []string {
	var patterns []string
	switch v := v.(type) {
	case string:
		patterns = strings.Split(v, ",")
	case []any:
		for _, p := range v {
			if p, ok := p.(string); ok {
				patterns = append(patterns, p)
			}
		}
	}
	var out []string
	for _, p := range patterns {
		p = strings.TrimSpace(p)
		if i := strings.IndexAny(p, "*?[{"); i >= 0 {
			p = p[:i]
		}
		if dir := path.Dir(strings.TrimPrefix(p+"x", "/")); dir != "." {
			out = append(out, dir)
		}
	}
	return out
}

// importNamedPaths lists the paths the importers open by name. An
// importer path missing here plans nothing in a preview whose folder
// the user can enter but not list.
func importNamedPaths(cfg *config.Config) []string {
	var out []string
	for _, markers := range targetMarkers {
		out = append(out, markers...)
	}
	for _, files := range importInputFiles {
		out = append(out, files(cfg)...)
	}
	for _, env := range environmentSourceFiles {
		out = append(out, env.path)
	}
	for file := range mcpFileImporters {
		out = append(out, file)
	}
	for tool, helpers := range helperFilesByTool {
		for _, h := range helpers {
			out = append(out, filepath.Join("."+tool, h.basename))
		}
	}
	for _, tool := range []string{"claude", "codebuddy", "codex", "gemini", "kimi", "qwen", "vibe"} {
		out = append(out, filepath.Join("."+tool, "hooks"))
	}
	out = append(out, copilotMainFile, copilotInstructionsDir, copilotAgentsDir, copilotChatmodesDir,
		copilotHooksDir, copilotSettingsFile, copilotPromptsDir)
	out = append(out, copilotSkillsDirs...)
	out = append(out, cursorSkillsDirs...)
	out = append(out, clineSkillsDirs...)
	out = append(out, codexSkillsDirs...)
	out = append(out, factorySkillDirs...)
	out = append(out, openhandsLegacySkillDirs...)
	out = append(out, windsurfSkillsDirs...)
	out = append(out, warpSkillsDirs...)
	out = append(out, junieAgentsDirs...)
	out = append(out, antigravityMainFiles...)
	out = append(out, antigravityRulesDirs...)
	out = append(out, clineRulesDirs...)
	out = append(out, codexAgentDirs...)
	out = append(out, windsurfRulesDirs...)
	return append(out,
		ampCommandsDir, ampSkillsDir, ampSettingsFile, crushSkillsDir, gooseSkillsDir, goosePluginsDir, gooseHintsFile,
		openhandsAgentsDir, openhandsSkillsDir, zedMainFile, windsurfAgentsDir, clineAgentsDir, codexExecPoliciesFile, codexConfigTOML,
		continueRulesDir, continueMCPServersDir, continueSkillsDir,
		gooseAgentsDir, gooseReviewFile,
		factoryDroidsDir, factoryCommandsDir, factoryHooksFile, factoryLegacyHooksFile, factorySettingsFile,
		geminiCommandsDir, geminiSettings, geminiAgentsDir, filepath.Join(".gemini", "skills"),
		junieEntryPointFile, junieLegacyRulesDir, junieSkillsDir, junieCommandsDir, junieConfigFile,
		kiroSteeringDir, kiroAgentsDir, kiroSkillsDir, kiroCommandsDir,
		openhandsHooksFile, openhandsSetupFile,
		qoderRulesDir, qoderAgentsDir, qoderSkillsDir, qoderCommandsDir, qoderSettingsFile,
		opencodeLegacyEntryPointFile, opencodeAgentsDir, opencodeSkillsDir, opencodeCommandsDir,
		opencodeLegacyAgentsDir, opencodeLegacyCommandsDir,
		traeRulesDir, traeAgentsDir, traeSkillsDir, traeCommandsDir,
		warpWorkflowsDir, zedTasksFile, zedSettings,
		filepath.Join(".cursor", "rules"), filepath.Join(".cursor", "agents"), filepath.Join(".cursor", "commands"),
		filepath.Join(".qwen", "agents"), filepath.Join(".qwen", "commands"),
		filepath.Join(".augment", "agents"), filepath.Join(".augment", "settings.json"),
		filepath.Join(".devin", "config.json"), filepath.Join(".agent", "skills"),
		filepath.Join(".vibe", "hooks.toml"),
	)
}

// Directory identities share future writes; visited bounds link traversal.
type previewCopier struct {
	root         string
	dstRoot      string
	tree         importTree
	keep         previewKeep
	visited      map[string]bool
	detached     bool
	outside      bool
	outsideFiles map[string]bool
	excluded     []string
	retainedDirs []string
	nested       map[string]bool
	links        map[string]bool
	// lockedDirs holds the copy folders lockListedDir has held.
	lockedDirs map[string]bool
	// held maps each folder linkToLockedFolder fills to its link's path,
	// slash-form and relative to the copy.
	held       map[string]string
	files      map[previewFileKey][]previewCopiedFile
	dirs       previewDirectoryCopies
	sourceCopy bool
	modes      *previewModes
	// base is the project path of the folder copyDir starts at, when a
	// walk starts below the project root.
	base string
}

type previewDirectoryCopies map[string]string

func newImportSourceAlias(parent, target string) (string, error) {
	target = resolveImportSourceExisting(target)
	if err := os.MkdirAll(target, 0o700); err != nil {
		return "", adapters.TargetError(target, err)
	}
	alias, err := os.MkdirTemp(parent, "source-")
	if err != nil {
		return "", fmt.Errorf("create source preview alias: %w", err)
	}
	if err := os.Remove(alias); err != nil {
		return "", fmt.Errorf("%s: %w", alias, err)
	}
	if err := createImportSourceAlias(target, alias); err != nil {
		return "", err
	}
	return alias, nil
}

func (dirs previewDirectoryCopies) shadow(path string) (string, bool) {
	for root := path; ; root = filepath.Dir(root) {
		if copied, ok := dirs[root]; ok {
			rel, inside := filealias.PathBelow(root, path)
			return filepath.Join(copied, rel), inside
		}
		if filepath.Dir(root) == root {
			return "", false
		}
	}
}

type previewFileKey struct {
	size     int64
	modified int64
}

type previewCopiedFile struct {
	path string
	info os.FileInfo
}

func (c previewCopier) copyDir(from, to string) error {
	return filepath.WalkDir(from, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			if c.skipsSourceReadError(path, err) {
				if d != nil && d.IsDir() {
					return filepath.SkipDir
				}
				return nil
			}
			if locksPreviewCopy && d != nil && d.IsDir() && errors.Is(err, fs.ErrPermission) && !c.sourceCopy {
				return c.lockDir(from, to, path, d)
			}
			return err
		}
		if d.IsDir() && slices.Contains(c.retainedDirs, path) {
			return filepath.SkipDir
		}
		if c.excludes(path) {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		rel, err := filepath.Rel(from, path)
		if err != nil {
			return err
		}
		target := filepath.Join(to, rel)
		if target == filepath.Join(c.dstRoot, defaultBaseDir, projectLockName) {
			return c.copyLockFile(path, target, d)
		}
		if d.Name() == ".git" && path != from {
			// As importTree.isRepo does, a `.git` entry counts only when
			// it can be looked up: in a folder the user can list but not
			// enter, the project's walks do not see a repository.
			if _, err := os.Lstat(path); err == nil {
				c.noteNested(filepath.Dir(target))
			}
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		info, err := d.Info()
		if err != nil {
			if c.skipsSourceReadError(path, err) {
				return nil
			}
			if locksPreviewCopy && errors.Is(err, fs.ErrPermission) && !c.sourceCopy && rel != "." {
				return c.lockListedDir(filepath.Dir(path), filepath.Dir(target))
			}
			return fmt.Errorf("%s: %w", path, err)
		}
		switch {
		case d.Type()&fs.ModeSymlink != 0 || importSourceDirectoryLink(info):
			return c.copySymlink(path, target, info)
		case d.IsDir():
			if rel == "." {
				c.dirs[path] = target
				c.modes.keepDir(target, info.Mode().Perm())
				return nil
			}
			if (c.detached && isPackagesDir(d.Name())) || (!c.detached && c.leavesOut(filepath.ToSlash(filepath.Join(c.base, rel)))) {
				return filepath.SkipDir
			}
			if copied, ok := c.dirs[path]; ok && copied != target {
				if c.outside {
					c.noteOutside(target)
				}
				if err := createImportSourceAlias(copied, target); err != nil {
					return err
				}
				return filepath.SkipDir
			}
			if err := os.MkdirAll(target, info.Mode().Perm()|0o700); err != nil {
				return adapters.TargetError(target, err)
			}
			c.modes.keepDir(target, info.Mode().Perm())
			c.dirs[path] = target
			return nil
		case d.Type().IsRegular():
			if c.outside {
				c.noteOutside(target)
			}
			return c.copyFile(path, target, info)
		case waitsOnOpen(d.Type()):
			// A pipe outside the project stands as a link to nothing, which
			// a read refuses as the import refuses the pipe, and which no
			// open waits on.
			if c.outside {
				c.noteOutside(target)
				return c.linkToNothingIn(previewNotAFileDir, path, target)
			}
			return makePreviewPipe(target)
		}
		return nil
	})
}

func (c previewCopier) copyFile(from, to string, info os.FileInfo) error {
	key := previewFileKey{size: info.Size(), modified: info.ModTime().UnixNano()}
	for _, copied := range c.files[key] {
		if os.SameFile(info, copied.info) {
			if err := os.Link(copied.path, to); err != nil {
				return fmt.Errorf("link %s: %w", to, err)
			}
			return nil
		}
	}
	if err := copyPreviewFile(from, to, info.Mode().Perm()); err != nil {
		if errors.Is(err, errPreviewNotAFile) {
			return c.linkToNothingIn(previewNotAFileDir, from, to)
		}
		if c.skipsSourceReadError(from, err) {
			return nil
		}
		if pathErr, ok := errors.AsType[*os.PathError](err); ok && locksPreviewCopy && !c.sourceCopy && pathErr.Path == from && errors.Is(err, fs.ErrPermission) {
			return lockedPreviewFile(to, info.Mode().Perm())
		}
		return err
	}
	c.files[key] = append(c.files[key], previewCopiedFile{path: to, info: info})
	c.modes.keepFile(to, info.Mode().Perm())
	return nil
}

// locksPreviewCopy is set where a file mode can make a file or folder
// unreadable to its owner, so the copy can hold one that is unreadable
// in the same way. On Windows a mode only sets the read-only flag, and
// the copy stops on an unreadable file as before.
const locksPreviewCopy = runtime.GOOS != "windows"

// lockedPreviewFile puts at to, in place of a file the user cannot read,
// an empty file with the same permissions, less any read permission: an
// access list can deny a read its mode allows. A reader of it in the
// copy then fails as a reader of the file does in the project, and no
// text of it reaches the copy.
func lockedPreviewFile(to string, perm fs.FileMode) error {
	perm &^= 0o444
	f, err := os.OpenFile(to, os.O_WRONLY|os.O_CREATE|os.O_EXCL, perm)
	if err != nil {
		return fmt.Errorf("%s: %w", to, err)
	}
	if err := f.Close(); err != nil {
		return fmt.Errorf("%s: %w", to, err)
	}
	if err := os.Chmod(to, perm); err != nil {
		return fmt.Errorf("%s: %w", to, err)
	}
	return nil
}

// lockDir gives the folder the walk from from to to holds at path, which
// the user cannot list, the same permissions in the copy, empty, less
// any read permission, as lockedPreviewFile does. A walk
// of the copy then fails there as a walk of the project does, and one
// that never goes there, as the import's walks never follow a folder
// link, does not fail at all.
func (c previewCopier) lockDir(from, to, path string, d fs.DirEntry) error {
	info, err := d.Info()
	if err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	rel, err := filepath.Rel(from, path)
	if err != nil {
		return err
	}
	target := filepath.Join(to, rel)
	if copied, ok := c.dirs[path]; !ok || copied != target {
		return filepath.SkipDir
	}
	if err := c.copyNamedEntries(path, target, filepath.Join(c.base, rel)); err != nil {
		return err
	}
	locked := info.Mode().Perm() &^ 0o444
	if err := os.Chmod(target, locked); err != nil {
		return adapters.TargetError(target, err)
	}
	c.modes.lock(target, locked)
	return filepath.SkipDir
}

// copyNamedEntries copies into to the files of dir, a folder the user
// may enter but not list, that an importer opens by name: a skill's
// SKILL.md, the project's config and AGENTS.md, each kept path directly
// in dir, and the folder in dir on the way to each named path. A reader of one in the copy then finds it, and a walk
// of dir fails, as in the project.
func (c previewCopier) copyNamedEntries(dir, to, rel string) error {
	names := []string{"SKILL.md"}
	prefix := filepath.ToSlash(rel) + "/"
	if rel == "." {
		prefix = ""
	}
	if dir == c.root {
		names = append(names, config.ConfigFileName, config.LegacyConfigFileName, config.LocalOverrideFileName, "AGENTS.md")
	}
	for _, p := range c.keep.paths {
		if name, ok := strings.CutPrefix(p, prefix); ok && name != "" && !strings.Contains(name, "/") && !slices.Contains(names, name) {
			names = append(names, name)
		}
	}
	// A path opened by name further down needs the folder on its way.
	for _, p := range c.keep.named {
		if name, ok := strings.CutPrefix(p, prefix); ok && name != "" {
			if name = firstSegment(name); !slices.Contains(names, name) {
				names = append(names, name)
			}
		}
	}
	for _, name := range names {
		path := filepath.Join(dir, name)
		info, err := os.Lstat(path)
		if err != nil {
			continue
		}
		target := filepath.Join(to, name)
		switch {
		case info.Mode()&fs.ModeSymlink != 0:
			err = c.copySymlink(path, target, info)
		case info.Mode().IsRegular():
			err = c.copyFile(path, target, info)
		case waitsOnOpen(info.Mode()) && !c.outside:
			err = makePreviewPipe(target)
		case info.IsDir():
			err = c.copyNamedDir(path, target, filepath.Join(rel, name), info)
		}
		if err != nil {
			return err
		}
	}
	return nil
}

// copyNamedDir copies the folder path, found by name in a folder that
// does not list, to target, as the walk would have: rel is its path in
// the project, so the walk leaves out what it leaves out there.
func (c previewCopier) copyNamedDir(path, target, rel string, info fs.FileInfo) error {
	if _, copied := c.dirs[path]; copied || c.excludes(path) || (!c.detached && c.leavesOut(filepath.ToSlash(rel))) {
		return nil
	}
	if err := os.MkdirAll(target, info.Mode().Perm()|0o700); err != nil {
		return adapters.TargetError(target, err)
	}
	sub := c
	sub.base = rel
	return sub.copyDir(path, target)
}

// copyLockFile gives the copy an empty lock file with the project's
// mode, so a lock taken in the copy opens a file as the real one does.
// The lock file is not read: on Windows a held lock refuses reads.
func (c previewCopier) copyLockFile(path, target string, d fs.DirEntry) error {
	if !d.Type().IsRegular() {
		return nil
	}
	info, err := os.Lstat(path)
	if err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	if err := os.WriteFile(target, nil, 0o600); err != nil {
		return adapters.TargetError(target, err)
	}
	// The lock opens its file to read and write.
	if perm := info.Mode().Perm(); perm&0o600 != 0o600 {
		c.modes.keep(target, perm)
	}
	return nil
}

// lockListedDir gives the copy at to of dir, a folder the user can list
// but not enter, its entries by name and kind, empty, and dir's own
// permissions less any search permission. A walk of the copy then lists the same names and fails on
// opening one as a walk of the project does. It skips the rest of dir.
func (c previewCopier) lockListedDir(dir, to string) error {
	// A later entry of dir, after a folder entry whose skip covers only
	// that folder, finds dir already held.
	if c.lockedDirs[to] {
		return filepath.SkipDir
	}
	info, err := os.Lstat(dir)
	if err != nil {
		return fmt.Errorf("%s: %w", dir, err)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return fmt.Errorf("%s: %w", dir, err)
	}
	for _, e := range entries {
		at := filepath.Join(to, e.Name())
		if _, err := os.Lstat(at); err == nil {
			continue
		}
		switch {
		case e.Type()&fs.ModeSymlink != 0:
			err = c.linkToNothing(filepath.Join(dir, e.Name()), at)
		case e.IsDir():
			err = os.Mkdir(at, 0o700)
		case e.Type().IsRegular():
			err = lockedPreviewFile(at, 0o600)
		}
		if err != nil {
			return err
		}
	}
	locked := info.Mode().Perm() &^ 0o111
	if err := os.Chmod(to, locked); err != nil {
		return adapters.TargetError(to, err)
	}
	c.modes.lock(to, locked)
	c.lockedDirs[to] = true
	return filepath.SkipDir
}

func (c previewCopier) skipsSourceReadError(path string, err error) bool {
	var pathErr *os.PathError
	return c.sourceCopy && errors.Is(err, fs.ErrPermission) && errors.As(err, &pathErr) && pathErr.Path == path
}

// leavesOut reports whether the copy skips the project directory rel:
// what the import walks skip (see importTree). A kept path, the
// directories on the way to it, and a tool folder at any depth stay
// even when git ignores them; inside one, only node_modules and nested
// repositories are left out.
func (c previewCopier) leavesOut(rel string) bool {
	segs := strings.Split(rel, "/")
	name := segs[len(segs)-1]
	if isPackagesDir(name) {
		return true
	}
	if c.keep.toolDirs[name] {
		return false
	}
	for _, k := range c.keep.paths {
		if rel == k || strings.HasPrefix(k, rel+"/") {
			return false
		}
	}
	inKept := slices.ContainsFunc(c.keep.paths, func(k string) bool { return strings.HasPrefix(rel, k+"/") })
	if inKept || slices.ContainsFunc(segs[:len(segs)-1], func(s string) bool { return c.keep.toolDirs[s] }) {
		return c.tree.isRepo(rel) && !c.walkedInFull(rel, segs)
	}
	return c.tree.skipsDir(rel)
}

// walkedInFull reports whether an importer or sync walks the folder rel
// in full: below a spec folder, below a kept folder under the top level,
// or a skills or rules folder right in a tool folder, or that folder
// itself. It walks a Git clone there too and leaves out only its history.
// A clone elsewhere in a tool folder, such as a worktree, is no source.
func (c previewCopier) walkedInFull(rel string, segs []string) bool {
	if slices.ContainsFunc(c.keep.specDirs, func(k string) bool { return strings.HasPrefix(rel, k+"/") }) {
		return true
	}
	if slices.ContainsFunc(c.keep.paths, func(k string) bool { return strings.Contains(k, "/") && strings.HasPrefix(rel, k+"/") }) {
		return true
	}
	tool := slices.IndexFunc(segs, func(s string) bool { return c.keep.toolDirs[s] })
	if tool < 0 || tool+1 >= len(segs) {
		return false
	}
	source := segs[tool+1]
	return strings.EqualFold(source, "skills") || strings.EqualFold(source, "rules")
}

func (c previewCopier) noteNested(dir string) {
	if c.detached {
		return
	}
	if rel, err := filepath.Rel(c.dstRoot, dir); err == nil && rel != "." {
		c.nested[filepath.ToSlash(rel)] = true
	}
}

func (c previewCopier) noteOutside(target string) {
	if rel, err := filepath.Rel(c.dstRoot, target); err == nil {
		c.outsideFiles[rel] = true
	}
}

// copySymlink rebases links into the shadow tree and shares copied directories.
func (c previewCopier) copySymlink(link, target string, original fs.FileInfo) error {
	resolved, err := config.ResolveSourceAlias(link)
	if err != nil {
		return c.copyDanglingLink(link, target)
	}
	if c.excludes(resolved) {
		return nil
	}
	info, err := os.Stat(resolved)
	if err != nil {
		if c.skipsSourceReadError(resolved, err) {
			return nil
		}
		return fmt.Errorf("%s: %w", link, err)
	}
	inside, below := filealias.PathBelow(c.root, resolved)
	outside := !below
	if !outside && !c.targetLeftOut(filepath.ToSlash(inside), info.IsDir()) {
		shadowTarget := filepath.Join(c.dstRoot, inside)
		if info.IsDir() {
			if original.Mode()&fs.ModeSymlink == 0 {
				return createImportSourceAlias(shadowTarget, target)
			}
			// On Windows os.Symlink needs an existing target to create a directory link.
			if runtime.GOOS == "windows" {
				if err := os.MkdirAll(shadowTarget, info.Mode().Perm()|0o700); err != nil {
					return adapters.TargetError(shadowTarget, err)
				}
			}
		}
		rel, err := filepath.Rel(filepath.Dir(target), shadowTarget)
		if err != nil {
			return fmt.Errorf("%s: %w", link, err)
		}
		return os.Symlink(rel, target)
	}
	if !info.IsDir() {
		if outside {
			c.noteOutside(target)
		}
		if waitsOnOpen(info.Mode()) {
			return c.linkToNothingIn(previewNotAFileDir, link, target)
		}
		return c.copyFile(resolved, target, info)
	}
	// No run writes into the device folder or the process tree, and a
	// walk of either fails or never ends, so wherever such a link sits it
	// leads to the folder itself.
	if !c.sourceCopy && deviceFolder(resolved) {
		if linked, err := c.linkToRealFolder(resolved, target, outside, original); linked || err != nil {
			return err
		}
	}
	if !c.detached && !c.sourceCopy {
		if rel, err := filepath.Rel(c.dstRoot, target); err == nil && !c.writtenThrough(filepath.ToSlash(rel), resolved) {
			if linked, err := c.linkToRealFolder(resolved, target, outside, original); linked || err != nil {
				return err
			}
		}
	}
	c.noteLink(target)
	if copied, ok := c.dirs[resolved]; ok {
		if outside {
			c.noteOutside(target)
		}
		return createImportSourceAlias(copied, target)
	}
	if c.detached {
		if c.visited[resolved] {
			return nil
		}
		c.visited[resolved] = true
	} else {
		c.visited = map[string]bool{resolved: true}
	}
	if !c.sourceCopy && (!c.detached || locksPreviewCopy && folderCannotWalk(resolved)) {
		return c.linkToLockedFolder(resolved, target, info, outside, original)
	}
	if err := os.Mkdir(target, info.Mode().Perm()|0o700); err != nil {
		return adapters.TargetError(target, err)
	}
	c.modes.keepDir(target, info.Mode().Perm())
	if outside {
		c.noteOutside(target)
	}
	c.detached, c.outside = true, c.outside || outside
	return c.copyDir(resolved, target)
}

// noteLink records that the copy holds a folder at target in place of a
// folder link of the project: one leading outside the project, or to a
// folder the copy leaves out at its own place. The walks of the copy
// then leave that folder out, as the walks of the project do not follow
// the link (see importTree). An importer still opens a path through it
// by name.
func (c previewCopier) noteLink(target string) {
	if c.links == nil {
		return
	}
	if rel, err := filepath.Rel(c.dstRoot, target); err == nil {
		c.links[filepath.ToSlash(rel)] = true
	}
}

// copyDanglingLink keeps a link that points at nothing as a link that
// points at nothing in the copy, so a name it takes, such as a backup
// name a sync claims exclusively, is taken there too. A relative target
// that stays in the copy is kept as written; any other points at a name
// in the copy that holds nothing, so no write through it leaves the copy.
func (c previewCopier) copyDanglingLink(link, target string) error {
	raw, err := os.Readlink(link)
	if err != nil {
		if c.skipsSourceReadError(link, err) {
			return nil
		}
		return fmt.Errorf("%s: %w", link, err)
	}
	if into, ok := c.danglingEndInCopy(link, target); ok {
		raw = into
	} else if filepath.IsAbs(raw) {
		return c.linkToNothing(link, target)
	} else if _, inside := filealias.PathBelow(c.dstRoot, filepath.Join(filepath.Dir(target), raw)); !inside {
		return c.linkToNothing(link, target)
	}
	if err := os.Symlink(raw, target); err != nil {
		return fmt.Errorf("%s: %w", target, err)
	}
	return nil
}

// danglingEndInCopy returns the link the copy holds at target for link, a
// dangling link in the project: one to the same place in the copy when
// the file a write through link creates lies in the project, as the
// write follows it.
func (c previewCopier) danglingEndInCopy(link, target string) (string, bool) {
	end, err := atomicfile.Target(link)
	if err != nil {
		return "", false
	}
	root := c.root
	if real, err := filepath.EvalSymlinks(root); err == nil {
		root = real
	}
	rel, inside := filealias.PathBelow(root, end)
	if !inside || rel == "." {
		return "", false
	}
	into, err := filepath.Rel(filepath.Dir(target), filepath.Join(c.dstRoot, rel))
	return into, err == nil
}

// linkToNothing puts at target, in place of the project entry at from, a
// link to a name in the copy that holds nothing. No write through it
// leaves the copy, and a read of it finds nothing, so the copy never
// opens what from leads to.
// previewNotAFileDir is the missing folder a link to nothing in the copy
// points into when it stands for a pipe, socket or device the copy does
// not hold. The other links to nothing point into the folder
// linkToNothing names.
const previewNotAFileDir = ".agnostic-ai-preview-not-a-file"

func (c previewCopier) linkToNothing(from, target string) error {
	return c.linkToNothingIn(".agnostic-ai-preview-dangling", from, target)
}

func (c previewCopier) linkToNothingIn(missing, from, target string) error {
	dangling, err := filepath.Rel(filepath.Dir(target), filepath.Join(c.dstRoot, missing, filepath.Base(target)))
	if err != nil {
		return fmt.Errorf("%s: %w", from, err)
	}
	if err := os.Symlink(dangling, target); err != nil {
		return fmt.Errorf("%s: %w", target, err)
	}
	return nil
}

// waitsOnOpen reports whether a file of mode is a pipe, a socket or a
// device: opening a pipe waits for a writer, a socket does not open, and
// a device such as /dev/zero reads without end. The copy holds none of
// them, as projectfs.ReadLinkedFile reads none. A Windows reparse point
// that is no link reports as irregular, yet it reads, so only these
// kinds count.
func waitsOnOpen(mode fs.FileMode) bool {
	return mode&(fs.ModeNamedPipe|fs.ModeSocket|fs.ModeDevice|fs.ModeCharDevice) != 0
}

// targetLeftOut reports whether the copy leaves out the project path rel
// a link points at, or a directory above it.
func (c previewCopier) targetLeftOut(rel string, isDir bool) bool {
	dir := rel
	if !isDir {
		dir = path.Dir(rel)
	}
	if dir == "." {
		return false
	}
	segs := strings.Split(dir, "/")
	for i := range segs {
		if c.leavesOut(strings.Join(segs[:i+1], "/")) {
			return true
		}
	}
	return false
}

// errPreviewNotAFile reports that what copyPreviewFile opened turned out
// to be a pipe, a socket or a device.
var errPreviewNotAFile = errors.New("it is a pipe or a device, not a file")

// copyPreviewFile copies the regular file from. The caller checked its
// kind; it is opened so a pipe swapped in since does not wait for a
// writer (see previewReadFlags), and checked again once open, so it is
// read only when it is still no pipe, socket or device. A socket swapped
// in fails the open itself, so a failed open checks the kind too.
func copyPreviewFile(from, to string, perm fs.FileMode) error {
	f, err := os.OpenFile(from, previewReadFlags, 0)
	if err != nil {
		if info, statErr := os.Stat(from); statErr == nil && waitsOnOpen(info.Mode()) {
			return fmt.Errorf("%s: %w", from, errPreviewNotAFile)
		}
		return fmt.Errorf("%s: %w", from, err)
	}
	defer func() { _ = f.Close() }()
	info, err := f.Stat()
	if err != nil {
		return fmt.Errorf("%s: %w", from, err)
	}
	if waitsOnOpen(info.Mode()) {
		return fmt.Errorf("%s: %w", from, errPreviewNotAFile)
	}
	// Fd puts the file back in blocking mode, so a file system that
	// answers a non-blocking read with EAGAIN is read in full.
	_ = f.Fd()
	data, err := io.ReadAll(f)
	if err != nil {
		return fmt.Errorf("%s: %w", from, err)
	}
	if err := os.WriteFile(to, data, perm|0o200); err != nil {
		return fmt.Errorf("%s: %w", to, err)
	}
	return nil
}

// removeImportPreviewDir deletes a preview copy. It refuses any path that
// is not a prefixed directory directly under the system temp dir, so a
// bad value can never widen the delete.
func removeImportPreviewDir(dir string) {
	tmp := filepath.Clean(os.TempDir())
	if dir == "" || filepath.Dir(filepath.Clean(dir)) != tmp ||
		!strings.HasPrefix(filepath.Base(dir), importPreviewDirPrefix) {
		return
	}
	// The copy can hold folders its owner cannot list or enter (see
	// lockDir), and a run can write into one. Open them up first; the
	// walk follows no link, so nothing outside the copy changes.
	_ = filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err == nil && d.IsDir() {
			_ = os.Chmod(path, 0o700)
		}
		return nil
	})
	_ = os.RemoveAll(dir)
}

func (c previewCopier) excludes(path string) bool {
	return slices.ContainsFunc(c.excluded, func(base string) bool {
		_, inside := filealias.PathBelow(base, path)
		return inside
	})
}

// folderCannotWalk reports whether the user cannot walk dir: it does not
// list, or it lists a folder it does not let the user enter.
func folderCannotWalk(dir string) bool {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return errors.Is(err, fs.ErrPermission)
	}
	for _, e := range entries {
		if e.IsDir() {
			_, err := os.Lstat(filepath.Join(dir, e.Name()))
			return errors.Is(err, fs.ErrPermission)
		}
	}
	return false
}

// deviceFolder reports whether dir, a resolved path, is the system's
// device folder, its list of open files (/dev/fd, which Linux keeps under
// /proc) or the process tree: folders no run writes into, whose walk
// fails or never ends. Writable folders under /dev, such as /dev/shm,
// are left out.
func deviceFolder(dir string) bool {
	dir = filepath.ToSlash(dir)
	return dir == "/dev" || dir == "/dev/fd" || strings.HasPrefix(dir, "/dev/fd/") ||
		dir == "/proc" || strings.HasPrefix(dir, "/proc/")
}

// previewLockedFoldersDir holds the copies of folders that a link of the
// project leads to inside the project, at a place the copy leaves out.
const previewLockedFoldersDir = ".agnostic-ai-preview-locked-folders"

// previewLinkedFoldersDir holds, beside the copy in its temporary
// folder, the copies of folders that a link leads to outside the
// project.
const previewLinkedFoldersDir = ".agnostic-ai-preview-linked-folders"

// writtenThrough reports whether a run may write through a folder link
// at rel, a path in the copy, that leads to resolved: it sits in, above
// or below a spec folder, a source folder, a tool folder or a path the
// config names, or leads in or above a source folder outside the
// project. The copy
// holds such a link as a link to a copy of its folder, which the run may
// write. Any other folder link leads to the folder itself, which no
// write in the copy may reach (see atomicfile.NewWriter).
func (c previewCopier) writtenThrough(rel, resolved string) bool {
	for _, source := range c.keep.outsideSources {
		if _, in := filealias.PathBelow(source, resolved); in {
			return true
		}
		if _, in := filealias.PathBelow(resolved, source); in {
			return true
		}
	}
	for _, seg := range strings.Split(rel, "/") {
		if c.keep.toolDirs[seg] || strings.EqualFold(seg, defaultBaseDir) {
			return true
		}
		for dir := range c.keep.toolDirs {
			if strings.EqualFold(seg, dir) {
				return true
			}
		}
	}
	// Letter case is ignored, as a disk that ignores it may spell the
	// link unlike the config; a needless copy costs only time.
	rel = strings.ToLower(rel)
	related := func(k string) bool {
		k = strings.ToLower(k)
		return k == rel || strings.HasPrefix(k, rel+"/") || strings.HasPrefix(rel, k+"/")
	}
	return slices.ContainsFunc(c.keep.specDirs, related) || slices.ContainsFunc(c.keep.paths, related)
}

// linkToRealFolder keeps a folder link no run writes through as a link
// to the folder it leads to, so the copy holds nothing of it: each walk
// of the copy passes the link by as the walk of the project does, and an
// importer that opens a path through it reads what the import reads.
func (c previewCopier) linkToRealFolder(resolved, target string, outside bool, original fs.FileInfo) (bool, error) {
	if err := linkLikeTheProject(resolved, target, original); err != nil {
		// Without the symlink right Windows copies the folder, as before.
		if symlinkNeedsRight(err) {
			return false, nil
		}
		return false, err
	}
	c.noteLink(target)
	if outside {
		c.noteOutside(target)
	}
	return true, nil
}

// linkLikeTheProject makes alias a link to dir of the kind the project's
// link is, original being its Lstat: a Windows junction, which needs no
// right, for a junction, and a symlink otherwise, so the importers see
// the type they see in the project (Go reports a junction as irregular,
// not as a link).
func linkLikeTheProject(dir, alias string, original fs.FileInfo) error {
	if runtime.GOOS == "windows" && original.Mode()&fs.ModeSymlink == 0 {
		return createImportSourceAlias(dir, alias)
	}
	to, err := filepath.Rel(filepath.Dir(alias), dir)
	if err != nil {
		to = dir
	}
	if err := os.Symlink(to, alias); err != nil {
		return fmt.Errorf("%s: %w", alias, err)
	}
	return nil
}

// linkToLockedFolder keeps a folder link a run may write through as a
// link in the copy, to a copy of its folder: the project's walks list the
// link and never enter it, so a folder in its place would be walked
// where the import passes it by, and a folder that fails on a walk would
// stop the preview where the import does not. The copy stands at a name
// of its own, inside the copy when the link leads into the project and
// beside it otherwise, so a check of where a path lands answers as in
// the project, locked as the walk of the project finds it; an importer
// still opens a path through the link by name.
func (c previewCopier) linkToLockedFolder(resolved, target string, info fs.FileInfo, outside bool, original fs.FileInfo) error {
	parent := filepath.Join(c.dstRoot, previewLockedFoldersDir)
	if outside {
		// The copy stands at <temp folder>/<project name>.
		parent = filepath.Join(filepath.Dir(c.dstRoot), previewLinkedFoldersDir)
	}
	if err := os.MkdirAll(parent, 0o755); err != nil {
		return adapters.TargetError(parent, err)
	}
	holder, err := os.MkdirTemp(parent, "folder-")
	if err != nil {
		return adapters.TargetError(parent, err)
	}
	if rel, err := filepath.Rel(c.dstRoot, target); err == nil && c.held != nil {
		c.held[holder] = filepath.ToSlash(rel)
	}
	if err := os.Chmod(holder, info.Mode().Perm()|0o700); err != nil {
		return adapters.TargetError(holder, err)
	}
	c.modes.keepDir(holder, info.Mode().Perm())
	c.noteLink(holder)
	if outside {
		c.noteOutside(holder)
		c.noteOutside(target)
	}
	c.detached, c.outside = true, c.outside || outside
	if err := c.copyDir(resolved, holder); err != nil {
		return err
	}
	err = linkLikeTheProject(holder, target, original)
	if symlinkNeedsRight(err) {
		// Without the symlink right Windows holds the copy in place of
		// the link, as before.
		if err := os.Rename(holder, target); err != nil {
			return adapters.TargetError(target, err)
		}
		return nil
	}
	return err
}
