package cli

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"sort"
	"strings"

	"github.com/chemaclass/agnostic-ai/internal/adapters"
	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/errs"
	"github.com/chemaclass/agnostic-ai/internal/filealias"
	"github.com/chemaclass/agnostic-ai/internal/projectfs"
	"github.com/chemaclass/agnostic-ai/internal/spec"
	"github.com/chemaclass/agnostic-ai/internal/term"
)

// specFileSum is the raw-bytes sum of one spec file and what put those
// bytes where a tool reads them: a sync that rendered the spec for
// Targets, or an import that wrote it from the own files of Sources.
type specFileSum struct {
	Sum     string   `json:"sum"`
	By      string   `json:"by"`
	Targets []string `json:"targets,omitempty"`
	Sources []string `json:"sources,omitempty"`
}

// holders names the tools whose files the recorded bytes came from or
// went to.
func (r specFileSum) holders() []string {
	if r.By == specSumByImport {
		return r.Sources
	}
	return r.Targets
}

const (
	specSumBySync   = "sync"
	specSumByImport = "import"
)

// syncedSpecFileSums records only files a target rendered, retaining
// unchanged provenance for targets this sync did not cover.
func syncedSpecFileSums(root string, prev map[string]specFileSum, b spec.Bundle, targets []string, cfg *config.Config) map[string]specFileSum {
	return syncedSpecFileSumsFrom(root, prev, b, targets, cfg, readRegular)
}

// readRegular reads a file the way the load did: never a pipe or a
// device, which a file swapped in after the load could be, and with no
// size limit: it serves the files sync copies or compares, which can hold
// a skill asset larger than the limit of readBounded. A link to the null
// device, which turns a tool's file off, reads as empty.
func readRegular(path string) ([]byte, error) {
	return readRegularWithAccess(path, projectfs.Access{})
}

func readRegularWithAccess(path string, access projectfs.Access) ([]byte, error) {
	if previewStandsForNotAFile(path, access) {
		return nil, projectfs.ErrNotRegularFile
	}
	data, err := access.ReadRegularFile(path, 0)
	if errors.Is(err, projectfs.ErrNotRegularFile) && isNullDevice(path) {
		return nil, nil
	}
	return data, err
}

func isNullDevice(path string) bool { return projectfs.IsNullDevice(path) }

// previewStandsForNotAFile reports whether path, in an import preview's
// copy, is the link to nothing that stands for a pipe, socket or device
// of the project, so a read of it refuses the file as the import's read
// of the project's file does, without opening it.
func previewStandsForNotAFile(path string, access projectfs.Access) bool {
	if !previewLinkToNothing(path) {
		return false
	}
	original, ok := access.PreviewPath(path)
	if !ok {
		return false
	}
	info, err := os.Stat(original)
	return err == nil && waitsOnOpen(info.Mode()) && !isNullDevice(original)
}

