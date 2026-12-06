package gitquery

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
)

// plannedIgnore is a project folder whose root .gitignore a preview copy
// holds as the real run would write it.
var plannedIgnore struct {
	mu       sync.RWMutex
	projects []string // the project as given and with its links resolved
	from     string   // the copy's .gitignore
}

// ReadIgnoreFileFrom makes each ignore question about a path in project
// read project's root .gitignore from copyRoot, until the returned func
// runs. The real run writes its fixed runtime lines there before it
// loads anything, while a preview writes them only in its copy, so
// without it the preview lets through a file the real run refuses. One
// copy at a time.
func ReadIgnoreFileFrom(copyRoot, project string) (clear func()) {
	projects := []string{filepath.Clean(project)}
	if real, err := filepath.EvalSymlinks(project); err == nil && real != projects[0] {
		projects = append(projects, real)
	}
	plannedIgnore.mu.Lock()
	plannedIgnore.projects, plannedIgnore.from = projects, filepath.Join(copyRoot, ".gitignore")
	plannedIgnore.mu.Unlock()
	return func() {
		plannedIgnore.mu.Lock()
		plannedIgnore.projects, plannedIgnore.from = nil, ""
		plannedIgnore.mu.Unlock()
	}
}

// plannedFor returns the project folder and the .gitignore text the copy
// holds for it when abs lies in that project and the text differs from
// the project's own file.
func plannedFor(abs string) (project string, text []byte, ok bool) {
	plannedIgnore.mu.RLock()
	projects, from := plannedIgnore.projects, plannedIgnore.from
	plannedIgnore.mu.RUnlock()
	if from == "" {
		return "", nil, false
	}
	in := false
	for _, p := range projects {
		if _, below := below(p, abs); below {
			in = true
			break
		}
	}
	if !in {
		return "", nil, false
	}
	info, err := os.Lstat(from)
	if err != nil || !info.Mode().IsRegular() {
		return "", nil, false
	}
	text, err = os.ReadFile(from)
	if err != nil {
		return "", nil, false
	}
	own := filepath.Join(projects[0], ".gitignore")
	if info, err := os.Lstat(own); err == nil {
		if !info.Mode().IsRegular() {
			return "", nil, false
		}
		if data, err := os.ReadFile(own); err == nil && bytes.Equal(data, text) {
			return "", nil, false
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return "", nil, false
	}
	return projects[len(projects)-1], text, true
}

// ignoredWithPlan asks Git whether it ignores abs with the project's
// root .gitignore read as text. Git reads ignore files only from a work
// tree, so it runs on a scratch work tree that holds the .gitignore of
// each folder above abs, the project's from text, against the
// repository's own index, exclude file and config. A missing file counts
// as a file, as one on disk does; a folder is made as a folder.
func ignoredWithPlan(dir, abs string, folder bool, project string, text []byte) ignoredResult {
	layout, err := LayoutAt(dir)
	if err != nil || !layout.HasToplevel {
		return ignoredFresh(dir, abs)
	}
	top := layout.Toplevel
	real := filepath.Join(resolvedFolder(filepath.Dir(abs)), filepath.Base(abs))
	rel, inTop := below(top, real)
	relProject, projectInTop := below(top, project)
	if !inTop || !projectInTop || rel == "." {
		return ignoredFresh(dir, abs)
	}
	scratch, err := os.MkdirTemp("", "agnostic-ai-ignore-")
	if err != nil {
		return ignoredResult{err: fmt.Errorf("ask Git with the planned .gitignore: %w", err)}
	}
	defer func() { _ = os.RemoveAll(scratch) }()
	for _, d := range foldersAbove(rel) {
		if err := os.MkdirAll(filepath.Join(scratch, d), 0o700); err != nil {
			return ignoredResult{err: fmt.Errorf("ask Git with the planned .gitignore: %w", err)}
		}
		target := filepath.Join(scratch, d, ".gitignore")
		if d == relProject {
			err = os.WriteFile(target, text, 0o600)
		} else {
			err = copyIgnoreFile(filepath.Join(top, d, ".gitignore"), target)
		}
		if err != nil {
			return ignoredResult{err: fmt.Errorf("ask Git with the planned .gitignore: %w", err)}
		}
	}
	if info, err := os.Lstat(real); folder || (err == nil && info.IsDir()) {
		if err := os.MkdirAll(filepath.Join(scratch, rel), 0o700); err != nil {
			return ignoredResult{err: fmt.Errorf("ask Git with the planned .gitignore: %w", err)}
		}
	}
	asked := filepath.ToSlash(rel)
	if folder {
		asked += "/"
	}
	cmd := isolateGitCommand(exec.Command("git", "--git-dir", layout.GitDir, "--work-tree", scratch, "-C", scratch, "check-ignore", "-q", "--", asked))
	cmd.Env = append(cmd.Env, "LC_ALL=C")
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	err = cmd.Run()
	if err == nil {
		return ignoredResult{ignored: true}
	}
	var exit *exec.ExitError
	if errors.As(err, &exit) && exit.ExitCode() == 1 {
		return ignoredResult{}
	}
	msg := strings.Join(strings.Fields(stderr.String()), " ")
	return ignoredResult{err: fmt.Errorf("git check-ignore with the planned .gitignore in %s: %w: %s", dir, err, msg)}
}

// resolvedFolder returns dir with its links resolved, as far up as it
// exists, since Git names the top level that way.
func resolvedFolder(dir string) string {
	if real, err := filepath.EvalSymlinks(dir); err == nil {
		return real
	}
	parent := filepath.Dir(dir)
	if parent == dir {
		return dir
	}
	return filepath.Join(resolvedFolder(parent), filepath.Base(dir))
}

// foldersAbove returns the folders from the top level down to the one
// holding rel, a path below it.
func foldersAbove(rel string) []string {
	folders := []string{"."}
	parts := strings.Split(filepath.Dir(rel), string(filepath.Separator))
	for i := range parts {
		if parts[i] == "." {
			break
		}
		folders = append(folders, filepath.Join(parts[:i+1]...))
	}
	return folders
}

// copyIgnoreFile copies the .gitignore at src to dst as Git would meet
// it: a link stays a link, which Git does not follow, and anything else
// but a regular file is left out.
func copyIgnoreFile(src, dst string) error {
	info, err := os.Lstat(src)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return err
	}
	switch {
	case info.Mode()&os.ModeSymlink != 0:
		link, err := os.Readlink(src)
		if err != nil {
			return err
		}
		return os.Symlink(link, dst)
	case info.Mode().IsRegular():
		data, err := os.ReadFile(src)
		if err != nil {
			return err
		}
		return os.WriteFile(dst, data, 0o600)
	}
	return nil
}
