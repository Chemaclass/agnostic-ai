// Package gitquery answers the Git questions sync asks while it emits:
// where the repository lives, whether it tracks a file, whether it
// ignores a path. Each answer is cached until Reset, so one run starts
// each Git process once however many adapters ask.
package gitquery

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"unicode/utf8"

	"github.com/chemaclass/agnostic-ai/internal/filealias"
)

func isolateGitCommand(cmd *exec.Cmd) *exec.Cmd {
	cmd.Args = append(cmd.Args[:1:1], Args(cmd.Args[1:]...)...)
	cmd.Env = append(cmd.Env, IsolatedEnv(os.Environ())...)
	return cmd
}

// Args puts the options every Git call needs before args. They stop Git
// from running a command the repository names in its own config: the
// core.fsmonitor command on a status read, and gpg.program on a log of a
// signed commit when log.showSignature is on.
func Args(args ...string) []string {
	return append([]string{"-c", "core.fsmonitor=false", "-c", "log.showSignature=false"}, args...)
}

// IsolatedEnv drops the variables that point Git at another repository,
// so Git finds the repository from its working folder. The result is never
// nil, so an exec.Cmd given it does not fall back to the parent's variables.
func IsolatedEnv(environ []string) []string {
	env := make([]string, 0, len(environ))
	for _, value := range environ {
		key, _, _ := strings.Cut(value, "=")
		switch strings.ToUpper(key) {
		case "GIT_DIR", "GIT_WORK_TREE", "GIT_INDEX_FILE", "GIT_COMMON_DIR":
			continue
		}
		env = append(env, value)
	}
	return env
}

// ShortRevision keeps the first twelve characters of a revision.
func ShortRevision(revision string) string {
	if len(revision) > 12 {
		return revision[:12]
	}
	return revision
}

// Layout is what Git reports about the repository around one folder.
type Layout struct {
	GitDir    string
	CommonDir string
	// Prefix is the folder's path from the top level, with a trailing slash.
	Prefix string
	// Toplevel is the work tree root. HasToplevel is false in a bare
	// repository, which has none.
	Toplevel    string
	HasToplevel bool
}

var errNoAnswer = errors.New("git gave no usable answer")

type entry[T any] struct {
	once sync.Once
	val  T
}

type memo[T any] struct {
	mu sync.Mutex
	m  map[string]*entry[T]
}

func (c *memo[T]) get(key string, compute func() T) T {
	c.mu.Lock()
	if c.m == nil {
		c.m = map[string]*entry[T]{}
	}
	e, ok := c.m[key]
	if !ok {
		e = &entry[T]{}
		c.m[key] = e
	}
	c.mu.Unlock()
	e.once.Do(func() { e.val = compute() })
	return e.val
}

// seed stores val for key unless key already has an answer, or is
// being answered.
func (c *memo[T]) seed(key string, val T) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.m == nil {
		c.m = map[string]*entry[T]{}
	}
	if _, ok := c.m[key]; ok {
		return
	}
	e := &entry[T]{val: val}
	e.once.Do(func() {})
	c.m[key] = e
}

// has reports whether key has an answer, or is being answered.
func (c *memo[T]) has(key string) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	_, ok := c.m[key]
	return ok
}

func (c *memo[T]) reset() {
	c.mu.Lock()
	c.m = nil
	c.mu.Unlock()
}

type layoutResult struct {
	layout Layout
	err    error
}

type listResult struct {
	nonEmpty bool
	err      error
}

type filesResult struct {
	paths []string
	err   error
	// lstats holds what os.Lstat reports for each of paths, read when
	// first asked: a link with letters outside ASCII is compared with
	// every entry, and each link after it reads the same answers.
	lstats []lazyStat
}

type lazyStat struct {
	once sync.Once
	info os.FileInfo
}

// lstatEntry is os.Lstat for an index entry, counted in tests.
var lstatEntry = os.Lstat

// lstat returns what os.Lstat reports for the entry at i, below top,
// or nil when the disk does not hold it.
func (r filesResult) lstat(top string, i int) os.FileInfo {
	s := &r.lstats[i]
	s.once.Do(func() {
		if info, err := lstatEntry(filepath.Join(top, filepath.FromSlash(r.paths[i]))); err == nil {
			s.info = info
		}
	})
	return s.info
}

type ignoredResult struct {
	// ignored is Git's own answer; user is set when a committed `!` line
	// re-includes a path the user's own rules ignore (see userRulesIgnore).
	ignored, user bool
	err           error
}

type matchResult struct {
	matched map[string]IgnoreMatch
	err     error
}

var (
	layouts       memo[layoutResult]
	tracked       memo[listResult]
	trackedFiles  memo[filesResult]
	trackedOnDisk memo[listResult]
	ignored       memo[ignoredResult]
	ignoredBy     memo[matchResult]
	excludesFiles memo[string]
	userRules     memo[userRuleSet]
	listings      memo[listingResult]
	untrackedTree memo[treeResult]
)

// Reset forgets every cached answer. Call it when a run starts, so a
// repository that changed since the last run is read again.
func Reset() {
	layouts.reset()
	tracked.reset()
	trackedFiles.reset()
	trackedOnDisk.reset()
	ignored.reset()
	ignoredBy.reset()
	excludesFiles.reset()
	userRules.reset()
	listings.reset()
	untrackedTree.reset()
}