// syncedSpecFileSumsFrom reads spec bytes through read, which a web
// preview points at its planned source files.
func syncedSpecFileSumsFrom(root string, prev map[string]specFileSum, b spec.Bundle, targets []string, cfg *config.Config, read func(string) ([]byte, error)) map[string]specFileSum {
	next := map[string]specFileSum{}
	lister := newSpecFileLister(root)
	for _, target := range targets {
		adapter, err := adapters.Resolve(target)
		if err != nil {
			continue
		}
		filter, filtered := adapter.(adapters.SpecFileRenderer)
		for _, e := range b.For(target).All() {
			// Built-in specs live in a materialized copy outside the project,
			// at a path that changes between syncs; import never replaces them.
			if e.Layer == layerNameBuiltin {
				continue
			}
			if caps := adapter.Capabilities(); len(caps) > 0 && !slices.Contains(caps, e.Kind) {
				continue
			}
			include := func(asset string) bool { return !filtered || filter.RendersSpecFile(e, cfg, asset) }
			for _, path := range lister.files(e, include) {
				rec, ok := next[path]
				if !ok {
					data, err := read(config.ResolveSourcePath(root, filepath.FromSlash(path)))
					if err != nil {
						continue
					}
					rec = specFileSum{Sum: sha256Hex(data), By: specSumBySync}
				}
				if !slices.Contains(rec.Targets, target) {
					rec.Targets = append(rec.Targets, target)
				}
				next[path] = rec
			}
		}
	}
	// A configured target this sync did not cover still holds what an
	// earlier sync wrote for it, while the spec file keeps those bytes. A
	// target taken out of the config may lose those files, so it drops.
	uncovered := func(old specFileSum) []string {
		return slices.DeleteFunc(slices.Clone(old.Targets), func(t string) bool {
			return slices.Contains(targets, t) || !slices.Contains(cfg.Targets, t)
		})
	}
	for path, old := range prev {
		if materializedBuiltinPath(path) {
			continue
		}
		rec, ok := next[path]
		switch {
		case !ok && old.By == specSumByImport:
			next[path] = old
		case !ok && old.By == specSumBySync:
			kept := uncovered(old)
			data, err := read(config.ResolveSourcePath(root, filepath.FromSlash(path)))
			if len(kept) > 0 && err == nil && sha256Hex(data) == old.Sum {
				old.Targets = kept
				next[path] = old
			}
		case ok && old.By == specSumBySync && old.Sum == rec.Sum:
			for _, t := range uncovered(old) {
				if !slices.Contains(rec.Targets, t) {
					rec.Targets = append(rec.Targets, t)
				}
			}
			next[path] = rec
		}
	}
	for path, rec := range next {
		slices.Sort(rec.Targets)
		next[path] = rec
	}
	return next
}

// The temporary copy is agnostic-ai-builtin-<name>-<digits>; the cache copy
// is agnostic-ai/builtins/<hash>. Only an absolute key can name either: a
// key inside the project is relative.
var materializedBuiltinPattern = regexp.MustCompile(`^(?:[A-Za-z]:)?/(?:.*/)?(?:agnostic-ai-builtin-[a-z-]+-[0-9]+|agnostic-ai/builtins/[0-9a-f]{64})/`)

// materializedBuiltinPath reports whether a state key points into a copy of
// a built-in spec, which earlier versions recorded under its random path.
func materializedBuiltinPath(key string) bool {
	return materializedBuiltinPattern.MatchString(key)
}

// specFileLister lists spec files for every target of one sync. Targets
// share specs, so it walks each skill folder and resolves each path once.
type specFileLister struct {
	root    string
	absRoot string
	rootErr error
	keys    map[string]string
	assets  map[string][]skillAssetFile
}

// skillAssetFile is a regular file in a skill folder, with its path
// relative to that folder.
type skillAssetFile struct {
	path, rel string
}

func newSpecFileLister(root string) *specFileLister {
	absRoot, err := filepath.Abs(root)
	return &specFileLister{root: root, absRoot: absRoot, rootErr: err, keys: map[string]string{}, assets: map[string][]skillAssetFile{}}
}

func (l *specFileLister) files(e spec.Entry, include func(asset string) bool) []string {
	if e.Path == "" {
		return nil
	}
	var files []string
	add := func(path string) {
		if key := l.key(path); key != "" {
			files = append(files, key)
		}
	}
	if include("") {
		add(e.Path)
	}
	if dir := e.SkillAssetDir(); dir != "" {
		for _, f := range l.skillAssets(dir) {
			if filepath.Clean(f.path) != filepath.Clean(e.Path) && f.rel != "SKILL.md" && include(filepath.ToSlash(f.rel)) {
				add(f.path)
			}
		}
	}
	return files
}

// key is path relative to root when inside it and absolute otherwise, or
// "" when it cannot be resolved.
func (l *specFileLister) key(path string) string {
	if key, ok := l.keys[path]; ok {
		return key
	}
	var key string
	if l.rootErr == nil {
		if abs, err := filepath.Abs(physicalJoin(l.root, path)); err == nil {
			key = relativeKey(l.absRoot, abs)
		}
	}
	l.keys[path] = key
	return key
}

