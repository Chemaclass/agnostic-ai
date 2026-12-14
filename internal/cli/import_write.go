package cli

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
	"os/signal"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"syscall"

	"github.com/chemaclass/agnostic-ai/internal/adapters"
	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/english"
	"github.com/chemaclass/agnostic-ai/internal/filealias"
	"github.com/chemaclass/agnostic-ai/internal/projectfs"
	"github.com/chemaclass/agnostic-ai/internal/runout"
	"github.com/chemaclass/agnostic-ai/internal/spec"
)

type importRunOutput = runout.Output[*adapters.Notes]

type importer struct {
	files  projectfs.Access
	run    *importRun
	scope  *importSourceScope
	guards *importGuardScope
	tree   *importTree
	merge  bool
}

type importGuardScope struct {
	view       *importViewGuard
	local      *localImportGuard
	writeRoots []string
}

func (im importer) guardScope() importGuardScope {
	if im.guards == nil {
		return importGuardScope{}
	}
	return *im.guards
}

func (im importer) withGuardScope(guards importGuardScope) importer {
	im.guards = &guards
	return im
}

type importRun struct {
	host        importHost
	recorder    *importRecorder
	transaction *importTransaction
	summaries   *importSummaryHold
	out         importRunOutput
	nextSteps   *importNextSteps
	// stdout and stderr take what the importers print outside the run's
	// log. A run that holds its output points them at its hold.
	stdout, stderr io.Writer
}

// nextSteps is the run's next steps value. Without one it reads as all
// false, and what it records is dropped.
func (im importer) nextSteps() *importNextSteps {
	if im.run == nil || im.run.nextSteps == nil {
		return &importNextSteps{}
	}
	return im.run.nextSteps
}

// streams returns where the importers print outside the run's log: the
// run's own streams, or the process's when the run has none.
func (im importer) streams() (stdout, stderr io.Writer) {
	if im.run != nil && im.run.stdout != nil {
		return im.run.stdout, im.run.stderr
	}
	return importProcessStreams()
}

func importProcessStreams() (stdout, stderr io.Writer) {
	return os.Stdout, os.Stderr
}

// dirExists is projectfs.DirExists with its warning on the run's stderr.
func (im importer) dirExists(path string) bool {
	_, stderr := im.streams()
	return projectfs.DirExistsWarning(path, stderr)
}

func (im importer) recorder() *importRecorder {
	if im.run == nil {
		return nil
	}
	return im.run.recorder
}

func (im importer) transaction() *importTransaction {
	if im.run == nil {
		return nil
	}
	return im.run.transaction
}

func (im *importer) output() importRunOutput {
	if im.run != nil && im.run.out.Out != nil {
		return im.run.out
	}
	stdout, stderr := importProcessStreams()
	return importRunOutput{Verbosity: runout.LevelDefault, Out: stdout, Err: stderr, Notes: adapters.NewNotes(stderr)}
}

func (im importer) hostForImport() importHost {
	if im.run == nil {
		return missingImportHost{}
	}
	return importHostOrMissing(im.run.host)
}

func (im importer) merging() importer {
	im.merge = true
	return im
}

func (im importer) importWriteFile(path string, data []byte, mode fs.FileMode) error {
	return im.writeImportAs(im.recorder().currentSource(), path, data, mode)
}

func (im importer) readRegular(path string) ([]byte, error) {
	return projectfs.ReadWholeWithAccess(path, im.files)
}

func (im importer) readBounded(path string) ([]byte, error) {
	return projectfs.ReadBoundedWithAccess(path, im.files)
}

type importSourceScope struct {
	target          string
	config          *config.Config
	sources         []string
	all             *importAllEntryPoints
	heldEntryPoints *[]string
	claudeWrites    map[string]bool
	// modelAliases is the id each vendor model alias resolved to at the
	// last sync, by target, from the sync record.
	modelAliases map[string]map[string]string
}

func (im importer) sourceScope() importSourceScope {
	if im.scope == nil {
		return importSourceScope{}
	}
	return *im.scope
}

func (im importer) withSourceScope(scope importSourceScope) importer {
	im.scope = &scope
	return im
}

type importPlannedWrite struct {
	path   string
	source string
	data   []byte
	merge  bool
}

type importRecorder struct {
	order    []string
	writes   []importPlannedWrite
	specDirs []string
	drops    map[string][]string
}

func (r *importRecorder) beginSource(source string) {
	r.order = append(r.order, source)
}