func absKey(dir string) string {
	return (*Query)(nil).absKey(dir)
}

func (queries *Query) absKey(dir string) string {
	if dir == "" {
		dir = "."
	}
	if abs, err := filepath.Abs(dir); err == nil {
		if mapped, ok := queries.inProject(abs); ok {
			return mapped
		}
		return abs
	}
	return dir
}

// below reports whether path is root or lies under it, with its path
// from root.
func below(root, path string) (string, bool) {
	rel, ok := filealias.PathBelow(root, path)
	if !ok {
		return "", false
	}
	return rel, true
}

// inProject returns the project path the absolute path abs stands for
// when it lies in the active copy.
func (queries *Query) inProject(abs string) (string, bool) {
	if queries == nil {
		return "", false
	}
	for _, root := range queries.copies {
		if rel, ok := below(root, abs); ok {
			return filepath.Join(queries.project, rel), true
		}
	}
	return "", false
}

// copyRootFor returns the root of the active copy, spelled as asked
// spells it, when top is the project the copy stands for. A repository
// whose top level is above the project has no folder in the copy.
func (queries *Query) copyRootFor(top, asked string) (string, bool) {
	if queries == nil {
		return "", false
	}
	project := queries.project
	if real, err := filepath.EvalSymlinks(project); err == nil {
		project = real
	}
	if real, err := filepath.EvalSymlinks(top); err == nil {
		top = real
	}
	if top != project {
		return "", false
	}
	for _, root := range queries.copies {
		if _, ok := below(root, asked); ok {
			return root, true
		}
	}
	return "", false
}

// LayoutAt returns the repository layout around dir, one Git process per
// folder per run. It fails outside a repository.
func LayoutAt(dir string) (Layout, error) {
	return (*Query)(nil).LayoutAt(dir)
}

func (queries *Query) LayoutAt(dir string) (Layout, error) {
	key := queries.absKey(dir)
	r := layouts.get(key, func() layoutResult {
		layout, err := queries.LayoutAtFresh(context.Background(), key)
		return layoutResult{layout: layout, err: err}
	})
	return r.layout, r.err
}

// LayoutAtFresh reads the current repository layout without using the run
// cache. Canceling ctx kills the git process.
func LayoutAtFresh(ctx context.Context, dir string) (Layout, error) {
	return (*Query)(nil).LayoutAtFresh(ctx, dir)
}

func (queries *Query) LayoutAtFresh(ctx context.Context, dir string) (Layout, error) {
	key := queries.absKey(dir)
	// With --show-toplevel last, a bare repository still prints the other
	// three answers before rev-parse fails, so one process serves every case.
	out, err := isolateGitCommand(exec.CommandContext(ctx, "git", "-C", key, "rev-parse", "--path-format=absolute", "--git-dir", "--git-common-dir", "--show-prefix", "--show-toplevel")).Output()
	if err != nil && len(out) == 0 {
		return Layout{}, err
	}
	parts := strings.Split(strings.TrimSuffix(string(out), "\n"), "\n")
	for i := range parts {
		parts[i] = strings.TrimSuffix(parts[i], "\r")
	}
	switch {
	case err == nil && len(parts) == 4:
		return Layout{GitDir: parts[0], CommonDir: parts[1], Prefix: parts[2], Toplevel: parts[3], HasToplevel: true}, nil
	case err != nil && len(parts) == 3:
		return Layout{GitDir: parts[0], CommonDir: parts[1], Prefix: parts[2]}, nil
	}
	return Layout{}, errNoAnswer
}

// Toplevel returns the work tree root around dir.
func Toplevel(dir string) (string, error) {
	return (*Query)(nil).Toplevel(dir)
}

func (queries *Query) Toplevel(dir string) (string, error) {
	l, err := queries.LayoutAt(dir)
	if err != nil {
		return "", err
	}
	if !l.HasToplevel {
		return "", errNoAnswer
	}
	if asked, err := filepath.Abs(dir); err == nil {
		if _, mapped := queries.inProject(asked); mapped {
			// The caller compares its own paths with the answer, so it gets
			// the root of the copy, or no answer when Git's is above it.
			top, ok := queries.copyRootFor(l.Toplevel, asked)
			if !ok {
				return "", errNoAnswer
			}
			return top, nil
		}
	}
	return l.Toplevel, nil
}

// RepositoryTop returns the top folder of the work tree around dir, a
// folder of the project itself, not of a preview copy. found is false
// when no folder at or above dir could hold a repository; err is set when
// one could and Git names no top folder, as in a bare or broken one.
func RepositoryTop(dir string) (string, bool, error) {
	return (*Query)(nil).RepositoryTop(dir)
}

func (queries *Query) RepositoryTop(dir string) (top string, found bool, err error) {
	abs, err := filepath.Abs(dir)
	if err != nil {
		return "", true, err
	}
	if noGitAbove(abs) {
		return "", false, nil
	}
	l, err := queries.LayoutAt(abs)
	if err != nil {
		// Git's message holds the remedy, such as the safe.directory line.
		if exit, ok := errors.AsType[*exec.ExitError](err); ok {
			if msg := strings.Join(strings.Fields(string(exit.Stderr)), " "); msg != "" {
				return "", true, fmt.Errorf("%w: %s", err, msg)
			}
		}
		return "", true, err
	}
	if !l.HasToplevel {
		return "", true, errNoAnswer
	}
	return l.Toplevel, true, nil
}