func (l *specFileLister) skillAssets(dir string) []skillAssetFile {
	if found, ok := l.assets[dir]; ok {
		return found
	}
	var found []skillAssetFile
	_ = spec.WalkSourceRoot(dir, func(p string, d fs.DirEntry, err error) error {
		if err == nil && d.Type().IsRegular() {
			if rel, err := filepath.Rel(dir, p); err == nil {
				found = append(found, skillAssetFile{path: p, rel: rel})
			}
		}
		return nil
	})
	l.assets[dir] = found
	return found
}

// alreadyRead reports whether before, the bytes of an existing spec,
// already came from or reached the files of every source in sources: a
// sync rendered them for each source, or an import of those sources
// wrote them, and nothing changed them since. Replacing such a spec
// brings back an edit made in the tool. A spec another tool's import
// wrote is that tool's, so a different source stops.
func alreadyRead(rec specFileSum, ok bool, before []byte, sources []string) bool {
	if !ok || rec.Sum != sha256Hex(before) || len(sources) == 0 {
		return false
	}
	held := rec.holders()
	return !slices.ContainsFunc(sources, func(s string) bool { return !slices.Contains(held, s) })
}

// replacesSpec reports whether an import write stops the run: it replaces
// an existing spec with different content, the spec is not
// AGNOSTIC_AI.md, which import merges into, and either its bytes were
// not already in what the writing sources read or the new bytes lose
// what those tools never show (see keepHidden). A merge stops only for
// the latter. It sets e.heldBy to the tools the current bytes came from
// or went to, and e.drops to what the new bytes lose, for the message.
func (im importer) replacesSpec(e *importPreviewEntry, specDirs []string, sums map[string]specFileSum) bool {
	key := specPathKey(e.path)
	if !e.existed || bytes.Equal(e.before, e.after) ||
		key == agnosticMainFile || !inSpecDir(e.path, specDirs) {
		return false
	}
	e.drops = importDrops[specPathKey(im.importOriginalSourcePath(e.path))]
	if !e.replaced && len(e.drops) == 0 {
		return false
	}
	rec, _, ok := specSumOf(sums, e.path)
	if ok && rec.Sum == sha256Hex(e.before) {
		e.heldBy = rec.By + ":" + strings.Join(rec.holders(), ", ")
	}
	return len(e.drops) > 0 || !alreadyRead(rec, ok, e.before, e.sources)
}

// overwrites returns the existing specs the import replaces with
// different content, sorted by path.
func (p importPreview) overwrites() []importPreviewEntry {
	var out []importPreviewEntry
	for _, e := range p.entries {
		if e.overwrites {
			out = append(out, e)
		}
	}
	return out
}

// importSpecDirs lists the spec directories of the project at root, the
// working directory: the source base and every configured source
// directory, each in both forms specPathForms gives.
func importSpecDirs(root string) []string {
	return importSpecDirsWithAccess(root, projectfs.Access{})
}

func importSpecDirsWithAccess(root string, files projectfs.Access) []string {
	im := importer{files: files}
	paths := []string{filepath.Join(root, config.SourceBaseDir)}
	if cfg, _, err := config.LoadWithAccess(root, files); err == nil {
		for _, d := range sourceDirsByKind(cfg.Sources) {
			switch {
			case d == "":
			case filepath.IsAbs(d):
				// A preview writes such a folder's specs into its copy.
				paths = append(paths, d, im.importPreviewSourcePath(d))
			default:
				paths = append(paths, physicalJoin(root, d))
			}
		}
	}
	var dirs []string
	for _, p := range paths {
		for _, form := range specPathForms(p) {
			if !slices.Contains(dirs, form) {
				dirs = append(dirs, form)
			}
		}
	}
	return dirs
}

