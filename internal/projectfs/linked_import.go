package projectfs

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// ReadImportedFile reads path, an `@path` line sync inlines in an
// instructions file of the project at root. The path may lead outside
// the project by its own spelling, with `..` or as an absolute path, so a
// project inside a larger repository can import a file above it, though
// never into a Git folder, whose config can hold a remote URL with a
// token (see inOuterGitFolder). It may not leave the project through a
// link: a cloned repository can commit one to copy the user's own files
// into a generated file. A path that leaves the project must name a file
// its repository tracks, or land in a folder the user
// allows (see checkInWorkTree). A path that lands inside the project is read
// under ReadLinkedFile's rule, so it must not lead into a Git folder
// either. Nor may the path name a file Git ignores, such as .env, which
// a cloned repository can name before the user creates it (see
// CheckIgnoredInclude).
func ReadImportedFile(path, root string) ([]byte, error) {
	return (Access{}).ReadImportedFile(path, root)
}

func (access Access) ReadImportedFile(path, root string) ([]byte, error) {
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
	opened := path
	if !inside && !filepath.IsAbs(path) {
		// A preview copy sits in a temp folder, so a relative path that
		// climbs out of it reads where it leads from the project, and a
		// path that comes back into the project reads the copy's file.
		if projectRaw, ok := access.previewProjectRaw(path); ok {
			project, isCopy := access.previewProjectPath(absRoot)
			realProject, _, projectErr := resolvePath(project, "")
			projectReal, projectLink, err := resolvePath(projectRaw, realProject)
			if isCopy && projectErr == nil && err == nil {
				if rel, err := filepath.Rel(realProject, projectReal); err == nil && isWithin(realProject, projectReal) {
					opened = filepath.Join(absRoot, rel)
					if real, link, err = resolvePath(opened, realRoot); err != nil {
						return nil, refuseRead(path, "refusing to read %s: %v", path, err)
					}
					inside = isWithin(realRoot, real)
				} else {
					real, link, realRoot, opened = projectReal, projectLink, realProject, projectRaw
				}
			}
		}
	}
	if link == "" {
		if !inside && inOuterGitFolder(realRoot, real) {
			return nil, refuseRead(path, "refusing to read %s: it leads to %s, inside a Git folder", path, real)
		}
		if err := access.checkIgnoredFile(path, real); err != nil {
			return nil, err
		}
		if !inside {
			if err := access.checkInWorkTree(path, absOrSelf(opened), absRoot, real); err != nil {
				return nil, err
			}
		}
		if !inside {
			data, err := access.ReadRegularFile(opened, MaxFileBytes)
			if pathErr, ok := errors.AsType[*fs.PathError](err); ok && pathErr.Path == opened {
				pathErr.Path = path
			}
			return data, ReadError(path, err)
		}
		return access.ReadLinkedFile(opened, root)
	}
	name, _ := filepath.Rel(realRoot, link)
	if !inside {
		return nil, refuseRead(path, "refusing to read %s: %s is a link, and the path leads to %s, outside the project; replace it with a copy of the file", path, name, real)
	}
	if inGitFolder(realRoot, real) {
		return nil, refuseRead(path, "refusing to read %s: %s is a link, and the path leads to %s, inside a Git folder", path, name, real)
	}
	if err := access.checkIgnoredFile(path, real); err != nil {
		return nil, err
	}
	// A path such as `link/../x` climbs from the link's target, which
	// ReadLinkedFile, cleaning the path first, would not follow, so it
	// reads where the path really leads.
	return access.ReadLinkedFile(real, root)
}

// previewProjectRaw spells path, relative to the working folder of a
// preview copy, as the project the copy stands for opens it.
func (access Access) previewProjectRaw(path string) (string, bool) {
	cwd, err := os.Getwd()
	if err != nil {
		return "", false
	}
	project, ok := access.previewProjectPath(cwd)
	if !ok {
		return "", false
	}
	return project + string(filepath.Separator) + path, true
}

