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
// reads for the project at root, when it resolves outside the project
// folder and outside every folder agnostic-ai.local.yaml lists under
// OutsideFoldersKey, unless it lies in the project's Git work tree and
// the repository holding it tracks every file there: a cloned
// repository can point a sources path, a linked spec folder or a linked
// overlays folder at the user's own files, which sync would copy into
// generated files. A repository cannot commit that list for the user, so
// a tracked agnostic-ai.local.yaml allows nothing. Git is asked only for
// a path that leaves the project. Without a repository nothing is
// refused; when Git fails to name the top folder, a path outside the
// project is. A path that does not exist is left to the read.
func CheckInsideRepository(root, path string) error {
	return checkInside(root, path, "read", nil)
}

// CheckFolderInsideRepository is CheckInsideRepository for a folder sync
// reads only some files of: reads names a file sync would read there,
// so a stray file such as .DS_Store, which sync never opens, does not
// make the folder refused. A nil reads counts every file.
func CheckFolderInsideRepository(root, path string, reads func(path string) bool) error {
	return checkInside(root, path, "read", reads)
}

// CheckWriteInsideRepository is CheckInsideRepository for a folder a
// command writes into, such as a source folder import fills: a cloned
// repository could otherwise have it plant files in the user's own
// folders. A folder that does not exist yet is checked too.
func CheckWriteInsideRepository(root, path string) error {
	return checkInside(root, path, "write into", nil)
}

func checkInside(root, path, verb string, reads func(string) bool) error {
	write := verb != "read"
	absRoot, err := filepath.Abs(root)
	if err != nil {
		return err
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		return err
	}
	// A preview copy has no repository, so the project it copies answers:
	// for a path the copy holds, the project's own path, since the copy
	// holds a plain folder where the project holds a link, even before the
	// run the preview plans creates it; for a path outside the copy, the
	// path itself.
	if projectRoot, ok := previewProjectPath(absRoot); ok {
		name, target, present := path, abs, !write
		if original, inCopy := previewProjectPath(abs); inCopy {
			if _, err := os.Stat(abs); err != nil && !write {
				return nil
			}
			target, present = original, false
			if filepath.IsAbs(path) {
				name = original
			}
		}
		err := checkInsideRepository(verb, name, projectRoot, target, present, reads)
		if _, refused := errors.AsType[*LinkRefusal](err); refused {
			return err
		}
		return nil
	}
	return checkInsideRepository(verb, path, absRoot, abs, !write, reads)
}

// previewProjectPath returns the project path abs stands for when it lies
// in a preview copy, whichever way the preview registered the copy.
func previewProjectPath(abs string) (string, bool) {
	if original, ok := originalOf(abs); ok {
		return original, true
	}
	return gitquery.ProjectPath(abs)
}

// checkInsideRepository is CheckInsideRepository for abs, named name in
// a refusal. present leaves a path that does not exist to the read.
func checkInsideRepository(verb, name, root, abs string, present bool, reads func(string) bool) error {
	real, _, err := resolvePath(abs, "")
	if err != nil {
		return refuseRead(name, "refusing to %s %s: %v", verb, name, err)
	}
	if _, err := os.Stat(real); err != nil && present {
		return nil
	}
	realRoot, _, err := resolvePath(root, "")
	if err != nil {
		return refuseRead(name, "refusing to %s %s: %v", verb, name, err)
	}
	if isWithin(realRoot, real) {
		return nil
	}
	top, found, err := gitquery.RepositoryTop(root)
	if !found {
		return nil
	}
	if err != nil {
		return refuseRead(name, "refusing to %s %s: it leads to %s, outside the project, and Git could not name the top folder of the repository to check it against; fix this Git error, then run the command again: %v", verb, name, real, err)
	}
	realTop, _, err := resolvePath(top, "")
	if err != nil {
		return refuseRead(name, "refusing to %s %s: %v", verb, name, err)
	}
	inRepository := isWithin(realTop, real)
	// A write lands where Git shows the new files; a read outside the
	// project folder needs every file there tracked.
	if inRepository && verb != "read" {
		return nil
	}
	var untracked, holder string
	if inRepository {
		untracked, holder, err = untrackedBelow(real, reads)
		if err == nil && holder != "" && untracked == "" {
			return nil
		}
	}
	allowed, note := outsideFolders(root)
	for _, folder := range allowed {
		if isWithin(folder, real) {
			return nil
		}
	}
	_, link, _ := resolvePath(abs, realRoot)
	where := " is"
	if real != abs {
		where = " leads to " + real + ", which is"
	}
	trust := trustFolder(real, link)
	if !inRepository {
		return refuseRead(name, "refusing to %s %s: it%s outside the Git repository at %s; if you trust %s, list it under %s in %s%s", verb, name, where, top, trust, OutsideFoldersKey, LocalOverrideFileName, note)
	}
	if err != nil || holder == "" {
		return refuseRead(name, "refusing to read %s: it leads to %s, outside the project folder, and Git could not say whether its repository tracks it; fix this Git error, or if you trust %s, list it under %s in %s: %v", name, real, trust, OutsideFoldersKey, LocalOverrideFileName, err)
	}
	return untrackedRefusal(name, where, holder, untracked, trust, note)
}