// inSpecDir reports whether path lies in a spec directory, as written or
// with its links resolved: a skill folder linked out of the source still
// holds a spec, and a source directory reached through a link still
// counts.
func inSpecDir(path string, specDirs []string) bool {
	return slices.ContainsFunc(specPathForms(path), func(form string) bool { return underAny(form, specDirs) })
}

// specPathKey names path the way spec file sums key it, lexically like
// specFileLister.files: slash form, relative to the working directory when
// inside it, and absolute otherwise. A relative path that leaves the
// working directory is resolved from its physical folder, as the system
// resolves "..", so a project reached through a link keys the file it
// writes.
func specPathKey(path string) string {
	return lexicalSpecKey(physicalJoin(".", filepath.FromSlash(path)))
}

// lexicalSpecKey is specPathKey with ".." taken lexically from the working
// directory as the shell spells it, the key older versions recorded.
func lexicalSpecKey(path string) string {
	abs, err := filepath.Abs(filepath.FromSlash(path))
	if err != nil {
		return filepath.ToSlash(filepath.Clean(path))
	}
	wd, err := os.Getwd()
	if err != nil {
		return filepath.ToSlash(abs)
	}
	return relativeKey(wd, abs)
}

// physicalJoin joins a relative path to root, from leavingPathBase(root)
// when the path leaves it. An absolute path stays as it is.
func physicalJoin(root, path string) string {
	if filepath.IsAbs(path) {
		return path
	}
	if leavesFolder(path) {
		return filepath.Join(leavingPathBase(root), path)
	}
	return filepath.Join(root, path)
}

// leavingPathBase is the folder the system takes ".." from in a relative
// path joined to root: root's resolved form, since ".." leads out of the
// folder a link leads to. Windows takes ".." from the path as spelled,
// before it follows any link, so there it is root itself.
func leavingPathBase(root string) string {
	if runtime.GOOS == "windows" {
		return root
	}
	abs, err := filepath.Abs(root)
	if err != nil {
		return root
	}
	real, err := filepath.EvalSymlinks(abs)
	if err != nil {
		return root
	}
	return real
}

// leavesFolder reports whether the relative path climbs out of the folder
// it is joined to.
func leavesFolder(path string) bool {
	clean := filepath.Clean(path)
	return !filealias.RelativePathBelow(clean)
}

// specSumOf finds path's sum under its key, or under the key an older
// version recorded through a link, which it returns as legacy.
func specSumOf(sums map[string]specFileSum, path string) (rec specFileSum, legacy string, ok bool) {
	key := specPathKey(path)
	if rec, ok = sums[key]; ok {
		return rec, "", true
	}
	if old := lexicalSpecKey(path); old != key {
		if rec, ok = sums[old]; ok {
			return rec, old, true
		}
	}
	if old, found := sameFolderKey(sums, path); found {
		return sums[old], old, true
	}
	return specFileSum{}, "", false
}

// sameFolderKey finds a sum an older version keyed under an outside path
// spelled through a link, such as one to the project's parent, that
// neither spelling from here rebuilds: an absolute key with the same
// name in the folder path resolves to.
func sameFolderKey(sums map[string]specFileSum, path string) (string, bool) {
	abs, err := filepath.Abs(physicalJoin(".", filepath.FromSlash(path)))
	if err != nil {
		return "", false
	}
	dir, err := filepath.EvalSymlinks(filepath.Dir(abs))
	if err != nil {
		return "", false
	}
	keys := slices.Sorted(maps.Keys(sums))
	for _, k := range keys {
		native := filepath.FromSlash(k)
		if !filepath.IsAbs(native) || filepath.Base(native) != filepath.Base(abs) {
			continue
		}
		if real, err := filepath.EvalSymlinks(filepath.Dir(native)); err == nil && real == dir {
			return k, true
		}
	}
	return "", false
}