// checkInWorkTree refuses path, an `@path` line that leads by its
// spelling to real, outside the project at root, when no repository
// tracks real and the user-level config does not list a folder holding
// it under OutsideFoldersKey: a cloned repository could name a file such
// as ~/.aws/credentials or /etc/hosts, which a home folder kept in Git
// may neither ignore nor show, and sync would copy it into a generated
// file. spelled is path made absolute as it is opened. A missing file is
// left to the read.
func (access Access) checkInWorkTree(path, spelled, root, real string) error {
	project := root
	if original, ok := access.previewProjectPath(root); ok {
		project = original
	}
	if _, found, _ := access.Git.RepositoryTop(project); !found {
		return access.checkUserAllows("read", path, spelled, real, filepath.Dir(real))
	}
	// A .git entry Git cannot read, such as a stale worktree file, holds
	// no work tree: Git fails there and would ignore nothing.
	top, found, gitErr := access.Git.RepositoryTop(filepath.Dir(real))
	inWorkTree := found && gitErr == nil && isWithin(top, real)
	var untracked, holder string
	var trackErr error
	if inWorkTree {
		if _, err := os.Lstat(real); err != nil {
			return nil
		}
		untracked, holder, trackErr = access.untrackedBelow(real, nil)
		if trackErr == nil && holder != "" && untracked == "" {
			return nil
		}
	}
	allowed, file, note := access.userOutsideFolders()
	for _, folder := range allowed {
		if isWithin(folder, real) {
			return nil
		}
	}
	if inWorkTree {
		where := " is"
		if spelled != real {
			where = " leads to " + real + ", which is"
		}
		if trackErr != nil || holder == "" {
			return refuseRead(path, "refusing to read %s: it leads to %s, outside the project folder, and Git could not say whether its repository tracks it; fix this Git error, or if you trust %s, list it under %s in %s: %v", path, real, filepath.Dir(real), OutsideFoldersKey, file, trackErr)
		}
		return untrackedRefusal(path, where, holder, untracked, filepath.Dir(real), file, note)
	}
	if found && gitErr != nil {
		return refuseRead(path, "refusing to read %s: it leads to %s, outside the project, and Git could not name the repository holding it to check its ignore rules; fix this Git error, or list the folder under %s in %s, then run the command again: %v", path, real, OutsideFoldersKey, file, gitErr)
	}
	where := " is"
	if spelled != real {
		where = " leads to " + real + ", which is"
	}
	return refuseRead(path, "refusing to read %s: it%s outside every Git repository, where no ignore rule can mark it private; if you trust %s, list it under %s in %s%s", path, where, filepath.Dir(real), OutsideFoldersKey, file, note)
}

// inOuterGitFolder reports whether real, a resolved path outside the
// project at realRoot, lies in a Git folder: one inGitFolder finds by
// its name, or any folder above real that Git would take for a Git
// directory, such as a bare clone (`mirror.git`), a folder `git clone
// --separate-git-dir` made, or the target of a `.git` link. A Git
// directory that holds the project, as a bare clone holds the worktrees
// added inside it, counts too, unless the path goes on into another
// checkout there (see inGitDirHoldingProject).
func inOuterGitFolder(realRoot, real string) bool {
	if inGitFolder(realRoot, real) {
		return true
	}
	for dir := real; !pathWithin(dir, realRoot); dir = filepath.Dir(dir) {
		if looksLikeGitDir(dir) {
			return true
		}
		if filepath.Dir(dir) == dir {
			return false
		}
	}
	return inGitDirHoldingProject(realRoot, real)
}

// inGitDirHoldingProject reports whether real lies in a Git directory
// above the project at realRoot, but not in a checkout inside it: a
// folder there with its own .git, as a worktree added inside a bare
// clone has, is a work tree, not part of the Git directory.
func inGitDirHoldingProject(realRoot, real string) bool {
	for gitDir := filepath.Dir(realRoot); ; gitDir = filepath.Dir(gitDir) {
		if pathWithin(gitDir, real) && looksLikeGitDir(gitDir) && !inCheckoutBelow(gitDir, real) {
			return true
		}
		if filepath.Dir(gitDir) == gitDir {
			return false
		}
	}
}