func untrackedRefusal(name, where, holder, untracked, trust, note string) error {
	return refuseRead(name, "refusing to read %s: it%s outside the project folder, and the repository at %s does not track %s; if you trust %s, list it under %s in %s, or commit the files there%s", name, where, holder, untracked, trust, OutsideFoldersKey, LocalOverrideFileName, note)
}

// untrackedBelow returns the innermost repository holding real and the
// first path at or below real its index does not hold, so a file outside
// the project folder loads only when its repository tracks it: a project
// inside a home folder kept in Git could otherwise name the user's
// untracked files. Git is asked about the names the disk lists, so a
// path spelled in another letter case is judged as the file it opens. A
// path that does not exist yet, as a folder a preview plans, is
// untracked. The personal folder inside a spec folder is left to its own
// layer's check. holder is empty when no work tree holds real.
func untrackedBelow(real string, reads func(string) bool) (untracked, holder string, err error) {
	info, statErr := os.Stat(real)
	dir := real
	switch {
	case statErr != nil:
		dir, _ = existingAbove(real)
		if dir == "" {
			return "", "", statErr
		}
	case !info.IsDir():
		dir = filepath.Dir(real)
	}
	dir = diskSpelling(dir)
	top, found, err := gitquery.RepositoryTop(dir)
	if !found || err != nil {
		return "", "", err
	}
	realTop, _, err := resolvePath(top, "")
	if err != nil || !isWithin(realTop, dir) {
		return "", "", err
	}
	switch {
	case statErr != nil:
		return real, realTop, nil
	case !info.IsDir():
		tracked, err := gitquery.TrackedOnDisk(real)
		if err != nil || tracked {
			return "", realTop, err
		}
		return real, realTop, nil
	}
	personal := filepath.Join(dir, "local")
	skip := func(path string, isDir bool) bool {
		if filepath.Base(dir) == SourceBaseDir && pathWithin(personal, path) {
			return true
		}
		return !isDir && reads != nil && !reads(path)
	}
	untracked, err = gitquery.FirstUntracked(realTop, dir, skip)
	return untracked, realTop, err
}

// trustFolder is the folder a refusal of real asks the user to list: the
// target of link, the first link along the path inside the project, so a
// linked personal or spec folder is listed once rather than one source
// folder at a time. A file stands for the folder holding it.
func trustFolder(real, link string) string {
	if link != "" {
		if target, _, err := resolvePath(link, ""); err == nil {
			real = target
		}
	}
	if info, err := os.Stat(real); err == nil && !info.IsDir() {
		return filepath.Dir(real)
	}
	return real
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
	// Without a repository no commit can hold the file.
	tracked := false
	_, found, err := gitquery.RepositoryTop(root)
	if found && err == nil {
		tracked, err = gitquery.TrackedOnDisk(path)
	}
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
		if strings.HasPrefix(folder, "~") {
			return errs.Coded(errs.CodeConfigDecode, "%s: %s: %q starts with ~, which sync does not expand; write the full path", source, OutsideFoldersKey, folder)
		}
	}
	return nil
}