func (r *importRecorder) currentSource() string {
	if r == nil || len(r.order) == 0 {
		return ""
	}
	return r.order[len(r.order)-1]
}

func (r *importRecorder) record(path string, data []byte, source string, merge bool) {
	r.writes = append(r.writes, importPlannedWrite{
		path:   filepath.ToSlash(filepath.Clean(path)),
		source: source,
		data:   bytes.Clone(data),
		merge:  merge,
	})
}

var errImportDataStream = errors.New("refusing a file name with a colon, which Windows stores as a hidden stream of the file before it")

// errImportKeepsOthers marks a run of several sources where one failed
// and another imported: the run keeps what it wrote. It adds nothing to
// the message.
var errImportKeepsOthers = errors.New("")

// namesDataStream is projectfs.NamesDataStream, which tests replace to run
// the Windows refusal on any system.
var namesDataStream = projectfs.NamesDataStream

// importFailedError reports the sources that failed, whose errors were
// already printed. It keeps errImportDataStream reachable through
// errors.Is, so a guarded run puts back what the other sources wrote.
func importFailedError(sources []string, sourceErrs []error) error {
	err := fmt.Errorf("import failed for: %s", strings.Join(sources, ", "))
	if slices.ContainsFunc(sourceErrs, func(e error) bool { return errors.Is(e, errImportDataStream) }) {
		return fmt.Errorf("%w (%w)", err, errImportDataStream)
	}
	return err
}

// refuseDataStreamMCP refuses, before anything is written, an MCP server
// whose spec file at path Windows would store as a hidden stream.
func refuseDataStreamMCP(name, path string) error {
	if !namesDataStream(path) {
		return nil
	}
	return fmt.Errorf("MCP server %q: %s: %w; rename the server", name, path, errImportDataStream)
}

// withoutDataStreamMCPNames leaves out, with a warning naming the home
// config source, each server whose spec file in dir Windows would store
// as a hidden stream, so one such server does not stop the import.
func withoutDataStreamMCPNames(target, source, dir string, servers map[string]any, skip func(target, name, reason string) error) error {
	for _, name := range slices.Sorted(maps.Keys(servers)) {
		if !namesDataStream(filepath.Join(dir, spec.MCPFileName(name))) {
			continue
		}
		delete(servers, name)
		if err := skip(target, name, "left out; "+source+" names it with a colon, which Windows cannot hold in a spec file name; rename the server"); err != nil {
			return fmt.Errorf("write import warning: %w", err)
		}
	}
	return nil
}

func (im importer) restrictImportWrites(root string, sources config.Sources) (importer, error) {
	paths := []string{root}
	for _, source := range sourceDirsByKind(sources) {
		if source != "" {
			paths = append(paths, im.importSourcePath(root, source))
		}
	}
	var roots []string
	for _, path := range paths {
		abs, err := filepath.Abs(path)
		if err != nil {
			var empty importer
			return empty, fmt.Errorf("resolve %s: %w", path, err)
		}
		// Kept as written: importWriteTarget resolves it, in a preview at
		// the folder of the project it stands for, as the copy may hold
		// a link where the project's link leads.
		roots = append(roots, abs)
	}
	guards := im.guardScope()
	guards.writeRoots = roots
	return im.withGuardScope(guards), nil
}

func (im importer) checkImportWritePath(path string) error {
	roots := im.guardScope().writeRoots
	if roots == nil {
		return nil
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		return fmt.Errorf("resolve %s: %w", path, err)
	}
	resolved := importWriteTarget(abs, im.files)
	for _, root := range roots {
		if _, ok := filealias.PathBelow(importWriteTarget(root, im.files), resolved); ok {
			return im.checkImportGitWrite(path, resolved)
		}
	}
	return fmt.Errorf("%s: import destination is outside the project and source directories", path)
}

// checkImportGitWrite refuses a write to path, landing at target, inside
// a Git folder, as the read checks refuse a link into one: a spec folder
// linked into .git would plant files Git runs or reads.
func (im importer) checkImportGitWrite(path, target string) error {
	if !projectfs.InGitFolder(importWriteTarget(im.guardScope().writeRoots[0], im.files), target) {
		return nil
	}
	return projectfs.Refuse("refusing to write %s: it leads to %s, inside a Git folder", path, target)
}

// importWriteTarget returns where a write to abs lands, its links
// followed. In an import preview it is where the write would land in the
// project: the copy holds a plain file or folder where a link leaves the
// project or leads into a folder the copy leaves out, and the real import
// follows that link.
func importWriteTarget(abs string, access projectfs.Access) string {
	if original, ok := access.PreviewPath(abs); ok {
		abs = original
	}
	return config.ResolveSourceExisting(abs)
}