// ProjectPath returns the original path for abs when it is inside this query's copy.
func (queries *Query) ProjectPath(abs string) (string, bool) {
	return queries.inProject(abs)
}

// Tracked reports whether the index of the repository at root holds a
// file at rel (a slash path). The error is set when Git could not answer.
func Tracked(root, rel string) (bool, error) {
	return (*Query)(nil).Tracked(root, rel)
}

func (queries *Query) Tracked(root, rel string) (bool, error) {
	key := queries.absKey(root) + "\x00" + rel
	r := tracked.get(key, func() listResult {
		out, err := isolateGitCommand(exec.Command("git", "-C", queries.absKey(root), "ls-files", "--", rel)).Output()
		return listResult{nonEmpty: len(out) != 0, err: err}
	})
	return r.nonEmpty, r.err
}

// TrackedAnyCase is Tracked for a disk that opens one file under other
// spellings of its name: another letter case, or a look-alike letter such
// as the long s in .claude/ſettings.local.json. The disk decides, not
// core.ignorecase, which a clone can set either way. Git matches names only
// as written or by ASCII letter case, so the check lists what the index
// holds at the file's depth and asks the disk whether any entry is the
// file. On a case-sensitive disk it is Tracked.
func TrackedAnyCase(root, rel string) (bool, error) {
	return (*Query)(nil).TrackedAnyCase(root, rel)
}

func (queries *Query) TrackedAnyCase(root, rel string) (bool, error) {
	if !queries.diskIgnoresCase(root) {
		return queries.Tracked(root, rel)
	}
	layout, err := queries.LayoutAt(root)
	if err != nil {
		return false, err
	}
	if !layout.HasToplevel {
		return false, errNoAnswer
	}
	// From the top level: Git compares the folders above the starting one
	// letter for letter, so .CLAUDE/ in the index would not match .claude/.
	full := layout.Prefix + rel
	if same, err := queries.Tracked(root, ":(top,literal,icase)"+full); err != nil || same {
		return same, err
	}
	target, err := os.Stat(filepath.Join(queries.absKey(root), filepath.FromSlash(rel)))
	if err != nil {
		return false, nil
	}
	// Every folder above the file may be spelled another way in the index,
	// and Git folds only ASCII letters, so the disk compares the entries
	// at the file's depth.
	index, err := indexAtDepth(layout.Toplevel, strings.Count(full, "/"))
	if err != nil {
		return false, err
	}
	for _, p := range index.paths {
		if info, err := os.Stat(filepath.Join(layout.Toplevel, filepath.FromSlash(p))); err == nil && os.SameFile(target, info) {
			return true, nil
		}
	}
	return false, nil
}

// indexAtDepth lists the index entries of the work tree at top that lie
// depth folders below it, as the index spells them, once per run.
func indexAtDepth(top string, depth int) (filesResult, error) {
	// In glob mode * stops at a slash.
	spec := ":(top,glob)" + strings.Repeat("*/", depth) + "*"
	r := trackedFiles.get(top+"\x00"+spec, func() filesResult {
		out, err := isolateGitCommand(exec.Command("git", "-C", top, "ls-files", "-z", "--", spec)).Output()
		var paths []string
		for _, p := range strings.Split(string(out), "\x00") {
			if p != "" {
				paths = append(paths, p)
			}
		}
		return filesResult{paths: paths, err: err, lstats: make([]lazyStat, len(paths))}
	})
	if r.err != nil {
		return filesResult{}, fmt.Errorf("git ls-files %s in %s: %w", spec, top, r.err)
	}
	return r, nil
}

// TrackedOnDisk reports whether the index of the innermost repository
// around path, an absolute path, holds an entry the disk opens as the
// file at path. A link counts as itself, not as the file it leads to.
// Git cannot be asked: on macOS it turns a decomposed accent in a name
// it is given into the precomposed letter, which is not the name an
// index written on Linux holds, so it reports a tracked `cafe\u0301.md`
// as ignored once an ignore line matches `caf\u00e9.md`. The disk
// decides instead, as in TrackedAnyCase, whatever spelling the index
// uses for the file or the folders above it. A path that is missing
// counts only under the name as written. It fails outside a work tree.
// Each path is answered once per run.
func TrackedOnDisk(path string) (bool, error) {
	return (*Query)(nil).TrackedOnDisk(path)
}

func (queries *Query) TrackedOnDisk(path string) (bool, error) {
	r := trackedOnDisk.get(queries.absKey(filepath.Dir(path))+"\x00"+path, func() listResult {
		yes, err := queries.trackedOnDiskFresh(path)
		return listResult{nonEmpty: yes, err: err}
	})
	return r.nonEmpty, r.err
}

