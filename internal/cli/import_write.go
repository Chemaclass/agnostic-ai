package cli

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/signal"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"syscall"

	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/filealias"
	"github.com/chemaclass/agnostic-ai/internal/projectfs"
)

type importer struct {
	files    projectfs.Access
	builtins *builtinLayerResolver
}

func (im importer) importWriteFile(path string, data []byte, mode fs.FileMode) error {
	return importWriteFileWithAccess(path, data, mode, im.files)
}

func (im importer) readRegular(path string) ([]byte, error) {
	return readRegularWithAccess(path, im.files)
}

func (im importer) readBounded(path string) ([]byte, error) {
	return readBoundedWithAccess(path, im.files)
}

// importSandbox is the project copy a preview runs in. Only it and
// the source copies may be written during the preview.
// Sequential test use only.
var importSandbox string

// importSandboxOutsideFiles holds the files and directories of
// importSandbox, relative to it, that the copy took from links leaving the
// project. They still count as outside, so a preview skips what the real
// import skips.
var importSandboxOutsideFiles map[string]bool

// importRunSources names every source of a multi-source `import` run
// (`import claude codex`, `import all`). Empty for a single-source run.
// An importer reads it to leave a file another source in the same run
// owns: the root AGENTS.md is claude's documented fallback and codex's
// own main file, so only one of the two may claim it. Set before the
// first importer call, cleared afterward. Sequential test use only.
var importRunSources []string

// setImportRunSources records the sources of the current `import` run.
func setImportRunSources(sources []string) {
	importRunSources = append([]string(nil), sources...)
}

// importPlannedWrite is one importer write seen by an import preview:
// the destination, the source being imported, and the bytes proposed.
// merge marks a write that layers onto the file already there instead
// of replacing it (see withImportMerge).
type importPlannedWrite struct {
	path   string
	source string
	data   []byte
	merge  bool
}

// importRecorder collects every importer write of an `import --dry-run`
// run, attributed to the source that made it.
// order lists the sources in the sequence they ran.
type importRecorder struct {
	output       runOutput
	requirements requirementOptions
	order        []string
	writes       []importPlannedWrite
	specDirs     []string
}

// importRecording is the active recorder, or nil outside a dry-run.
// Sequential use only, like importSandbox.
var importRecording *importRecorder

// beginSource marks source as the one now importing.
func (r *importRecorder) beginSource(source string) {
	r.order = append(r.order, source)
}

// record keeps a copy of data proposed for path by the current source.
func (r *importRecorder) record(path string, data []byte) {
	var source string
	if len(r.order) > 0 {
		source = r.order[len(r.order)-1]
	}
	r.writes = append(r.writes, importPlannedWrite{
		path:   filepath.ToSlash(filepath.Clean(path)),
		source: source,
		data:   bytes.Clone(data),
		merge:  importMerging,
	})
}

// importMerging is set while an importer layers a source onto a spec
// that is already there, keeping what it holds, such as codex onto a
// claude skill or agent of the same name. Sequential use only.
var importMerging bool