// A project local spec stored in the shared source is undone when the run ends.
func (im importer) writeImportAs(source, path string, data []byte, mode fs.FileMode) error {
	access, guards := im.files, im.guardScope()
	txn, rec := im.transaction(), im.recorder()
	if err := im.checkImportWritePath(path); err != nil {
		return err
	}
	// Refused before the dry-run record, so a preview reports what import
	// would. Callers add the path.
	if namesDataStream(path) {
		return errImportDataStream
	}
	allowed := access.AllowsPreviewWrite(path)
	if txn != nil {
		txn.mu.Lock()
		defer txn.mu.Unlock()
	}
	if local := guards.local; local != nil && allowed {
		if local.leavesBuiltinCommand(path, data) {
			return nil
		}
		if err := local.track(path, data, false); err != nil {
			return err
		}
	}
	if txn != nil {
		if err := txn.saveFile(path); err != nil {
			return err
		}
	} else if rec != nil && allowed && projectfs.PreviewStandsForNotAFile(path, access) {
		// The real run's transaction reads the pipe this link to
		// nothing stands for, and refuses it.
		return projectfs.ReadError(path, projectfs.ErrNotRegularFile)
	} else if rec != nil && allowed && !projectfs.PreviewLinkToNothing(path) {
		// An import preview runs without the real run's transaction,
		// which reads each file before it is written, so it reads it
		// the same way and stops where the real run does.
		if err := (&importTransaction{access: access, files: map[string]*savedImportFile{}}).saveFile(path); err != nil {
			return err
		}
	}
	if allowed {
		guards.view.note(path)
	}
	if rec != nil {
		rec.record(path, data, source, im.merge)
	}
	if written := im.sourceScope().claudeWrites; written != nil {
		written[filepath.Clean(path)] = true
	}
	if !allowed {
		return nil
	}
	current, err := projectfs.ReadWholeWithAccess(path, access)
	if projectfs.NamesFile(err) {
		return projectfs.ReadError(path, err)
	}
	if err == nil && bytes.Equal(current, data) {
		return nil
	}
	if err := access.Writer.CheckGuarded(path, true); err != nil {
		return err
	}
	return os.WriteFile(path, data, mode)
}

// changed reports whether a file the run wrote now differs from what it
// held before the run, so a file written and then put back counts as
// unchanged.
func (t *importTransaction) changed() bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	for path, prior := range t.files {
		current, err := os.ReadFile(path)
		if prior == nil {
			if err == nil {
				return true
			}
			continue
		}
		if err != nil || !bytes.Equal(current, prior.data) {
			return true
		}
	}
	return false
}

func (im importer) importMkdirAll(dir string) error {
	access, txn, guards := im.files, im.transaction(), im.guardScope()
	// A preview copy holds a folder link into .git as a link to nothing,
	// so the folder is checked before it is created.
	if guards.writeRoots != nil {
		abs, err := filepath.Abs(dir)
		if err != nil {
			return fmt.Errorf("resolve %s: %w", dir, err)
		}
		if err := im.checkImportGitWrite(dir, importWriteTarget(abs, access)); err != nil {
			return err
		}
	}
	allowed := access.AllowsPreviewWrite(dir)
	if txn != nil {
		txn.mu.Lock()
		defer txn.mu.Unlock()
	}
	if local := guards.local; local != nil && allowed {
		if err := local.track(dir, nil, true); err != nil {
			return err
		}
	}
	if !allowed {
		return nil
	}
	if txn != nil {
		txn.saveDirs(dir)
	}
	return access.Writer.MkdirAll(dir, 0o755)
}

// importTransaction keeps each file a real import writes as it was before
// the run's first write to it, and the directories the run creates, so a
// run that would replace an existing spec can be undone whole. It costs
// one read per written file, never a walk of the project.
type importTransaction struct {
	access projectfs.Access
	// Each physical file is saved once, including writes through aliases.
	files map[string]*savedImportFile
	infos map[string]os.FileInfo
	// paths maps imported paths to the physical files saved above.
	paths map[string]string
	// dirs lists the directories the run created, in creation order.
	dirs []string
	// mu covers each whole import write, so a rollback on a signal never
	// runs between saving a file and writing it.
	mu       sync.Mutex
	finished bool
}