func (queries *Query) trackedOnDiskFresh(path string) (bool, error) {
	dir := filepath.Dir(path)
	layout, err := queries.LayoutAt(dir)
	if err != nil {
		return false, fmt.Errorf("find the repository around %s: %w", dir, err)
	}
	if !layout.HasToplevel {
		return false, fmt.Errorf("find the work tree around %s: %w", dir, errNoAnswer)
	}
	if mapped, ok := queries.inProject(filepath.Clean(path)); ok {
		path = mapped
	}
	rel := layout.Prefix + filepath.Base(path)
	index, err := indexAtDepth(layout.Toplevel, strings.Count(rel, "/"))
	if err != nil {
		return false, err
	}
	want, statErr := os.Lstat(path)
	for i, p := range index.paths {
		if p == rel {
			return true, nil
		}
		// Two ASCII names are one file only when they differ in letter
		// case, so the disk is asked about few entries.
		if statErr != nil || (isASCII(p) && isASCII(rel) && !strings.EqualFold(p, rel)) {
			continue
		}
		if info := index.lstat(layout.Toplevel, i); info != nil && os.SameFile(want, info) {
			return true, nil
		}
	}
	return false, nil
}

func isASCII(s string) bool {
	for i := range len(s) {
		if s[i] >= utf8.RuneSelf {
			return false
		}
	}
	return true
}

// diskIgnoresCase reports whether dir answers to its own name in another
// letter case. A name without letters cannot tell, so it counts as yes:
// the extra match only blocks more.
func (queries *Query) diskIgnoresCase(dir string) bool {
	abs := queries.absKey(dir)
	base := filepath.Base(abs)
	swapped := strings.ToUpper(base)
	if swapped == base {
		swapped = strings.ToLower(base)
	}
	if swapped == base {
		return true
	}
	info, err := os.Stat(abs)
	if err != nil {
		return true
	}
	other, err := os.Stat(filepath.Join(filepath.Dir(abs), swapped))
	return err == nil && os.SameFile(info, other)
}

// Ignored reports whether Git ignores path, a slash path or a folder
// with a trailing separator, in the repository at root. A Git that
// cannot answer counts as not ignoring it (see IgnoredOrFail).
func Ignored(root, path string) bool {
	return (*Query)(nil).Ignored(root, path)
}

func (queries *Query) Ignored(root, path string) bool {
	return queries.ignoredAnswer(root, path).ignored
}

// IgnoredOrFail is Ignored for a check that must not let a file through
// when Git cannot answer: Git runs inside a work tree and fails, as it
// does in a checkout another user owns (safe.directory) or from a
// folder it reads as a bare repository. Then it returns the failure.
// Without Git, or outside any work tree, nothing is ignored. Unlike
// Ignored, which says what Git would commit, it also counts a path the
// user's own rules ignore when a committed `!` line re-includes it,
// since the readers that ask it guard files that may hold secrets.
func IgnoredOrFail(root, path string) (bool, error) {
	return (*Query)(nil).IgnoredOrFail(root, path)
}

func (queries *Query) IgnoredOrFail(root, path string) (bool, error) {
	r := queries.ignoredAnswer(root, path)
	return r.ignored || r.user, r.err
}

func (queries *Query) ignoredAnswer(root, path string) ignoredResult {
	if filepath.IsAbs(path) {
		if mapped, ok := queries.inProject(filepath.Clean(path)); ok {
			if strings.HasSuffix(path, string(filepath.Separator)) {
				mapped += string(filepath.Separator)
			}
			path = mapped
		}
	}
	dir := queries.absKey(root)
	abs := path
	if !filepath.IsAbs(abs) {
		abs = filepath.Join(dir, filepath.FromSlash(path))
	}
	key := dir + "\x00" + path
	if project, text, ok := queries.plannedFor(filepath.Clean(abs)); ok {
		folder := strings.HasSuffix(path, "/") || strings.HasSuffix(path, string(filepath.Separator))
		return ignored.get(plannedIgnoreKey(key, project, text), func() ignoredResult {
			return queries.ignoredWithPlan(dir, path, filepath.Clean(abs), folder, project, text)
		})
	}
	return ignored.get(key, func() ignoredResult {
		return queries.ignoredFresh(dir, path)
	})
}

func ignoredFresh(dir, path string) ignoredResult {
	return (*Query)(nil).ignoredFresh(dir, path)
}

func (queries *Query) ignoredFresh(dir, path string) ignoredResult {
	if err := queries.ExcludeFileProblem(dir); err != nil {
		return ignoredResult{err: err}
	}
	// -v -n names the rule that decides, so an ignoring rule is told
	// apart from a `!` line or no rule, where the user's rules still
	// decide (see userRulesIgnore).
	cmd := isolateGitCommand(exec.Command("git", "-C", dir, "check-ignore", "-v", "-n", "--", path))
	// English messages, so "not a git repository" can be told apart.
	cmd.Env = append(cmd.Env, "LC_ALL=C")
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	var exit *exec.ExitError
	if err == nil || (errors.As(err, &exit) && exit.ExitCode() == 1) {
		line, _, _ := strings.Cut(stdout.String(), "\n")
		pattern, ok := verbosePattern(line)
		if err == nil && (!ok || (pattern != "" && !strings.HasPrefix(pattern, "!"))) {
			// An answer that does not parse counts as ignored.
			return ignoredResult{ignored: true}
		}
		abs := path
		if !filepath.IsAbs(abs) {
			abs = filepath.Join(dir, abs)
			if strings.HasSuffix(path, "/") || strings.HasSuffix(path, string(filepath.Separator)) {
				abs += string(filepath.Separator)
			}
		}
		yes, err := queries.userRulesIgnore(dir, []string{abs})
		if err != nil {
			return ignoredResult{err: fmt.Errorf("git check-ignore in %s: %w", dir, err)}
		}
		return ignoredResult{user: yes[abs]}
	}
	if exit == nil {
		// Git did not run, which is an answer: nothing is ignored.
		return ignoredResult{}
	}
	// One line, keeping a hint such as the safe.directory command.
	msg := strings.Join(strings.Fields(stderr.String()), " ")
	// Only Git's own opening counts: a folder Git reads as a repository
	// can make it print a config value, text a cloned repository chose.
	if strings.HasPrefix(msg, "fatal: not a git repository") || !inWorkTree(dir) {
		return ignoredResult{}
	}
	return ignoredResult{err: fmt.Errorf("git check-ignore in %s: %w: %s", dir, err, msg)}
}

