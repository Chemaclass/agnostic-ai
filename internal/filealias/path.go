package filealias

import (
	"path/filepath"
	"strings"
)

// ResolvedPath makes a path absolute and follows its links. If only its
// parent resolves, the result joins that parent and the original file name.
func ResolvedPath(path string) string {
	abs, err := filepath.Abs(path)
	if err != nil {
		return path
	}
	if real, err := filepath.EvalSymlinks(abs); err == nil {
		return real
	}
	if dir, err := filepath.EvalSymlinks(filepath.Dir(abs)); err == nil {
		return filepath.Join(dir, filepath.Base(abs))
	}
	return abs
}

// PathBelow returns the relative path and whether path is lexically
// inside base or names base itself.
func PathBelow(base, path string) (string, bool) {
	rel, err := filepath.Rel(base, path)
	return rel, err == nil && RelativePathBelow(rel)
}

// RelativePathBelow reports whether a cleaned relative path, such as a
// successful filepath.Rel result, stays at or below its base.
func RelativePathBelow(rel string) bool {
	return rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}
