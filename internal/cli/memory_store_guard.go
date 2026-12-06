package cli

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/chemaclass/agnostic-ai/internal/adapters"
	"github.com/chemaclass/agnostic-ai/internal/gitquery"
)

// guardStoreFromGit keeps facts that were private to a tool out of Git. It
// refuses a store with files Git tracks, and adds the store to
// info/exclude when Git would track new files there, if the store is in
// the working directory's repository. A store outside any repository
// needs nothing.
func guardStoreFromGit(store string) error {
	pattern, recheck, err := storeGitExclusion(store, "")
	if err != nil || pattern == "" {
		return err
	}
	if err := adapters.ExcludeFromGit(pattern); err != nil {
		return err
	}
	return recheck()
}

// storeGitExclusion is the decision guardStoreFromGit acts on, made
// without writing: the info/exclude pattern the store needs, or "" for
// none, and a check that Git no longer tracks the store once the
// pattern is in place. here is the folder whose repository may take the
// pattern, or "" for the working directory.
func storeGitExclusion(store, here string) (pattern string, recheck func() error, err error) {
	store, err = effectiveMemoryPath(store)
	if err != nil {
		return "", nil, err
	}
	repo := existingAncestor(store)
	if out, err := exec.Command("git", gitquery.Args("-C", repo, "ls-files", "--", store)...).Output(); err == nil && len(bytes.TrimSpace(out)) > 0 {
		return "", nil, fmt.Errorf("%s holds files Git tracks, so imported facts would reach a commit; untrack them with `git rm -r --cached %s`", filepath.ToSlash(store), filepath.ToSlash(store))
	}
	// Import writes facts, the index, its record, its lock, and temporary
	// files; a rule that ignores only Markdown leaves the rest committable.
	probes := []string{memoryIndexFile, memoryImportRecord, memoryDeclineRecord, ".lock", ".fact.md.0.tmp"}
	trackable := func() bool {
		for _, name := range probes {
			if gitWouldTrack(repo, filepath.Join(store, name)) {
				return true
			}
		}
		return false
	}
	if !trackable() {
		return "", nil, nil
	}
	top, err := exec.Command("git", gitquery.Args("-C", repo, "rev-parse", "--show-toplevel")...).Output()
	if err != nil {
		return "", nil, fmt.Errorf("%s: %w", repo, err)
	}
	args := []string{"rev-parse", "--show-toplevel"}
	if here != "" {
		args = append([]string{"-C", here}, args...)
	}
	cur, err := exec.Command("git", gitquery.Args(args...)...).Output()
	if err != nil || canonicalDir(strings.TrimSpace(string(cur))) != canonicalDir(strings.TrimSpace(string(top))) {
		return "", nil, fmt.Errorf("%s: the Git repository in %s would track it; ignore the folder there first", filepath.ToSlash(store), strings.TrimSpace(string(top)))
	}
	rel, err := filepath.Rel(canonicalDir(strings.TrimSpace(string(top))), canonicalDir(store))
	if err != nil {
		return "", nil, fmt.Errorf("%s: %w", store, err)
	}
	recheck = func() error {
		if trackable() {
			return fmt.Errorf("%s: Git would still track it; ignore the folder in .gitignore", filepath.ToSlash(store))
		}
		return nil
	}
	return "/" + filepath.ToSlash(rel) + "/", recheck, nil
}

// Resolve existing parents too, since a new store may live below a symlink.
func effectiveMemoryPath(path string) (string, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return "", fmt.Errorf("%s: %w", path, err)
	}
	ancestor := abs
	var tail []string
	for {
		if _, err := os.Lstat(ancestor); err == nil {
			resolved, err := filepath.EvalSymlinks(ancestor)
			if err != nil {
				return "", fmt.Errorf("%s: %w", ancestor, err)
			}
			for _, t := range slices.Backward(tail) {
				resolved = filepath.Join(resolved, t)
			}
			return resolved, nil
		} else if !errors.Is(err, fs.ErrNotExist) {
			return "", fmt.Errorf("%s: %w", ancestor, err)
		}
		parent := filepath.Dir(ancestor)
		if parent == ancestor {
			return "", fmt.Errorf("%s: no existing parent", path)
		}
		tail = append(tail, filepath.Base(ancestor))
		ancestor = parent
	}
}

// gitWouldTrack reports whether the repository holding dir would track a
// new file at path: Git reports the path as not ignored. Outside a
// repository it reports false.
func gitWouldTrack(dir, path string) bool {
	// Git cannot say, so the store is taken as one it would track: the
	// guard adds its exclusion, which is the cautious answer.
	if gitquery.ExcludeFileProblem(dir) != nil {
		return true
	}
	err := exec.Command("git", gitquery.Args("-C", dir, "check-ignore", "-q", path)...).Run()
	var exit *exec.ExitError
	return errors.As(err, &exit) && exit.ExitCode() == 1
}

// memoryStoreLockWait bounds how long a command waits for the store lock.
const memoryStoreLockWait = 5 * time.Second

// lockMemoryStore serializes imports and index rebuilds in one store until the returned function runs.
func lockMemoryStore(store string) (func(), error) {
	path := filepath.Join(store, ".lock")
	file, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE, 0o600)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	release, err := lockProjectFileUntil(file, time.Now().Add(memoryStoreLockWait), 50*time.Millisecond)
	if err != nil {
		_ = file.Close()
		return nil, fmt.Errorf("lock %s: %w", path, err)
	}
	return release, nil
}