// specPathForms returns path as specPathKey names it, and again with
// every link in it resolved against the resolved working directory, so
// /var and /private/var on macOS name one directory.
func specPathForms(path string) []string {
	forms := []string{specPathKey(path)}
	abs, err := filepath.Abs(physicalJoin(".", filepath.FromSlash(path)))
	if err != nil {
		return forms
	}
	wd, err := os.Getwd()
	if err != nil {
		return forms
	}
	if real, err := filepath.EvalSymlinks(wd); err == nil {
		wd = real
	}
	if resolved := relativeKey(wd, resolveExisting(abs)); resolved != forms[0] {
		forms = append(forms, resolved)
	}
	return forms
}

// relativeKey is abs in slash form, relative to wd when inside it.
func relativeKey(wd, abs string) string {
	if rel, inside := filealias.PathBelow(wd, abs); inside {
		return filepath.ToSlash(rel)
	}
	return filepath.ToSlash(abs)
}

// underAny reports whether the slash-form path lies inside one of dirs.
func underAny(path string, dirs []string) bool {
	abs, err := filepath.Abs(filepath.FromSlash(path))
	if err != nil {
		return false
	}
	return slices.ContainsFunc(dirs, func(d string) bool {
		base, err := filepath.Abs(filepath.FromSlash(d))
		if err != nil {
			return false
		}
		rel, inside := filealias.PathBelow(base, abs)
		return inside && rel != "."
	})
}

// printImportOverwrites lists, in an import preview, the existing specs
// an import with --overwrite replaces.
func printImportOverwrites(w io.Writer, entries []importPreviewEntry) {
	for _, e := range entries {
		_, _ = fmt.Fprintf(w, "  ! replaces %s, which holds different content (%s)\n", term.Printable(e.path), strings.Join(e.sources, ", "))
	}
}

// importOverwriteError lists the existing specs an import would replace
// and ends with remedy for the sources that wrote them.
func importOverwriteError(entries []importPreviewEntry, remedy func(sources []string) string) error {
	return importOverwriteErrorf(entries, remedy, "so no spec was written")
}

// importOverwriteErrorf is importOverwriteError with outcome saying what
// became of the run: a real one undid its writes, a preview made none.
func importOverwriteErrorf(entries []importPreviewEntry, remedy func(sources []string) string, outcome string) error {
	var b strings.Builder
	var sources []string
	drops := false
	fmt.Fprintf(&b, "import would replace %d existing spec%s with different content, %s:\n", len(entries), plural(len(entries)), outcome)
	for _, e := range entries {
		fmt.Fprintf(&b, "  %s (from %s%s%s)\n", e.path, strings.Join(e.sources, ", "), heldByNote(e.heldBy), dropsNote(e))
		drops = drops || len(e.drops) > 0
		for _, s := range e.sources {
			if !slices.Contains(sources, s) {
				sources = append(sources, s)
			}
		}
	}
	if drops {
		b.WriteString("to keep what other tools read, make the tool's edit in the spec by hand; ")
	}
	b.WriteString(remedy(sources))
	return errs.Coded(errs.CodeImportWouldReplace, "%s", b.String())
}

// heldByNote says where the bytes an import would replace came from.
func heldByNote(heldBy string) string {
	by, tools, ok := strings.Cut(heldBy, ":")
	switch {
	case !ok || tools == "":
		return ""
	case by == specSumByImport:
		return "; now holds what import " + tools + " wrote"
	default:
		return "; now holds what sync wrote for " + tools
	}
}

// dropsNote names what replacing the spec would lose.
func dropsNote(e importPreviewEntry) string {
	if len(e.drops) == 0 {
		return ""
	}
	return "; would lose what " + strings.Join(e.sources, ", ") + " does not show: " + strings.Join(e.drops, ", ")
}

// importOverwriteRemedy names the two ways past an import that would
// replace existing specs, for the import command args.
func importOverwriteRemedy(args []string) string {
	return fmt.Sprintf("rename a spec to keep both, or run agnostic-ai import %s --overwrite to replace them", strings.Join(args, " "))
}

