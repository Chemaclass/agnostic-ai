package emit

import (
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/projectfs"
)

// KnownOverlay is one path under `.agnostic-ai/overlays/` that a target
// reads at sync. Name is relative to that directory, in slash form; a
// directory name ends in "/" and covers every file directly inside it.
type KnownOverlay struct {
	Target string
	Name   string
}

// Dir reports whether the overlay covers a directory of helper files.
func (o KnownOverlay) Dir() bool { return strings.HasSuffix(o.Name, "/") }

// Covers reports whether the overlay is the file at rel, or the helper
// directory rel sits directly in.
func (o KnownOverlay) Covers(rel string) bool {
	if !o.Dir() {
		return rel == o.Name
	}
	rest, inside := strings.CutPrefix(rel, o.Name)
	return inside && rest != "" && !strings.Contains(rest, "/")
}

// knownOverlays is filled at package init by every Overlay and
// NewHelperOverlays call, so a reader cannot use a path it did not
// register. Never written after init.
var knownOverlays []KnownOverlay

func registerOverlay(o KnownOverlay) {
	if !slices.Contains(knownOverlays, o) {
		knownOverlays = append(knownOverlays, o)
	}
}

// Overlay registers name as an overlay target reads and returns its
// project-relative path. Adapters call it in a package-level var, so
// the unread-overlay check sees every file sync reads.
func Overlay(target, name string) string {
	registerOverlay(KnownOverlay{Target: target, Name: name})
	return path.Join(agnosticOverlayDir, name)
}

// ReadOverlay reads a file sync reads by name from the project, such as
// an overlay, under the rule spec files follow for links: a cloned
// repository can commit one as a link to the user's own files, which
// sync would merge into a tool's config. It must resolve inside the
// project, the spec folder or the overlays folder, where one of those
// that is itself a link counts at its target, as a linked source folder
// does. A helper folder below the overlays folder is no such root. A
// missing file is fs.ErrNotExist and a link that leads elsewhere a
// *projectfs.LinkRefusal. A linked folder counts only inside the Git
// repository or a folder the user allows (see
// projectfs.CheckInsideRepository).
func ReadOverlay(path string) ([]byte, error) {
	return (*Session)(nil).ReadOverlay(path)
}

func (s *Session) ReadOverlay(path string) ([]byte, error) {
	if err := s.ProjectFileAccess().CheckInsideRepository(".", path); err != nil {
		return nil, err
	}
	return s.ProjectFileAccess().ReadLinkedFile(path, ".", config.SourceBaseDir, agnosticOverlayDir)
}

// ReadNamedFile is ReadOverlay for a file the config names by path,
// which must resolve inside the project, the spec folder, the personal
// folder or the overlays folder. An absolute path the config writes
// outside the project is read when it lies inside the Git repository or a
// folder the user allows, as any file sync reads must (see
// projectfs.CheckInsideRepository). A full path inside the project is a
// project file, link or not.
func ReadNamedFile(path string) ([]byte, error) {
	return (*Session)(nil).ReadNamedFile(path)
}

func (s *Session) ReadNamedFile(path string) ([]byte, error) {
	path = filepath.Clean(path)
	if err := s.ProjectFileAccess().CheckInsideRepository(".", path); err != nil {
		return nil, err
	}
	if filepath.IsAbs(path) && !spelledInsideProject(path) {
		data, err := projectfs.ReadRegularFile(path, projectfs.MaxFileBytes)
		return data, projectfs.ReadError(path, err)
	}
	return s.ProjectFileAccess().ReadLinkedFile(path, ".", config.SourceBaseDir, filepath.Join(config.SourceBaseDir, "local"), agnosticOverlayDir)
}

// spelledInsideProject reports whether the absolute path p names a place
// under the working directory as written, before any link in it is
// followed. The directory counts under its own spelling and its target.
func spelledInsideProject(p string) bool {
	root, err := filepath.Abs(".")
	if err != nil {
		return false
	}
	roots := []string{root}
	if real, err := filepath.EvalSymlinks(root); err == nil {
		roots = append(roots, real)
	}
	for _, r := range roots {
		if rel, err := filepath.Rel(r, p); err == nil && !config.EscapesProject(rel) {
			return true
		}
	}
	return false
}

// KnownOverlays returns every overlay a target reads, sorted by name.
func KnownOverlays() []KnownOverlay {
	out := slices.Clone(knownOverlays)
	slices.SortFunc(out, func(a, b KnownOverlay) int { return strings.Compare(a.Name, b.Name) })
	return out
}

// HelperOverlays names the `.agnostic-ai/overlays/<tool>/` directory a
// target restores helper files from.
type HelperOverlays struct{ tool string }

// NewHelperOverlays registers `<tool>/` as an overlay directory tool
// reads.
func NewHelperOverlays(tool string) HelperOverlays {
	registerOverlay(KnownOverlay{Target: tool, Name: tool + "/"})
	return HelperOverlays{tool: tool}
}
