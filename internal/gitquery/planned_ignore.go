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
// root .gitignore read as text (see plannedIgnoredIn).
func ignoredWithPlan(dir, path, abs string, folder bool, project string, text []byte) ignoredResult {
	if err := ExcludeFileProblem(dir); err != nil {
		return ignoredResult{err: err}
	}
	// The folder asked from may not exist yet; the work tree holding it does.
	repo, ok := workTreeHolding(resolvedFolder(filepath.Dir(abs)))
	if !ok {
		return ignoredFresh(dir, path)
	}
	layout, err := LayoutAt(repo)
	if err != nil || !layout.HasToplevel {
		return ignoredFresh(dir, path)
	}
	ask, ok := plannedAskFor(layout.Toplevel, project, abs, folder)
	if !ok {
		return ignoredFresh(dir, path)
	}
	yes, err := plannedIgnoredIn(layout, project, text, []plannedAsk{ask})
	if err != nil {
		return ignoredResult{err: fmt.Errorf("%w in %s", err, dir)}
	}
	if yes[ask.rel] {
		return ignoredResult{ignored: true}
	}
	asked := abs
	if folder {
		asked += string(filepath.Separator)
	}
	user, err := userRulesIgnore(repo, []string{asked})
	if err != nil {
		return ignoredResult{err: fmt.Errorf("git check-ignore in %s: %w", dir, err)}
	}
	return ignoredResult{user: user[asked]}
}

// plannedAsk is a path below the top level asked about with a planned
// .gitignore.
type plannedAsk struct {
	rel, real string
	folder    bool
}

// plannedAskFor returns abs as a path below top, or false when it or the
// project lies outside top or abs is top itself.
func plannedAskFor(top, project, abs string, folder bool) (plannedAsk, bool) {
	real := filepath.Join(resolvedFolder(filepath.Dir(abs)), filepath.Base(abs))
	rel, inTop := below(top, real)
	_, projectInTop := below(top, project)
	if !inTop || !projectInTop || rel == "." {
		return plannedAsk{}, false
	}
	return plannedAsk{rel: rel, real: real, folder: folder}, true
}

// plannedIgnoredIn asks Git, in one process, which of asks it ignores
// with the project's root .gitignore read as text. Git reads ignore files
// only from a work tree, so it runs on a scratch work tree that holds the
// .gitignore of each folder above each path, the project's from text,
// against the repository's own index, exclude file and config. A missing
// file counts as a file, as one on disk does; a folder is made as a
// folder.
func plannedIgnoredIn(layout Layout, project string, text []byte, asks []plannedAsk) (map[string]bool, error) {
	top := layout.Toplevel
	relProject, _ := below(top, project)
	scratch, err := os.MkdirTemp("", "agnostic-ai-ignore-")
	if err != nil {
		return nil, fmt.Errorf("ask Git with the planned .gitignore: %w", err)
	}
	defer func() { _ = os.RemoveAll(scratch) }()
	made := map[string]bool{}
	var named []string
	for _, ask := range asks {
		for _, d := range foldersAbove(ask.rel) {
			if made[d] {
				continue
			}
			made[d] = true
			if err := os.MkdirAll(filepath.Join(scratch, d), 0o700); err != nil {
				return nil, fmt.Errorf("ask Git with the planned .gitignore: %w", err)
			}
			target := filepath.Join(scratch, d, ".gitignore")
			if d == relProject {
				err = os.WriteFile(target, text, 0o600)
			} else {
				err = copyIgnoreFile(filepath.Join(top, d, ".gitignore"), target)
			}
			if err != nil {
				return nil, fmt.Errorf("ask Git with the planned .gitignore: %w", err)
			}
		}
		if info, err := os.Lstat(ask.real); ask.folder || (err == nil && info.IsDir()) {
			if err := os.MkdirAll(filepath.Join(scratch, ask.rel), 0o700); err != nil {
				return nil, fmt.Errorf("ask Git with the planned .gitignore: %w", err)
			}
		}
		name := filepath.ToSlash(ask.rel)
		if ask.folder {
			name += "/"
		}
		named = append(named, name)
	}
	args := []string{"--git-dir", layout.GitDir, "--work-tree", scratch, "-C", scratch}
	if excludes := repoExcludesFile(top); excludes != "" {
		args = append(args, "-c", "core.excludesFile="+excludes)
	}
	// One path goes on the command line, where Git on macOS also matches
	// a decomposed accent (see asciiBelow).
	args = append(args, "check-ignore")
	if len(named) == 1 {
		args = append(args, "-q", "--", named[0])
	} else {
		args = append(args, "-z", "--stdin")
	}
	cmd := isolateGitCommand(exec.Command("git", args...))
	cmd.Env = append(cmd.Env, "LC_ALL=C")
	if len(named) > 1 {
		cmd.Stdin = strings.NewReader(strings.Join(named, "\x00") + "\x00")
	}
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	// check-ignore exits 1 when it matches nothing.
	var exit *exec.ExitError
	if err != nil && (!errors.As(err, &exit) || exit.ExitCode() != 1) {
		return nil, fmt.Errorf("git check-ignore with the planned .gitignore: %w: %s", err, strings.Join(strings.Fields(stderr.String()), " "))
	}
	yes := map[string]bool{}
	if len(named) == 1 {
		yes[asks[0].rel] = err == nil
		return yes, nil
	}
	for _, path := range strings.Split(string(out), "\x00") {
		if path != "" {
			yes[filepath.FromSlash(strings.TrimSuffix(path, "/"))] = true
		}
	}
	return yes, nil
}

