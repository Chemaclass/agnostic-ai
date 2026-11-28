package authority

import (
	"errors"
	"io/fs"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/chemaclass/agnostic-ai/internal/spec"
)

// Bounds of the project walk that resolves file patterns.
const (
	matchFileLimit   = 5000
	matchSampleLimit = 5
)

// skippedDirs are never walked: they hold dependencies, build output,
// or version control data rather than project files.
var skippedDirs = map[string]bool{".git": true, "node_modules": true, "vendor": true, "dist": true}

// namedTopDirs are the top-level folders the file patterns name
// outright, such as `vendor` in `vendor/**`. The walk enters those even
// when it would skip them, so a pattern about one is counted.
func namedTopDirs(patterns []string) map[string]bool {
	named := map[string]bool{}
	for _, pattern := range patterns {
		first, _, _ := strings.Cut(strings.TrimPrefix(pattern, "/"), "/")
		if first != "" && !hasWildcard(first) {
			named[strings.ToLower(first)] = true
		}
	}
	return named
}

// projectFiles lists up to matchFileLimit files under root, as
// slash-separated paths relative to root, and whether the walk stopped
// at the limit. keep names the top-level folders it enters although
// skippedDirs lists them.
func projectFiles(root string, keep map[string]bool) ([]string, bool) {
	var files []string
	truncated := false
	errStop := errors.New("limit reached")
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			if path == root {
				return err
			}
			return nil
		}
		if d.IsDir() {
			kept := filepath.Dir(path) == root && keep[strings.ToLower(d.Name())]
			if path != root && skippedDirs[d.Name()] && !kept {
				return filepath.SkipDir
			}
			return nil
		}
		if len(files) == matchFileLimit {
			truncated = true
			return errStop
		}
		rel, relErr := filepath.Rel(root, path)
		if relErr != nil {
			return nil
		}
		files = append(files, filepath.ToSlash(rel))
		return nil
	})
	if err != nil && !errors.Is(err, errStop) {
		return nil, false
	}
	return files, truncated
}

// matchPattern resolves a file pattern against the walked files. A file
// matches when it or one of its parent directories matches, as a
// protected path covers every file under it, and case is ignored as
// spec.ProtectGroup.Match ignores it.
func matchPattern(pattern string, files []string, truncated bool) *Matches {
	re, err := regexp.Compile(strings.ToLower(spec.ProtectPatternRegexp(pattern)))
	if err != nil {
		return nil
	}
	m := &Matches{Samples: []string{}, Truncated: truncated}
	for _, f := range files {
		if !matchesWithParents(re, strings.ToLower(f)) {
			continue
		}
		m.Count++
		if len(m.Samples) < matchSampleLimit {
			m.Samples = append(m.Samples, f)
		}
	}
	return m
}