// withImportMerge runs fn with its writes marked as merges, which do not
// count as replacing an existing spec unless they lose what the spec
// held for other tools (see replacesSpec).
func withImportMerge(fn func() error) error {
	prior := importMerging
	importMerging = true
	defer func() { importMerging = prior }()
	return fn()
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

var importWriteRoots []string

func restrictImportWrites(root string, sources config.Sources) (func(), error) {
	paths := []string{root}
	for _, source := range sourceDirsByKind(sources) {
		if source != "" {
			paths = append(paths, importSourcePath(root, source))
		}
	}
	var roots []string
	for _, path := range paths {
		abs, err := filepath.Abs(path)
		if err != nil {
			return nil, fmt.Errorf("resolve %s: %w", path, err)
		}
		// Kept as written: importWriteTarget resolves it, in a preview at
		// the folder of the project it stands for, as the copy may hold
		// a link where the project's link leads.
		roots = append(roots, abs)
	}
	prior := importWriteRoots
	importWriteRoots = roots
	return func() { importWriteRoots = prior }, nil
}

func checkImportWritePath(path string, access projectfs.Access) error {
	if importWriteRoots == nil {
		return nil
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		return fmt.Errorf("resolve %s: %w", path, err)
	}
	resolved := importWriteTarget(abs, access)
	for _, root := range importWriteRoots {
		if _, ok := filealias.PathBelow(importWriteTarget(root, access), resolved); ok {
			return checkImportGitWrite(path, resolved, access)
		}
	}
	return fmt.Errorf("%s: import destination is outside the project and source directories", path)
}

// checkImportGitWrite refuses a write to path, landing at target, inside
// a Git folder, as the read checks refuse a link into one: a spec folder
// linked into .git would plant files Git runs or reads.
func checkImportGitWrite(path, target string, access projectfs.Access) error {
	if !projectfs.InGitFolder(importWriteTarget(importWriteRoots[0], access), target) {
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
	return resolveImportSourceExisting(abs)
}

func importWriteFile(path string, data []byte) error {
	return importer{}.importWriteFile(path, data, 0o644)
}

// A project local spec stored in the shared source is undone when the run ends.
func importWriteFileWithAccess(path string, data []byte, mode fs.FileMode, access projectfs.Access) error {
	if err := checkImportWritePath(path, access); err != nil {
		return err
	}
	// Refused before the dry-run record, so a preview reports what import
	// would. Callers add the path.
	if namesDataStream(path) {
		return errImportDataStream
	}
	if importTxn != nil {
		importTxn.mu.Lock()
		defer importTxn.mu.Unlock()
	}
	if importLocal != nil && inImportSandbox(path) {
		if importLocal.leavesBuiltinCommand(path, data) {
			return nil
		}
		if err := importLocal.track(path, data, false); err != nil {
			return err
		}
	}
	if importTxn != nil {
		if err := importTxn.saveFile(path); err != nil {
			return err
		}
	} else if importRecording != nil && inImportSandbox(path) && previewStandsForNotAFile(path, access) {
		// The real run's transaction reads the pipe this link to
		// nothing stands for, and refuses it.
		return projectfs.ReadError(path, projectfs.ErrNotRegularFile)
	} else if importRecording != nil && inImportSandbox(path) && !previewLinkToNothing(path) {
		// An import preview runs without the real run's transaction,
		// which reads each file before it is written, so it reads it
		// the same way and stops where the real run does.
		if err := (&importTransaction{access: access, files: map[string]*savedImportFile{}}).saveFile(path); err != nil {
			return err
		}
	}
	if inImportSandbox(path) {
		importView.note(path)
	}
	if importRecording != nil {
		importRecording.record(path, data)
	}
	if importWritten != nil {
		importWritten[filepath.Clean(path)] = true
	}
	if !inImportSandbox(path) {
		return nil
	}
	current, err := readRegularWithAccess(path, access)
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

func importMkdirAll(dir string) error {
	return importer{}.importMkdirAll(dir)
}

func (im importer) importMkdirAll(dir string) error {
	access := im.files
	// A preview copy holds a folder link into .git as a link to nothing,
	// so the folder is checked before it is created.
	if importWriteRoots != nil {
		abs, err := filepath.Abs(dir)
		if err != nil {
			return fmt.Errorf("resolve %s: %w", dir, err)
		}
		if err := checkImportGitWrite(dir, importWriteTarget(abs, access), access); err != nil {
			return err
		}
	}
	if importTxn != nil {
		importTxn.mu.Lock()
		defer importTxn.mu.Unlock()
	}
	if importLocal != nil && inImportSandbox(dir) {
		if err := importLocal.track(dir, nil, true); err != nil {
			return err
		}
	}
	if !inImportSandbox(dir) {
		return nil
	}
	if importTxn != nil {
		importTxn.saveDirs(dir)
	}
	return access.Writer.MkdirAll(dir, 0o755)
}

// inImportSandbox reports whether path may be written: always outside a
// dry-run, and only under the project or source copies during one.
func inImportSandbox(path string) bool {
	if importSandbox == "" {
		return true
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		return false
	}
	if _, inside := filealias.PathBelow(importSandbox, abs); inside {
		return true
	}
	return slices.ContainsFunc(importSourceCopies, func(copy importSourceCopy) bool {
		_, inside := filealias.PathBelow(copy.shadow, abs)
		return inside
	})
}

// importTransaction keeps each file a real import writes as it was before
// the run's first write to it, and the directories the run creates, so a
// run that would replace an existing spec can be undone whole. It costs
// one read per written file, never a walk of the project.
type importTransaction struct {
	access       projectfs.Access
	output       runOutput
	requirements requirementOptions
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

// importTxn is the active transaction, or nil outside a guarded import.
// Sequential use only, like importSandbox.
var importTxn *importTransaction

func importRunOutput() runOutput {
	if importTxn != nil {
		return importTxn.output.OrDefault(defaultOutput)
	}
	if importRecording != nil {
		return importRecording.output.OrDefault(defaultOutput)
	}
	return defaultOutput()
}

func importRunRequirements() requirementOptions {
	if importTxn != nil {
		return importTxn.requirements
	}
	if importRecording != nil {
		return importRecording.requirements
	}
	return requirementOptions{}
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
	resolved = resolveImportSourceExisting(resolved)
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
	prior, err := readRegularWithAccess(path, t.access)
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
func (t *importTransaction) rollbackOnSignal() (stop func()) {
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
			if releaseHeldOutput != nil {
				releaseHeldOutput()
			}
			_, _ = fmt.Fprintf(os.Stderr, "! import interrupted; undid %d write%s\n", len(t.files), plural(len(t.files)))
			if err != nil {
				_, _ = fmt.Fprintf(os.Stderr, "! %v\n", err)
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

// previewLinkToNothing reports whether path is a link the preview copy
// holds in place of a link to a pipe, socket or device: the project's
// file there is not missing, so reading it in the copy would say so
// wrongly.
func previewLinkToNothing(path string) bool {
	target, err := os.Readlink(path)
	return err == nil && slices.Contains(strings.Split(filepath.ToSlash(target), "/"), previewNotAFileDir)
}