// runGuardedImport runs a real import and, unless overwrite is set, puts
// every file it wrote back and returns an error when it replaced an
// existing spec with different content (see replacesSpec). Only files
// there before the run count, so a later source in the same run still
// replaces what an earlier one wrote. The run's output is held back and
// dropped on a stop, which would otherwise report imports it undid. A run
// that fails puts back everything it wrote, so half an import never
// passes for a whole one; a run of several sources keeps what the ones
// that worked wrote. A finished run records the sums of the spec
// files it wrote.
func runGuardedImport(overwrite bool, remedy func(sources []string) string, run func() error, outputs ...runOutput) error {
	return runGuardedImportWithRequirements(overwrite, remedy, run, requirementOptions{}, outputs...)
}

func runGuardedImportWithRequirements(overwrite bool, remedy func(sources []string) string, run func() error, requirements requirementOptions, outputs ...runOutput) error {
	return runGuardedImportWithAccess(overwrite, remedy, run, requirements, projectfs.Access{}, outputs...)
}

func runGuardedImportWithAccess(overwrite bool, remedy func(sources []string) string, run func() error, requirements requirementOptions, files projectfs.Access, outputs ...runOutput) error {
	im := importer{files: files}
	rec := &importRecorder{}
	txn := &importTransaction{access: files, requirements: requirements, files: map[string]*savedImportFile{}}
	specDirs := importSpecDirsWithAccess(".", files)
	sums := readStateFileWithAccess(".", files).SpecFileSums
	// A preview writes an outside source folder's specs into its copy.
	for path, sum := range maps.Clone(sums) {
		if copied := im.importSourceCopyPath(filepath.FromSlash(path)); copied != "" {
			sums[filepath.ToSlash(copied)] = sum
		}
	}
	return withHeldOutput(selectOutput(outputs), func(out runOutput) (bool, error) {
		txn.output = out
		// A preview of `use` runs this guarded import in its copy, and
		// its recorder gets the writes, as an import preview's would.
		outer := importRecording
		importRecording, importTxn = rec, txn
		defer func() {
			importRecording, importTxn = outer, nil
			if outer != nil {
				outer.order = append(outer.order, rec.order...)
				outer.writes = append(outer.writes, rec.writes...)
			}
		}()
		stopOnSignal := txn.rollbackOnSignal()
		defer stopOnSignal()
		runErr := run()
		entries, err := txn.entries(rec)
		if err != nil {
			txn.mu.Lock()
			defer txn.mu.Unlock()
			rollbackErr := txn.rollback()
			txn.finished = true
			return false, undone(errors.Join(runErr, err, rollbackErr), rollbackErr)
		}
		var overwrites []importPreviewEntry
		for _, e := range entries {
			if im.replacesSpec(&e, specDirs, sums) {
				overwrites = append(overwrites, e)
			}
		}
		// The files of the tools the run read are summed before the lock:
		// an interrupt waits on it to roll the run back.
		var toolFiles map[string]map[string]string
		if runErr == nil {
			toolFiles = importedToolFilesOf(".", rec.order, files)
		}
		txn.mu.Lock()
		defer txn.mu.Unlock()
		if importUndoesWrites(runErr) {
			rollbackErr := txn.rollback()
			txn.finished = true
			return false, undone(errors.Join(runErr, rollbackErr), rollbackErr)
		}
		if len(overwrites) > 0 && !overwrite {
			rollbackErr := txn.rollback()
			txn.finished = true
			return false, undone(errors.Join(runErr, importOverwriteError(overwrites, remedy), rollbackErr), rollbackErr)
		}
		// A run with a failed source keeps the old file records: the
		// failed tool's files were not read.
		recordErr := recordImportedSpecFilesWithAccess(".", entries, specDirs, toolFiles, files)
		importSummaries.settle(entries)
		txn.finished = true
		return true, errors.Join(runErr, recordErr)
	})
}

// errImportUndone marks the error of a guarded import that put back
// everything it wrote. It adds nothing to the message.
var errImportUndone = errors.New("")

