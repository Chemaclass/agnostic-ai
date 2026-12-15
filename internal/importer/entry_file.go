package importer

import (
	"io/fs"
	"os"
	"path/filepath"

	"github.com/chemaclass/agnostic-ai/internal/adapters"
	"github.com/chemaclass/agnostic-ai/internal/filealias"
	"github.com/chemaclass/agnostic-ai/internal/projectfs"
)

type importAllEntryPoints struct {
	root    string
	skipped map[string]bool
}

func (im Importer) WithImportAll(root string) Importer {
	scope := im.SourceScope()
	scope.all = &importAllEntryPoints{root: root, skipped: map[string]bool{}}
	return im.WithSourceScope(scope)
}

func (im Importer) importAllRoot() string {
	if all := im.SourceScope().all; all != nil {
		return all.root
	}
	return ""
}

// skippedByImportAll reports whether `import all` skips path, a native
// file or, with dir, a folder: one that does not resolve inside root.
// It notes each skipped path once. Outside `import all` nothing is
// skipped. A link that leads where sync refuses one stops either import
// first (see checkImportNativeLinks), so what is left is a file that is
// not a regular one, such as a pipe, or an outside folder holding no
// file.
func (im Importer) skippedByImportAll(root, path string, dir bool) bool {
	all := im.SourceScope().all
	if all == nil {
		return false
	}
	kind := "file"
	if dir {
		if dirInsideWithAccess(root, path, im.Files) {
			return false
		}
		kind = "folder"
	} else if projectfs.RegularFileInsideWithAccess(root, path, im.Files) {
		return false
	}
	if _, err := os.Lstat(path); err == nil && !all.skipped[path] {
		all.skipped[path] = true
		im.output().Summaryf("  ! skipped %s: not a %s inside the project\n", path, kind)
	}
	return true
}

// dirInside reports whether path resolves, through any links, to a
// folder inside root.
func dirInsideWithAccess(root, path string, files projectfs.Access) bool {
	abs, err := filepath.Abs(path)
	if err != nil {
		return false
	}
	root, abs = projectfs.AsInProject(root, abs, files)
	resolved, err := filepath.EvalSymlinks(abs)
	if err != nil {
		return false
	}
	if info, err := os.Stat(resolved); err != nil || !info.IsDir() {
		return false
	}
	_, inside := filealias.ResolvedInside(root, resolved)
	return inside
}

// readEntryFile reads a project file an importer copies into the sources.
// Under `import all`, which runs on detection alone, a file that is not a
// regular file inside root reads as fs.ErrNotExist, noted once. Either
// import refuses a file that is a link sync would refuse in a spec (see
// checkImportEntryRead).
//
// The project-local instructions and model tiers blocks sync appends to
// entry points are dropped here, before any importer mirrors or slices
// the file: the local text is git-ignored, and the tiers come from the
// config alone.
//
// An entry point sync wrote from the current unfenced AGNOSTIC_AI.md
// alone reads as fs.ErrNotExist too: it holds nothing the sources lack.
// For a fenced source, mirrorMainFile keeps it and reports it unchanged.
func (im Importer) readEntryFile(root, path string) ([]byte, error) {
	data, err := im.readProjectEntryFile(root, path)
	if err != nil {
		return nil, err
	}
	if synced, fenced := im.syncedSharedBody(root, path, string(data)); synced && !fenced {
		return nil, fs.ErrNotExist
	}
	return data, nil
}

// readProjectEntryFile is readEntryFile without the synced-body check.
// It serves a reader of a generated block the shared body leaves out,
// such as the code review section, whose source may be gone even when
// the body is not.
func (im Importer) readProjectEntryFile(root, path string) ([]byte, error) {
	if err := checkImportEntryReadWithAccess(root, path, im.Files); err != nil {
		return nil, err
	}
	if !im.skippedByImportAll(root, path, false) {
		data, err := im.readRegular(path)
		if err != nil {
			return nil, err
		}
		for _, marker := range adapters.UnterminatedNativeMarkers(string(data)) {
			im.output().Summaryf("  ! %s: %s has no end marker; import drops the text after it\n", path, marker)
		}
		if adapters.LocalBlockInCodeFence(string(data)) {
			im.output().Summaryf("  ! %s: a local block inside a code example was dropped so private text stays out of the shared files; to keep the example, write the marker in inline code\n", path)
		}
		return []byte(adapters.StripModelTiers(adapters.StripLocalInstructions(string(data)))), nil
	}
	return nil, fs.ErrNotExist
}