// inCheckoutBelow reports whether a folder between top and path is the
// top of a checkout: its .git is a folder, or a file naming a Git
// directory (see GitDirs).
func inCheckoutBelow(top, path string) bool {
	for dir := filepath.Dir(path); dir != top && pathWithin(top, dir); dir = filepath.Dir(dir) {
		if _, _, ok := GitDirs(dir); ok {
			return true
		}
	}
	return false
}

// looksLikeGitDir reports whether dir holds what Git looks for in a Git
// directory: a HEAD file, or a link to a ref as an older repository may
// keep, and either objects and refs folders or, for a linked worktree's,
// a commondir file.
func looksLikeGitDir(dir string) bool {
	if !isHead(filepath.Join(dir, "HEAD")) {
		return false
	}
	if isRegularFile(filepath.Join(dir, "commondir")) {
		return true
	}
	return isDir(filepath.Join(dir, "objects")) && isDir(filepath.Join(dir, "refs"))
}

// isHead reports whether path is a file, or a link to a ref, which Git
// reads as HEAD even while the ref does not exist yet.
func isHead(path string) bool {
	info, err := os.Lstat(path)
	if err != nil {
		return false
	}
	if info.Mode()&fs.ModeSymlink == 0 {
		return isRegularFile(path)
	}
	target, err := os.Readlink(path)
	return err == nil && strings.HasPrefix(filepath.ToSlash(target), "refs/")
}

func isRegularFile(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.Mode().IsRegular()
}

func isDir(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.IsDir()
}

// PrimeImportedFiles asks Git, once per repository, whether it ignores
// each of paths, the files `@path` lines name for ReadImportedFile at
// root, so the reads that follow find the answers instead of starting
// one Git process per file. It also keeps the listing of each folder the
// names are spelled from until the returned function is called, which the
// caller does once the reads are done. A path that cannot be resolved is
// left to its own read to report.
func PrimeImportedFiles(paths []string, root string) (release func()) {
	return (Access{}).PrimeImportedFiles(paths, root)
}

func (access Access) PrimeImportedFiles(paths []string, root string) (release func()) {
	release = holdDirListings()
	absRoot, err := filepath.Abs(root)
	if err != nil {
		return release
	}
	realRoot, _, err := resolvePath(absRoot, "")
	if err != nil {
		return release
	}
	var reals []string
	for _, path := range paths {
		raw, err := openedPath(path, false)
		if err != nil {
			continue
		}
		if real, _, err := resolvePath(raw, realRoot); err == nil {
			reals = append(reals, real)
		}
	}
	access.primeIgnored(reals)
	return release
}

// PrimeIncludedFiles is PrimeImportedFiles for the files CheckIgnoredInclude
// is asked about, found as it finds them.
func PrimeIncludedFiles(paths []string) (release func()) {
	return (Access{}).PrimeIncludedFiles(paths)
}

func (access Access) PrimeIncludedFiles(paths []string) (release func()) {
	release = holdDirListings()
	var reals []string
	for _, path := range paths {
		abs, err := filepath.Abs(path)
		if err != nil {
			continue
		}
		if real, _, err := resolvePath(abs, ""); err == nil {
			reals = append(reals, real)
		}
	}
	access.primeIgnored(reals)
	return release
}

// primeIgnored asks Git about each of reals, resolved files, in one call
// per repository. A file below a folder Git reads as a repository is left
// to its own check, which fails there where the work tree's answer would
// not.
func (access Access) primeIgnored(reals []string) {
	memo := map[string]bool{}
	var ask []string
	for _, real := range reals {
		if !gitLookAlikeAbove(filepath.Dir(real), memo) {
			ask = append(ask, diskSpelling(real))
		}
	}
	if len(ask) > 0 {
		access.Git.PrimeIgnored(ask)
	}
}

func gitLookAlikeAbove(dir string, memo map[string]bool) bool {
	if v, ok := memo[dir]; ok {
		return v
	}
	v := looksLikeGitDir(dir)
	if parent := filepath.Dir(dir); !v && parent != dir {
		v = gitLookAlikeAbove(parent, memo)
	}
	memo[dir] = v
	return v
}

func absOrSelf(path string) string {
	if abs, err := filepath.Abs(path); err == nil {
		return abs
	}
	return path
}