// inWorkTree reports whether dir or a folder above it holds a .git
// entry, a work tree root, without asking Git, which is what failed. A
// folder inside a .git folder is in none: Git fails there as outside a
// work tree, and the readers refuse such a file on their own.
func inWorkTree(dir string) bool {
	for _, part := range strings.Split(filepath.ToSlash(dir), "/") {
		if strings.EqualFold(part, ".git") {
			return false
		}
	}
	for {
		if _, err := os.Lstat(filepath.Join(dir, ".git")); err == nil {
			return true
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return false
		}
		dir = parent
	}
}

// PrimeIgnored asks Git whether it ignores each of paths, absolute file
// paths, with one Git process per repository, and keeps each answer for
// Ignored(filepath.Dir(path), path). Each path goes to the innermost
// work tree holding it, found by its .git entry. A path outside any work
// tree, with nothing above it that Git could read as a repository, is
// answered as not ignored, as Ignored reads Git's failure there. A path
// below a folder that looks like one (see
// gitDirBelow), with letters outside ASCII below its work tree (see
// asciiBelow), or in a repository whose check fails is left
// for Ignored to ask on its own, as is one already answered. Where
// Git, started in the path's folder, would not find that work tree, as
// below a mount point or a GIT_CEILING_DIRECTORIES entry, Ignored says
// no and the work tree answers instead, which can only refuse more.
func PrimeIgnored(paths []string) {
	(*Query)(nil).PrimeIgnored(paths)
}

func (queries *Query) PrimeIgnored(paths []string) {
	var plans []plannedPrime
	byRepo := map[string][]string{}
	keyOf := map[string]string{}
	for _, path := range paths {
		if !filepath.IsAbs(path) {
			continue
		}
		asked := path
		if mapped, ok := queries.inProject(filepath.Clean(path)); ok {
			asked = mapped
		}
		key := queries.absKey(filepath.Dir(path)) + "\x00" + asked
		if _, dup := keyOf[asked]; dup {
			continue
		}
		if project, text, planned := queries.plannedFor(filepath.Clean(asked)); planned {
			key = plannedIgnoreKey(key, project, text)
			if !ignored.has(key) {
				plans = append(plans, plannedPrime{key: key, asked: filepath.Clean(asked), project: project, text: text})
			}
			continue
		}
		if ignored.has(key) {
			continue
		}
		repo, ok := workTreeHolding(filepath.Dir(asked))
		if !ok {
			// With no .git entry above, and no folder above that Git could
			// read as a repository, Git fails here as outside a work tree,
			// which ignoredFresh reads as "not ignored", without the
			// process (see inWorkTree). Below a folder named .git, or one
			// that looks like a Git folder, Git may still find a work tree
			// and answer, so those are left to Ignored.
			if noGitAbove(filepath.Dir(asked)) {
				ignored.seed(key, ignoredResult{})
			}
			continue
		}
		if !asciiBelow(repo, asked) || gitDirBelow(repo, filepath.Dir(asked)) {
			continue
		}
		keyOf[asked] = key
		byRepo[repo] = append(byRepo[repo], asked)
	}
	queries.primePlanned(plans)
	for repo, asked := range byRepo {
		yes, user, err := queries.ignoredIn(repo, asked)
		if err != nil {
			continue
		}
		for _, path := range asked {
			ignored.seed(keyOf[path], ignoredResult{ignored: yes[path], user: user[path]})
		}
	}
}

// gitDirBelow reports whether dir, or a folder above it below repo,
// looks like a Git folder (a HEAD file and objects and refs folders), as
// a bare repository committed in the work tree does. Git started in
// such a folder reads it as a repository and fails instead of
// answering, so the work tree's batched answer would differ from
// IgnoredOrFail's.
func gitDirBelow(repo, dir string) bool {
	for dir != repo {
		head, err := os.Lstat(filepath.Join(dir, "HEAD"))
		if err == nil && head.Mode().IsRegular() && isDir(filepath.Join(dir, "objects")) && isDir(filepath.Join(dir, "refs")) {
			return true
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return false
		}
		dir = parent
	}
	return false
}

func isDir(path string) bool {
	info, err := os.Lstat(path)
	return err == nil && info.IsDir()
}