// undone marks err with errImportUndone, unless the rollback failed.
func undone(err, rollbackErr error) error {
	if rollbackErr != nil {
		return err
	}
	return fmt.Errorf("%w%w", err, errImportUndone)
}

// importUndoesWrites reports whether a run that ended with err puts back
// everything it wrote. Only a run of several sources where some worked
// keeps its writes. The preview asks the same question, so it never
// lists a write the real run undoes.
func importUndoesWrites(err error) bool {
	return err != nil && (!errors.Is(err, errImportKeepsOthers) || errors.Is(err, errImportDataStream))
}

// entries folds the transaction and the recorded writes into one entry
// per written file, with its bytes before the run and on disk now.
func (t *importTransaction) entries(rec *importRecorder) ([]importPreviewEntry, error) {
	byPath := map[string]*importPreviewEntry{}
	proposals := map[string]map[string][]byte{}
	for _, w := range rec.writes {
		e, ok := byPath[w.path]
		if !ok {
			e = &importPreviewEntry{path: w.path}
			byPath[w.path] = e
			proposals[w.path] = map[string][]byte{}
		}
		proposals[w.path][w.source] = w.data
		if !slices.Contains(e.sources, w.source) {
			e.sources = append(e.sources, w.source)
		}
		e.replaced = e.replaced || !w.merge
	}
	var out []importPreviewEntry
	for _, e := range byPath {
		path, ok := t.paths[filepath.Clean(filepath.FromSlash(e.path))]
		if !ok {
			continue
		}
		prior := t.files[path]
		if prior != nil {
			e.existed, e.before = true, prior.data
		}
		after, err := os.ReadFile(path)
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			return nil, fmt.Errorf("%s: %w", path, err)
		}
		e.after = after
		e.holders = importContentHolders(e.sources, proposals[e.path], after)
		out = append(out, *e)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].path < out[j].path })
	return out, nil
}

// recordImportedSpecFiles stores the raw-bytes sum of each spec file the
// run wrote, as written by import of its sources, so a later import of
// them may replace it while nothing else has touched it. A file whose
// record already holds its bytes keeps that record, with the sources
// added to the tools that hold them. It also records toolFiles, the
// files of each tool the run read as it found them (see
// importedToolFilesOf); a nil set drops the tool's record.
func recordImportedSpecFiles(root string, entries []importPreviewEntry, specDirs []string, toolFiles map[string]map[string]string) error {
	return recordImportedSpecFilesWithAccess(root, entries, specDirs, toolFiles, projectfs.Access{})
}

func recordImportedSpecFilesWithAccess(root string, entries []importPreviewEntry, specDirs []string, toolFiles map[string]map[string]string, access projectfs.Access) error {
	// A stub written over a ledger that does not parse would hide it from
	// sync's warning and the check, so the records wait for the next sync.
	state, err := readStateFileStrictWithAccess(root, access)
	if newer := new(newerLedgerError); errors.As(err, &newer) {
		return err
	}
	if err != nil {
		return nil
	}
	changed := false
	for _, e := range entries {
		key := specPathKey(e.path)
		if !inSpecDir(e.path, specDirs) {
			continue
		}
		if state.SpecFileSums == nil {
			state.SpecFileSums = map[string]specFileSum{}
		}
		if e.after == nil {
			delete(state.SpecFileSums, key)
			changed = true
			continue
		}
		sum := sha256Hex(e.after)
		rec, legacy, ok := specSumOf(state.SpecFileSums, e.path)
		if legacy != "" {
			delete(state.SpecFileSums, legacy)
			state.SpecFileSums[key] = rec
			changed = true
		}
		if !ok || rec.Sum != sum {
			state.SpecFileSums[key] = specFileSum{Sum: sum, By: specSumByImport, Sources: slices.Sorted(slices.Values(e.holders))}
			changed = true
			continue
		}
		// The bytes are what the record holds, and now also what these
		// sources hold.
		holders := slices.Clone(rec.holders())
		for _, s := range e.holders {
			if !slices.Contains(holders, s) {
				holders = append(holders, s)
			}
		}
		if len(holders) == len(rec.holders()) {
			continue
		}
		slices.Sort(holders)
		if rec.By == specSumByImport {
			rec.Sources = holders
		} else {
			rec.Targets = holders
		}
		state.SpecFileSums[key] = rec
		changed = true
	}
	for tool, files := range toolFiles {
		switch {
		case files == nil:
			if _, had := state.ImportedFiles[tool]; had {
				delete(state.ImportedFiles, tool)
				changed = true
			}
		case !maps.Equal(files, state.ImportedFiles[tool]):
			if state.ImportedFiles == nil {
				state.ImportedFiles = map[string]map[string]string{}
			}
			state.ImportedFiles[tool] = files
			changed = true
		}
	}
	if !changed {
		return nil
	}
	return replaceStateFileWithAccess(root, state, access)
}

