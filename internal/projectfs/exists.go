package projectfs

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/chemaclass/agnostic-ai/internal/filealias"
)

func FileExists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

func DirExists(path string) bool {
	return DirExistsWarning(path, os.Stderr)
}

// DirExistsWarning is DirExists with a stat failure other than a missing
// path reported to warnings.
func DirExistsWarning(path string, warnings io.Writer) bool {
	info, err := os.Stat(path)
	if err != nil {
		if !errors.Is(err, fs.ErrNotExist) {
			_, _ = fmt.Fprintf(warnings, "! stat %s: %v\n", path, err)
		}
		return false
	}
	return info.IsDir()
}

func RegularFileInsideWithAccess(root, path string, files Access) bool {
	abs, err := filepath.Abs(path)
	if err != nil {
		return false
	}
	// A preview copy holds a link into .git as a link to nothing, so the
	// project's file answers.
	root, abs = AsInProject(root, abs, files)
	resolved, err := filepath.EvalSymlinks(abs)
	if err != nil {
		return false
	}
	info, err := os.Stat(resolved)
	if err != nil || !info.Mode().IsRegular() {
		return false
	}
	rel, inside := filealias.ResolvedInside(root, resolved)
	return inside && !files.CopiedFromOutside(rel)
}

// AsInProject returns root and abs, an absolute path below it, as the
// project names them when abs lies in a preview copy and the file it
// stands for exists: the copy holds some links as links to nothing, or
// to the folder the project's link leads to, so only the project's file
// says where a path lands. Outside a preview it returns them as given.
func AsInProject(root, abs string, files Access) (string, string) {
	original, ok := files.PreviewOriginal(abs)
	if !ok {
		return root, abs
	}
	base, err := filepath.Abs(root)
	if err != nil {
		return root, abs
	}
	originalRoot, ok := files.PreviewPath(base)
	if !ok {
		return root, abs
	}
	return originalRoot, original
}