// asciiBelow reports whether path spells its part below repo in ASCII
// only. Git on macOS turns a decomposed accent in a command-line path
// into its precomposed form, but not in one read from --stdin, so a
// name with other letters gets the answer Ignored would give only when
// asked on its own.
func asciiBelow(repo, path string) bool {
	rel, err := filepath.Rel(repo, path)
	if err != nil {
		return false
	}
	return isASCII(rel)
}

// workTreeHolding returns the innermost folder at or above dir that holds
// a .git entry, unless dir lies inside a .git folder.
func workTreeHolding(dir string) (string, bool) {
	for _, part := range strings.Split(filepath.ToSlash(dir), "/") {
		if strings.EqualFold(part, ".git") {
			return "", false
		}
	}
	for {
		if _, err := os.Lstat(filepath.Join(dir, ".git")); err == nil {
			return dir, true
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return "", false
		}
		dir = parent
	}
}

// ignoredIn asks the repository at repo, in one Git process, which of
// paths, absolute paths inside its work tree, it ignores.
func (queries *Query) ignoredIn(repo string, paths []string) (yes, user map[string]bool, err error) {
	if err := queries.ExcludeFileProblem(repo); err != nil {
		return nil, nil, err
	}
	cmd := isolateGitCommand(exec.Command("git", "-C", repo, "check-ignore", "-v", "-n", "-z", "--stdin"))
	cmd.Stdin = strings.NewReader(strings.Join(paths, "\x00") + "\x00")
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	// check-ignore exits 1 when it matches nothing.
	var exit *exec.ExitError
	if err != nil && (!errors.As(err, &exit) || exit.ExitCode() != 1) {
		return nil, nil, fmt.Errorf("git check-ignore in %s: %w (%s)", repo, err, bytes.TrimSpace(stderr.Bytes()))
	}
	// -v -n -z prints source, line, pattern and path for each path, with
	// an empty pattern when no rule matches. Without an ignoring rule the
	// user's own rules decide as IgnoredOrFail lets them.
	yes = map[string]bool{}
	var open []string
	fields := strings.Split(string(out), "\x00")
	for i := 0; i+3 < len(fields); i += 4 {
		if pattern, path := fields[i+2], fields[i+3]; pattern == "" || strings.HasPrefix(pattern, "!") {
			open = append(open, path)
		} else {
			yes[path] = true
		}
	}
	if len(open) > 0 {
		if user, err = queries.userRulesIgnore(repo, open); err != nil {
			return nil, nil, err
		}
	}
	return yes, user, nil
}

// IgnoreMatch is the gitignore line that ignores a path: its 1-based
// line number in the patterns and the pattern text.
type IgnoreMatch struct {
	Line    int
	Pattern string
}

// IgnoreMatches reports which of paths, slash paths from a work tree
// root, the gitignore patterns ignore on their own, without the index or
// any other ignore file, and the line that ignores each. One Git check
// answers every path, once per run for the same patterns and paths.
func IgnoreMatches(patterns []byte, paths []string) (map[string]IgnoreMatch, error) {
	key := string(patterns) + "\x00" + strings.Join(paths, "\x00")
	r := ignoredBy.get(key, func() matchResult {
		matched, err := ignoredByFresh(patterns, paths)
		return matchResult{matched: matched, err: err}
	})
	return r.matched, r.err
}

func ignoredByFresh(patterns []byte, paths []string) (map[string]IgnoreMatch, error) {
	matched := map[string]IgnoreMatch{}
	if len(paths) == 0 {
		return matched, nil
	}
	scratch, err := os.MkdirTemp("", "agnostic-ai-ignore-")
	if err != nil {
		return nil, err
	}
	defer func() { _ = os.RemoveAll(scratch) }()
	if out, err := isolateGitCommand(exec.Command("git", "-c", "init.templateDir=", "init", "--quiet", scratch)).CombinedOutput(); err != nil {
		return nil, fmt.Errorf("%w (%s)", err, bytes.TrimSpace(out))
	}
	if err := os.WriteFile(filepath.Join(scratch, ".gitignore"), patterns, 0600); err != nil {
		return nil, err
	}
	var stdin bytes.Buffer
	for _, p := range paths {
		stdin.WriteString(p)
		stdin.WriteByte(0)
	}
	cmd := isolateGitCommand(exec.Command("git", "-C", scratch, "-c", "core.excludesFile=", "check-ignore", "--no-index", "-v", "-z", "--stdin"))
	cmd.Stdin = &stdin
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	// check-ignore exits 1 when it matches nothing.
	if err := cmd.Run(); err != nil {
		var exit *exec.ExitError
		if !errors.As(err, &exit) || exit.ExitCode() != 1 {
			return nil, fmt.Errorf("%w (%s)", err, bytes.TrimSpace(stderr.Bytes()))
		}
	}
	// -v -z prints source, line, pattern and path for each path, and also
	// names a negated pattern that re-includes a path.
	fields := strings.Split(stdout.String(), "\x00")
	for i := 0; i+3 < len(fields); i += 4 {
		pattern := fields[i+2]
		if strings.HasPrefix(pattern, "!") {
			continue
		}
		line, err := strconv.Atoi(fields[i+1])
		if err != nil {
			return nil, fmt.Errorf("parse git check-ignore line %q: %w", fields[i+1], err)
		}
		matched[fields[i+3]] = IgnoreMatch{Line: line, Pattern: pattern}
	}
	return matched, nil
}