func (t *importTransaction) saveFile(path string) error {
	path = filepath.Clean(path)
	original := path
	info, err := os.Lstat(path)
	if err == nil && info.Mode()&os.ModeSymlink != 0 {
		if _, err := os.Stat(path); err != nil {
			return fmt.Errorf("%s: %w", path, err)
		}
	} else if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("%s: %w", path, err)
	}
	// The write resolves ".." as physicalJoin does, so the saved file is
	// the one it replaces.
	resolved, err := filepath.Abs(physicalJoin(".", path))
	if err != nil {
		return fmt.Errorf("resolve %s: %w", path, err)
	}
	resolved = config.ResolveSourceExisting(resolved)
	if t.paths == nil {
		t.paths = map[string]string{}
	}
	t.paths[path] = resolved
	path = resolved
	if _, seen := t.files[path]; seen {
		return nil
	}
	t.saveDirs(filepath.Dir(path))
	info, err = os.Stat(path)
	if errors.Is(err, fs.ErrNotExist) {
		t.files[path] = nil
		return nil
	}
	if err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	for saved, savedInfo := range t.infos {
		if os.SameFile(info, savedInfo) {
			t.paths[original] = saved
			return nil
		}
	}
	prior, err := projectfs.ReadWholeWithAccess(path, t.access)
	if projectfs.NamesFile(err) {
		return projectfs.ReadError(original, err)
	}
	if err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	t.files[path] = &savedImportFile{data: prior, mode: info.Mode().Perm()}
	if t.infos == nil {
		t.infos = map[string]os.FileInfo{}
	}
	t.infos[path] = info
	return nil
}

// saveDirs records dir and each missing parent the run is about to create.
// Only a path with no entry counts as missing: a link to a missing folder
// is the user's, and the rollback must not remove it.
func (t *importTransaction) saveDirs(dir string) {
	var missing []string
	for dir = filepath.Clean(dir); ; dir = filepath.Dir(dir) {
		if _, err := os.Lstat(dir); !errors.Is(err, fs.ErrNotExist) || filepath.Dir(dir) == dir {
			break
		}
		missing = append(missing, dir)
	}
	for _, d := range missing {
		if !slices.Contains(t.dirs, d) {
			t.dirs = append(t.dirs, d)
		}
	}
}

// rollbackOnSignal rolls the run back and exits with status 130 when the
// process gets an interrupt or a termination signal, until the returned
// func stops it. A kill that cannot be caught, or a crash, still leaves
// the files the run wrote in place.
func (t *importTransaction) rollbackOnSignal(release func(), stderr io.Writer) (stop func()) {
	sigs := make(chan os.Signal, 1)
	signal.Notify(sigs, os.Interrupt, syscall.SIGTERM)
	done := make(chan struct{})
	stopped := make(chan struct{})
	go func() {
		defer close(stopped)
		select {
		case <-sigs:
			t.mu.Lock()
			defer t.mu.Unlock()
			if t.finished {
				return
			}
			err := t.rollback()
			if release != nil {
				release()
			}
			_, _ = fmt.Fprintf(stderr, "! import interrupted; undid %d write%s\n", len(t.files), english.Plural(len(t.files)))
			if err != nil {
				_, _ = fmt.Fprintf(stderr, "! %v\n", err)
			}
			os.Exit(130)
		case <-done:
		}
	}()
	return func() {
		signal.Stop(sigs)
		close(done)
		<-stopped
	}
}

// rollback puts every written file back as it was and removes the
// directories the run created, deepest first and never recursively.
func (t *importTransaction) rollback() error {
	var errs []error
	for path, prior := range t.files {
		err := t.access.Writer.CheckGuarded(path, prior != nil)
		switch {
		case err != nil:
		case prior == nil:
			if err = os.Remove(path); errors.Is(err, fs.ErrNotExist) {
				err = nil
			}
		default:
			current, readErr := os.ReadFile(path)
			if readErr != nil || !bytes.Equal(current, prior.data) {
				err = os.WriteFile(path, prior.data, prior.mode)
			}
			if err == nil {
				err = os.Chmod(path, prior.mode)
			}
		}
		if err != nil {
			errs = append(errs, fmt.Errorf("restore %s: %w", path, err))
		}
	}
	dirs := slices.Clone(t.dirs)
	slices.SortFunc(dirs, func(a, b string) int { return len(b) - len(a) })
	for _, dir := range dirs {
		if info, err := os.Lstat(dir); err == nil && info.IsDir() {
			_ = t.access.Writer.Remove(dir)
		}
	}
	return errors.Join(errs...)
}
