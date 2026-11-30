package filealias

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"unicode"
)

type Cache struct {
	info    map[string]os.FileInfo
	entries map[string][]os.DirEntry
}

func (c *Cache) Match(path string, info os.FileInfo, paths []string) (string, error) {
	if c.info == nil {
		c.info = make(map[string]os.FileInfo)
		c.entries = make(map[string][]os.DirEntry)
	}
	if info == nil {
		info = c.pathInfo(path)
	}
	if info == nil {
		return "", nil
	}
	for _, output := range paths {
		if !strings.EqualFold(filepath.Base(path), filepath.Base(output)) {
			continue
		}
		current := c.pathInfo(output)
		if current != nil && os.SameFile(info, current) {
			same, err := c.sameEntry(path, output)
			if err != nil {
				return "", err
			}
			if same {
				return output, nil
			}
		}
	}
	return "", nil
}

func (c *Cache) pathInfo(path string) os.FileInfo {
	info, ok := c.info[path]
	if !ok {
		// Compare links themselves so distinct links to one target stay distinct.
		info, _ = os.Lstat(path)
		c.info[path] = info
	}
	return info
}

func (c *Cache) sameEntry(path, output string) (bool, error) {
	dir, outputDir := filepath.Dir(path), filepath.Dir(output)
	parent, outputParent := c.pathInfo(dir), c.pathInfo(outputDir)
	if parent == nil || outputParent == nil || !os.SameFile(parent, outputParent) {
		return false, nil
	}
	name, outputName := filepath.Base(path), filepath.Base(output)
	if name == outputName {
		return true, nil
	}
	children, ok := c.entries[dir]
	if !ok {
		var err error
		children, err = os.ReadDir(dir)
		if err != nil {
			return false, fmt.Errorf("%s: %w", dir, err)
		}
		c.entries[dir] = children
	}
	var foundPath, foundOutput bool
	for _, child := range children {
		foundPath = foundPath || child.Name() == name
		foundOutput = foundOutput || child.Name() == outputName
	}
	// Two recorded spellings are separate directory entries even when hard-linked.
	return !foundPath || !foundOutput, nil
}

// CaseInsensitive reports whether the filesystem holding root finds an
// entry under a name that differs only in letter case. It probes an entry
// of root, or failing that, root and its parents.
func CaseInsensitive(root string) bool {
	if entries, err := os.ReadDir(root); err == nil {
		for _, e := range entries {
			if found, ok := findsOtherCase(root, e.Name()); ok {
				return found
			}
		}
	}
	abs, err := filepath.Abs(root)
	if err != nil {
		return false
	}
	for dir := abs; filepath.Dir(dir) != dir; dir = filepath.Dir(dir) {
		if found, ok := findsOtherCase(filepath.Dir(dir), filepath.Base(dir)); ok {
			return found
		}
	}
	return false
}

// findsOtherCase reports whether dir finds name with its letter case
// swapped, and false for ok when name has no letter to swap.
func findsOtherCase(dir, name string) (found, ok bool) {
	swapped := swapCase(name)
	if swapped == name {
		return false, false
	}
	a, err := os.Lstat(filepath.Join(dir, name))
	if err != nil {
		return false, !os.IsNotExist(err)
	}
	b, err := os.Lstat(filepath.Join(dir, swapped))
	return err == nil && os.SameFile(a, b), true
}

func swapCase(s string) string {
	return strings.Map(func(r rune) rune {
		if u := unicode.ToUpper(r); u != r {
			return u
		}
		return unicode.ToLower(r)
	}, s)
}
