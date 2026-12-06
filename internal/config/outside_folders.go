package config

import (
	"errors"
	"os"
	"path/filepath"
	"strings"

	"go.yaml.in/yaml/v3"

	"github.com/chemaclass/agnostic-ai/internal/errs"
	"github.com/chemaclass/agnostic-ai/internal/gitquery"
)

// OutsideFoldersKey is the agnostic-ai.local.yaml key that lists the
// folders outside the Git repository sync may read.
const OutsideFoldersKey = "sync.allow-outside-folders"

// CheckInsideRepository refuses path, a source folder or a file sync
// reads for the project at root, when it resolves outside the top folder
// of the project's Git work tree and outside every folder
// agnostic-ai.local.yaml lists under OutsideFoldersKey: a cloned
// repository can point a sources path, a linked spec folder or a linked
// overlays folder at the user's own files, which sync would copy into
// generated files. A repository cannot commit that list for the user, so
// a tracked agnostic-ai.local.yaml allows nothing. Git is asked only for
// a path that leaves the project. Without a repository nothing is
// refused; when Git fails to name the top folder, a path outside the
// project is. A path that does not exist is left to the read.
func CheckInsideRepository(root, path string) error {
	absRoot, err := filepath.Abs(root)
	if err != nil {
		return err
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		return err
	}
	if original, ok := previewProjectPath(abs); ok {
		// A preview copy has no repository and holds a plain folder where
		// the project holds a link, so the project's own path is checked.
		projectRoot, rootOK := previewProjectPath(absRoot)
		if _, err := os.Lstat(original); err != nil || !rootOK {
			return nil
		}
		name := path
		if filepath.IsAbs(path) {
			name = original
		}
		err := checkInsideRepository(name, projectRoot, original)
		if _, refused := errors.AsType[*LinkRefusal](err); refused {
			return err
		}
		return nil
	}
	return checkInsideRepository(path, absRoot, abs)
}

// previewProjectPath returns the project path abs stands for when it lies
// in a preview copy, whichever way the preview registered the copy.
func previewProjectPath(abs string) (string, bool) {
	if original, ok := originalOf(abs); ok {
		return original, true
	}
	return gitquery.ProjectPath(abs)
}

func checkInsideRepository(name, root, abs string) error {
	real, _, err := resolvePath(abs, "")
	if err != nil {
		return refuseRead(name, "refusing to read %s: %v", name, err)
	}
	if _, err := os.Stat(real); err != nil {
		return nil
	}
	realRoot, _, err := resolvePath(root, "")
	if err != nil {
		return refuseRead(name, "refusing to read %s: %v", name, err)
	}
	if isWithin(realRoot, real) {
		return nil
	}
	top, found, err := gitquery.RepositoryTop(root)
	if !found {
		return nil
	}
	if err != nil {
		return refuseRead(name, "refusing to read %s: it leads to %s, outside the project, and Git could not name the top folder of the repository to check it against; fix this Git error, then run the command again: %v", name, real, err)
	}
	realTop, _, err := resolvePath(top, "")
	if err != nil {
		return refuseRead(name, "refusing to read %s: %v", name, err)
	}
	if isWithin(realTop, real) {
		return nil
	}
	allowed, note := outsideFolders(root)
	for _, folder := range allowed {
		if isWithin(folder, real) {
			return nil
		}
	}
	return refuseRead(name, "refusing to read %s: it leads to %s, outside the Git repository at %s; if you trust that folder, list it under %s in %s%s", name, real, top, OutsideFoldersKey, LocalOverrideFileName, note)
}

// outsideFolders returns the folders agnostic-ai.local.yaml of the
// project at root lists under OutsideFoldersKey, with their links
// followed. note explains, for a refusal, why a list on disk counts for
// nothing.
func outsideFolders(root string) (folders []string, note string) {
	path := filepath.Join(root, LocalOverrideFileName)
	if _, err := os.Lstat(path); err != nil {
		return nil, ""
	}
	tracked, err := gitquery.TrackedOnDisk(path)
	if err != nil {
		return nil, " (Git could not say whether it tracks " + LocalOverrideFileName + ", so its list counts for nothing: " + err.Error() + ")"
	}
	if tracked {
		return nil, " (" + LocalOverrideFileName + " is committed to the repository, so its list counts for nothing; untrack it with git rm --cached " + LocalOverrideFileName + ")"
	}
	data, err := ReadConfigFile(root, path)
	if err != nil {
		return nil, ""
	}
	var local struct {
		Sync struct {
			AllowOutsideFolders []string `yaml:"allow-outside-folders"`
		} `yaml:"sync"`
	}
	if yaml.Unmarshal(data, &local) != nil {
		return nil, ""
	}
	for _, entry := range local.Sync.AllowOutsideFolders {
		if entry == "" {
			continue
		}
		if !filepath.IsAbs(entry) {
			entry = filepath.Join(root, entry)
		}
		if real, _, err := resolvePath(entry, ""); err == nil {
			folders = append(folders, real)
		}
	}
	return folders, ""
}

// validateOutsideFolders rejects OutsideFoldersKey in the shared config,
// which a cloned repository writes, and an entry that names no folder.
func validateOutsideFolders(folders []string, base map[string]any, basePath, source string) error {
	if sync, ok := base["sync"].(map[string]any); ok {
		if _, set := sync["allow-outside-folders"]; set {
			return errs.Coded(errs.CodeConfigDecode, "%s: %s is personal, since a cloned repository could list your own folders in it; move it to %s", basePath, OutsideFoldersKey, LocalOverrideFileName)
		}
	}
	for _, folder := range folders {
		if strings.TrimSpace(folder) == "" || strings.ContainsAny(folder, "\r\n") {
			return errs.Coded(errs.CodeConfigDecode, "%s: %s: %q is not a folder path; write one path per entry", source, OutsideFoldersKey, folder)
		}
	}
	return nil
}