// IgnoreRule is the last ignore line that matches a path in a work
// tree: the file it sits in, as Git names it (relative to the root for
// files inside the repository), its 1-based line, and its pattern. A
// pattern starting with `!` re-includes the path.
type IgnoreRule struct {
	Source  string
	Line    int
	Pattern string
}

// Excludes reports whether the rule ignores its path.
func (r IgnoreRule) Excludes() bool {
	return r.Pattern != "" && !strings.HasPrefix(r.Pattern, "!")
}

// IgnoreRules returns, for each of paths that some ignore line in the
// work tree at root matches, the last such line, as
// `git check-ignore -v` reports it. Paths no line matches are absent. A
// path inside an ignored folder reports the line that ignores the folder.
func IgnoreRules(root string, paths []string) (map[string]IgnoreRule, error) {
	return (*Query)(nil).IgnoreRules(root, paths)
}

func (queries *Query) IgnoreRules(root string, paths []string) (map[string]IgnoreRule, error) {
	rules := map[string]IgnoreRule{}
	if len(paths) == 0 {
		return rules, nil
	}
	var stdin bytes.Buffer
	for _, p := range paths {
		stdin.WriteString(p)
		stdin.WriteByte(0)
	}
	cmd := isolateGitCommand(exec.Command("git", "-C", queries.absKey(root), "check-ignore", "--no-index", "-v", "-n", "-z", "--stdin"))
	cmd.Stdin = &stdin
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		var exit *exec.ExitError
		if !errors.As(err, &exit) || exit.ExitCode() != 1 {
			return nil, fmt.Errorf("git check-ignore: %w (%s)", err, bytes.TrimSpace(stderr.Bytes()))
		}
	}
	// -n prints every path, with empty source, line and pattern when no
	// line matches it.
	fields := strings.Split(stdout.String(), "\x00")
	for i := 0; i+3 < len(fields); i += 4 {
		if fields[i+2] == "" {
			continue
		}
		line, err := strconv.Atoi(fields[i+1])
		if err != nil {
			return nil, fmt.Errorf("parse git check-ignore line %q: %w", fields[i+1], err)
		}
		rules[fields[i+3]] = IgnoreRule{Source: filepath.ToSlash(fields[i]), Line: line, Pattern: fields[i+2]}
	}
	return rules, nil
}

// ExcludesFile returns the core.excludesFile the global or else the
// system Git config names, or "" when neither does.
func ExcludesFile() string {
	var key strings.Builder
	for _, name := range []string{"HOME", "USERPROFILE", "XDG_CONFIG_HOME", "GIT_CONFIG_GLOBAL", "GIT_CONFIG_SYSTEM", "GIT_CONFIG_NOSYSTEM"} {
		key.WriteString(os.Getenv(name))
		key.WriteByte(0)
	}
	return excludesFiles.get(key.String(), func() string {
		for _, scope := range []string{"--global", "--system"} {
			if out, err := isolateGitCommand(exec.Command("git", "config", scope, "--path", "--get", "core.excludesFile")).Output(); err == nil && strings.TrimSpace(string(out)) != "" {
				return strings.TrimSpace(string(out))
			}
		}
		return ""
	})
}

