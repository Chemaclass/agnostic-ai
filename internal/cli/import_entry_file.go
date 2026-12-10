package cli

import (
	"io/fs"
	"os"
	"path/filepath"

	"github.com/chemaclass/agnostic-ai/internal/adapters"
	"github.com/chemaclass/agnostic-ai/internal/projectfs"
)

// importAllSkippedEntryFiles is non-nil while `import all` runs, and
// holds the entry files it already skipped so each is noted once.
// Sequential use only, like importRunSources.
var importAllSkippedEntryFiles map[string]bool

// importAllRoot is the project `import all` runs in, set with
// importAllSkippedEntryFiles.
var importAllRoot string

// skippedByImportAll reports whether `import all` skips path, a native
// file or, with dir, a folder: one that does not resolve inside root.
// It notes each skipped path once. Outside `import all` nothing is
// skipped. A link that leads where sync refuses one stops either import
// first (see checkImportNativeLinks), so what is left is a file that is
// not a regular one, such as a pipe, or an outside folder holding no
// file.
func (im importer) skippedByImportAll(root, path string, dir bool) bool {
	if importAllSkippedEntryFiles == nil {
		return false
	}
	kind := "file"
	if dir {
		if dirInsideWithAccess(root, path, im.files) {
			return false
		}
		kind = "folder"
	} else if regularFileInsideWithAccess(root, path, im.files) {
		return false
	}
	if _, err := os.Lstat(path); err == nil && !importAllSkippedEntryFiles[path] {
		importAllSkippedEntryFiles[path] = true
		importRunOutput().Summaryf("  ! skipped %s: not a %s inside the project\n", path, kind)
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
	root, abs = asInProject(root, abs, files)
	resolved, err := filepath.EvalSymlinks(abs)
	if err != nil {
		return false
	}
	if info, err := os.Stat(resolved); err != nil || !info.IsDir() {
		return false
	}
	_, inside := resolvedInside(root, resolved)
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
func readEntryFile(root, path string) ([]byte, error) {
	return readEntryFileWithAccess(root, path, projectfs.Access{})
}

func readEntryFileWithAccess(root, path string, files projectfs.Access) ([]byte, error) {
	data, err := readProjectEntryFileWithAccess(root, path, files)
	if err != nil {
		return nil, err
	}
	if synced, fenced := syncedSharedBodyWithAccess(root, path, string(data), files); synced && !fenced {
		return nil, fs.ErrNotExist
	}
	return data, nil
}

// readProjectEntryFileWithAccess is readEntryFile without the synced-body check.
// It serves a reader of a generated block the shared body leaves out,
// such as the code review section, whose source may be gone even when
// the body is not.
func readProjectEntryFileWithAccess(root, path string, files projectfs.Access) ([]byte, error) {
	im := importer{files: files}
	if err := checkImportEntryReadWithAccess(root, path, files); err != nil {
		return nil, err
	}
	if !im.skippedByImportAll(root, path, false) {
		data, err := im.readRegular(path)
		if err != nil {
			return nil, err
		}
		for _, marker := range adapters.UnterminatedNativeMarkers(string(data)) {
			importRunOutput().Summaryf("  ! %s: %s has no end marker; import drops the text after it\n", path, marker)
		}
		if adapters.LocalBlockInCodeFence(string(data)) {
			importRunOutput().Summaryf("  ! %s: a local block inside a code example was dropped so private text stays out of the shared files; to keep the example, write the marker in inline code\n", path)
		}
		return []byte(adapters.StripModelTiers(adapters.StripLocalInstructions(string(data)))), nil
	}
	return nil, fs.ErrNotExist
}