// plannedPrime is a path PrimeIgnored asks with a planned .gitignore,
// with the cache key IgnoredOrFail reads.
type plannedPrime struct {
	key, asked, project string
	text                []byte
}

// primePlanned answers plans with one Git process per repository, where
// PrimeIgnored would batch them, and leaves the rest to IgnoredOrFail.
func primePlanned(plans []plannedPrime) {
	type batch struct {
		layout        Layout
		project, text string
		asks          []plannedAsk
		keys          []string
	}
	batches := map[string]*batch{}
	for _, p := range plans {
		repo, ok := workTreeHolding(filepath.Dir(p.asked))
		if !ok || !asciiBelow(repo, p.asked) || gitDirBelow(repo, filepath.Dir(p.asked)) || ExcludeFileProblem(repo) != nil {
			continue
		}
		layout, err := LayoutAt(repo)
		if err != nil || !layout.HasToplevel {
			continue
		}
		ask, ok := plannedAskFor(layout.Toplevel, p.project, p.asked, false)
		if !ok {
			continue
		}
		id := layout.Toplevel + "\x00" + p.project + "\x00" + string(p.text)
		b := batches[id]
		if b == nil {
			b = &batch{layout: layout, project: p.project, text: string(p.text)}
			batches[id] = b
		}
		b.asks, b.keys = append(b.asks, ask), append(b.keys, p.key)
	}
	for _, b := range batches {
		yes, err := plannedIgnoredIn(b.layout, b.project, []byte(b.text), b.asks)
		if err != nil {
			continue
		}
		var open []string
		for _, ask := range b.asks {
			if !yes[ask.rel] {
				open = append(open, ask.real)
			}
		}
		user, err := userRulesIgnore(b.layout.Toplevel, open)
		if err != nil {
			continue
		}
		for i, ask := range b.asks {
			ignored.seed(b.keys[i], ignoredResult{ignored: yes[ask.rel], user: user[ask.real]})
		}
	}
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

// repoExcludesFile returns the core.excludesFile the repository at top
// reads, resolved against top when relative: Git reads a relative one
// from the work tree root, which here is the scratch folder.
func repoExcludesFile(top string) string {
	out, err := isolateGitCommand(exec.Command("git", "-C", top, "config", "--path", "--get", "core.excludesFile")).Output()
	file := strings.TrimSpace(string(out))
	if err != nil || file == "" || filepath.IsAbs(file) {
		return ""
	}
	return filepath.Join(top, file)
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

// copyIgnoreFile copies the .gitignore at src to dst when it is a regular
// file. Git does not follow a link there, so a link is left out.
func copyIgnoreFile(src, dst string) error {
	info, err := os.Lstat(src)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return err
	}
	if !info.Mode().IsRegular() {
		return nil
	}
	data, err := os.ReadFile(src)
	if err != nil {
		return err
	}
	return os.WriteFile(dst, data, 0o600)
}
