package config

import (
	"os"
	"path/filepath"
)

// ReadImportedFile reads path, an `@path` line sync inlines in an
// instructions file of the project at root. The path may lead outside
// the project by its own spelling, with `..` or as an absolute path, so a
// project inside a larger repository can import a file above it. It may
// not leave the project through a link: a cloned repository can commit
// one to copy the user's own files into a generated file. A path that
// lands inside the project is read under ReadLinkedFile's rule, so it
// must not lead into a Git folder either. Nor may the path name a file
// Git ignores, such as .env, which a cloned repository can name before
// the user creates it (see CheckIgnoredInclude).
func ReadImportedFile(path, root string) ([]byte, error) {
	absRoot, err := filepath.Abs(root)
	if err != nil {
		return nil, err
	}
	realRoot, _, err := resolvePath(absRoot, "")
	if err != nil {
		return nil, refuseRead(path, "refusing to read %s: %v", path, err)
	}
	raw, err := openedPath(path, false)
	if err != nil {
		return nil, err
	}
	real, link, err := resolvePath(raw, realRoot)
	if err != nil {
		return nil, refuseRead(path, "refusing to read %s: %v", path, err)
	}
	inside := isWithin(realRoot, real)
	if link == "" {
		if err := checkIgnoredFile(path, real); err != nil {
			return nil, err
		}
		if !inside {
			return os.ReadFile(path)
		}
		return ReadLinkedFile(path, root)
	}
	name, _ := filepath.Rel(realRoot, link)
	if !inside {
		return nil, refuseRead(path, "refusing to read %s: %s is a link, and the path leads to %s, outside the project; replace it with a copy of the file", path, name, real)
	}
	if inGitFolder(realRoot, real) {
		return nil, refuseRead(path, "refusing to read %s: %s is a link, and the path leads to %s, inside a Git folder", path, name, real)
	}
	if err := checkIgnoredFile(path, real); err != nil {
		return nil, err
	}
	// A path such as `link/../x` climbs from the link's target, which
	// ReadLinkedFile, cleaning the path first, would not follow, so it
	// reads where the path really leads.
	return ReadLinkedFile(real, root)
}