// OriginURL returns the URL of the origin remote of the repository
// around dir, or empty when there is no repository or no origin. It is
// not cached, so a changed remote shows on the next call.
func OriginURL(dir string) string {
	out, err := isolateGitCommand(exec.Command("git", "-C", dir, "remote", "get-url", "origin")).Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

// ExcludeFileProblem reports a pipe, socket or device at one of the two
// files in the work tree around dir that Git reads for ignore rules: the
// root .gitignore and the repository's info/exclude. Git opens them itself,
// so a call that reads ignore rules waits on a pipe for good; callers ask
// first and do not start Git. The null device is a file that holds no
// rules. A folder outside a work tree has none.
func ExcludeFileProblem(dir string) error {
	return (*Query)(nil).ExcludeFileProblem(dir)
}

func (queries *Query) ExcludeFileProblem(dir string) error {
	layout, err := queries.LayoutAt(dir)
	if err != nil {
		return nil
	}
	// Git opens the .gitignore in the work tree without following a link,
	// and info/exclude with it.
	var files []string
	if layout.HasToplevel {
		files = append(files, filepath.Join(layout.Toplevel, ".gitignore"))
	}
	if layout.CommonDir != "" {
		files = append(files, filepath.Join(layout.CommonDir, "info", "exclude"))
	}
	null, _ := os.Stat(os.DevNull)
	for i, file := range files {
		stat := os.Stat
		if layout.HasToplevel && i == 0 {
			stat = os.Lstat
		}
		info, err := stat(file)
		if err != nil || info.Mode()&(os.ModeNamedPipe|os.ModeSocket|os.ModeDevice) == 0 {
			continue
		}
		if null != nil && os.SameFile(info, null) {
			continue
		}
		return fmt.Errorf("%s is a pipe or a device, so Git cannot read the ignore rules in it; replace it with a file", file)
	}
	return nil
}

// noGitAbove reports whether no folder at or above dir is named .git, holds
// a .git entry, or looks like a Git folder (a HEAD file and objects and
// refs folders): the places Git could find a repository from dir.
func noGitAbove(dir string) bool {
	for _, part := range strings.Split(filepath.ToSlash(dir), "/") {
		if strings.EqualFold(part, ".git") {
			return false
		}
	}
	for {
		if _, err := os.Lstat(filepath.Join(dir, ".git")); err == nil {
			return false
		}
		head, err := os.Lstat(filepath.Join(dir, "HEAD"))
		if err == nil && head.Mode().IsRegular() && isDir(filepath.Join(dir, "objects")) && isDir(filepath.Join(dir, "refs")) {
			return false
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return true
		}
		dir = parent
	}
}

// FirstUntracked returns the first file at or below dir, an existing
// folder in the work tree at top spelled as the disk lists it, that no
// index holds, ignored files included, or empty when Git tracks every
// file there. A nested repository or a submodule is asked of its own
// index. A folder holding files of which Git lists none is named as
// itself, so a spelling Git does not match fails closed. skip, when set,
// leaves out a path below dir, and everything under a folder it names:
// a file the caller never reads. An empty folder holds nothing to read.
func FirstUntracked(top, dir string, skip func(path string, isDir bool) bool) (string, error) {
	rel, ok := filealias.PathBelow(top, dir)
	if !ok {
		return "", fmt.Errorf("%s is not below the work tree at %s", dir, top)
	}
	spec := filepath.ToSlash(rel)
	stagedDone := make(chan listingResult, 1)
	go func() {
		paths, err := lsFiles(top, "--stage", "--", spec)
		stagedDone <- listingResult{paths: paths, err: err}
	}()
	others, err := lsFiles(top, "--others", "--directory", "--no-empty-directory", "--", spec)
	stagedResult := <-stagedDone
	if err != nil {
		return "", err
	}
	for _, entry := range others {
		path := filepath.Join(top, filepath.FromSlash(strings.TrimSuffix(entry, "/")))
		isDir := strings.HasSuffix(entry, "/")
		if skip != nil && skip(path, isDir) {
			continue
		}
		if !isDir {
			return path, nil
		}
		if found, err := untrackedIn(path, skip); found != "" || err != nil {
			return found, err
		}
	}
	staged, err := stagedResult.paths, stagedResult.err
	if err != nil {
		return "", err
	}
	for _, entry := range staged {
		meta, name, ok := strings.Cut(entry, "\t")
		if !ok || !strings.HasPrefix(meta, "160000 ") {
			continue
		}
		path := filepath.Join(top, filepath.FromSlash(name))
		if skip != nil && skip(path, true) {
			continue
		}
		if !holdsGitEntry(path) {
			if holdsFile(path, skip) {
				return path, nil
			}
			continue
		}
		if found, err := FirstUntracked(path, path, skip); found != "" || err != nil {
			return found, err
		}
	}
	if len(staged) == 0 && holdsFile(dir, skip) {
		return dir, nil
	}
	return "", nil
}

type listingResult struct {
	paths []string
	err   error
}

// treeResult is what an untracked folder holds: its files, and the
// nested repositories below it, which answer for their own files.
type treeResult struct {
	files, repos []string
}

// untrackedIn returns the first file in dir, a folder its repository
// lists as untracked, that no nested repository below it tracks. The
// folder is walked once per run.
func untrackedIn(dir string, skip func(string, bool) bool) (string, error) {
	tree := untrackedTree.get(dir, func() treeResult {
		var t treeResult
		_ = filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
			switch {
			case err != nil || !d.IsDir():
				t.files = append(t.files, path)
			case holdsGitEntry(path):
				t.repos = append(t.repos, path)
				return filepath.SkipDir
			}
			return nil
		})
		return t
	})
	for _, file := range tree.files {
		if skip == nil || !skip(file, false) {
			return file, nil
		}
	}
	for _, repo := range tree.repos {
		if skip != nil && skip(repo, true) {
			continue
		}
		if found, err := FirstUntracked(repo, repo, skip); found != "" || err != nil {
			return found, err
		}
	}
	return "", nil
}

// lsFiles runs git ls-files in top, once per run for the same question.
func lsFiles(top string, args ...string) ([]string, error) {
	r := listings.get(absKey(top)+"\x00"+strings.Join(args, "\x00"), func() listingResult {
		paths, err := lsFilesFresh(top, args...)
		return listingResult{paths: paths, err: err}
	})
	return r.paths, r.err
}

func lsFilesFresh(top string, args ...string) ([]string, error) {
	cmd := isolateGitCommand(exec.Command("git", append([]string{"--literal-pathspecs", "-C", top, "ls-files", "-z"}, args...)...))
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("git ls-files in %s: %w (%s)", top, err, bytes.TrimSpace(stderr.Bytes()))
	}
	return strings.FieldsFunc(string(out), func(r rune) bool { return r == 0 }), nil
}

func holdsGitEntry(dir string) bool {
	_, err := os.Lstat(filepath.Join(dir, ".git"))
	return err == nil
}

// holdsFile reports whether dir holds anything but folders, skip aside.
func holdsFile(dir string, skip func(string, bool) bool) bool {
	found := false
	_ = filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			found = true
			return filepath.SkipAll
		}
		if path != dir && skip != nil && skip(path, d.IsDir()) {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if !d.IsDir() {
			found = true
			return filepath.SkipAll
		}
		return nil
	})
	return found
}