// releaseHeldOutput gives back the streams withHeldOutput holds and
// removes its files, or is nil outside it. Sequential use only.
var releaseHeldOutput func()

// withHeldOutput runs fn with standard output, standard error, and the
// summary log held back, then prints them when fn says to keep them.
// Output it cannot hold prints as it comes.
func withHeldOutput(output runOutput, fn func(runOutput) (keep bool, err error)) error {
	out, err := os.CreateTemp("", "agnostic-ai-import-out-")
	if err != nil {
		_, err := fn(output)
		return err
	}
	defer func() { _ = out.Close(); _ = os.Remove(out.Name()) }()
	errOut, err := os.CreateTemp("", "agnostic-ai-import-err-")
	if err != nil {
		_, err := fn(output)
		return err
	}
	defer func() { _ = errOut.Close(); _ = os.Remove(errOut.Name()) }()
	stdout, stderr, log := os.Stdout, os.Stderr, output.Out
	diagnostics := output.Err
	var logBuf, diagnosticsBuf bytes.Buffer
	os.Stdout, os.Stderr = out, errOut
	if log == io.Writer(stdout) {
		output.Out = out
	} else {
		output.Out = &logBuf
	}
	if diagnostics == io.Writer(stderr) {
		output.Err = errOut
	} else {
		output.Err = &diagnosticsBuf
	}
	restore := func() { os.Stdout, os.Stderr = stdout, stderr }
	// A signal exits without running the defers, so the handler restores
	// the streams and removes the held files through this.
	releaseHeldOutput = func() {
		restore()
		_ = out.Close()
		_ = os.Remove(out.Name())
		_ = errOut.Close()
		_ = os.Remove(errOut.Name())
	}
	defer func() { releaseHeldOutput = nil }()
	priorSummaries := importSummaries
	summaries := &importSummaryHold{}
	importSummaries = summaries
	defer func() { importSummaries = priorSummaries }()
	keep, runErr := func() (bool, error) {
		defer restore()
		return fn(output)
	}()
	if keep {
		for _, held := range []struct {
			from *os.File
			to   io.Writer
		}{{out, stdout}, {errOut, stderr}} {
			if _, err := held.from.Seek(0, io.SeekStart); err == nil {
				if data, err := io.ReadAll(held.from); err == nil {
					_, _ = held.to.Write(summaries.fill(data))
				}
			}
		}
		_, _ = log.Write(summaries.fill(logBuf.Bytes()))
		_, _ = diagnostics.Write(summaries.fill(diagnosticsBuf.Bytes()))
	}
	return runErr
}

// readBounded reads a project file that is not a spec: at most
// projectfs.MaxFileBytes, and never a pipe or a device. Its errors do not
// name the file; callers add the path.
func readBounded(path string) ([]byte, error) {
	return readBoundedWithAccess(path, projectfs.Access{})
}

func readBoundedWithAccess(path string, access projectfs.Access) ([]byte, error) {
	data, err := access.ReadRegularFile(path, projectfs.MaxFileBytes)
	if errors.Is(err, projectfs.ErrNotRegularFile) && isNullDevice(path) {
		return nil, nil
	}
	return data, err
}
