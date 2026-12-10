package filealias

import (
	"path/filepath"
	"slices"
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

// IsBelow reports whether path is lexically inside base or names base
// itself.
func IsBelow(base, path string) bool {
	_, inside := PathBelow(base, path)
	return inside
}

// RelativePathBelow reports whether a cleaned relative path, such as a
// successful filepath.Rel result, stays at or below its base.
func RelativePathBelow(rel string) bool {
	return rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

// ResolvedInside reports whether resolved, a path with its symlinks
// already resolved, sits inside root, and returns it relative to root.
func ResolvedInside(root, resolved string) (string, bool) {
	absRoot, err := filepath.Abs(root)
	if err != nil {
		return "", false
	}
	base, err := filepath.EvalSymlinks(absRoot)
	if err != nil {
		return "", false
	}
	rel, inside := PathBelow(base, resolved)
	if !inside {
		return "", false
	}
	return rel, true
}

// PathWithin reports whether cp is dir itself or a descendant of it. Both
// operands are cleaned so a relative watched root ("./.agnostic-ai/rules")
// and an absolute event path compare on equal footing.
func PathWithin(dir, cp string) bool {
	dir, err := filepath.Abs(dir)
	if err != nil {
		return false
	}
	cp, err = filepath.Abs(cp)
	if err != nil {
		return false
	}
	_, below := PathBelow(dir, cp)
	return below
}

func RealAbs(path string) (string, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	return filepath.EvalSymlinks(abs)
}

// ResolveSymlinks follows every symlink in the absolute path p. When p
// does not exist, it resolves the deepest existing ancestor and re-appends
// the missing tail, so an unsynced file under a linked directory resolves
// the same way as the directory.
func ResolveSymlinks(p string) string {
	var tail []string
	for dir := p; ; dir = filepath.Dir(dir) {
		if resolved, err := filepath.EvalSymlinks(dir); err == nil {
			for _, t := range slices.Backward(tail) {
				resolved = filepath.Join(resolved, t)
			}
			return resolved
		}
		if filepath.Dir(dir) == dir {
			return p
		}
		tail = append(tail, filepath.Base(dir))
	}
}

// LexicallyUnder reports whether path lies strictly inside dir by its
// spelling alone, with no case folding or link resolution.
func LexicallyUnder(path, dir string) bool {
	return strings.HasPrefix(path, dir+string(filepath.Separator))
}
