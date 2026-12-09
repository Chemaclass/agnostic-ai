package gitquery

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
)

// verboseRule matches the source, line and pattern that
// `git check-ignore -v` prints before the tab and the path. A source can
// hold a colon, as a Windows drive does, so the line number anchors it.
var verboseRule = regexp.MustCompile(`^(.*?):(\d+):(.*)$`)

// verbosePattern returns the pattern of one `git check-ignore -v -n`
// line, empty when no rule matches the path. ok is false for a line
// that does not parse.
func verbosePattern(line string) (pattern string, ok bool) {
	left := line
	if i := strings.LastIndexByte(line, '\t'); i >= 0 {
		left = line[:i]
	}
	if left == "::" {
		return "", true
	}
	m := verboseRule.FindStringSubmatch(left)
	if m == nil {
		return "", false
	}
	return m[3], true
}

// userRulesIgnore reports which of paths, absolute paths in the work
// tree around dir, the user's own ignore rules ignore: core.excludesFile
// and the repository's info/exclude, which no commit can change. Git
// lets a committed .gitignore re-include a path, or a folder above it,
// with a `!` line over both, so a cloned repository could hand sync a
// file the user ignores everywhere, such as .env; the readers ask this
// for each path Git does not ignore. Git answers with the repository's
// own Git folder over a scratch work tree holding only the paths'
// folders and no .gitignore, and without the index, which would hand it
// the .gitignore a sparse checkout leaves out of the work tree; the index
// then keeps a tracked path unignored.
func (queries *Query) userRulesIgnore(dir string, paths []string) (map[string]bool, error) {
	layout, err := queries.LayoutAt(dir)
	if err != nil {
		return nil, err
	}
	if !layout.HasToplevel {
		return nil, errNoAnswer
	}
	top := layout.Toplevel
	rules := userRules.get(top+"\x00"+layout.CommonDir, func() userRuleSet {
		return readUserRules(top, layout.CommonDir)
	})
	if rules.err != nil {
		return nil, rules.err
	}
	yes := map[string]bool{}
	if !rules.any {
		return yes, nil
	}
	scratch, err := os.MkdirTemp("", "agnostic-ai-user-ignore-")
	if err != nil {
		return nil, err
	}
	defer func() { _ = os.RemoveAll(scratch) }()
	asked := map[string][]string{}
	ascii := true
	for _, path := range paths {
		folder := strings.HasSuffix(path, string(filepath.Separator))
		rel, ok := relBelow(top, filepath.Clean(path))
		if !ok {
			// Answering "not ignored" here would let the file through.
			return nil, fmt.Errorf("cannot place %s below the work tree at %s to check your own ignore rules", path, top)
		}
		if info, err := os.Stat(path); err == nil && info.IsDir() {
			folder = true
		}
		if err := mirrorPath(scratch, rel, folder); err != nil {
			return nil, err
		}
		slash := filepath.ToSlash(rel)
		asked[slash] = append(asked[slash], path)
		ascii = ascii && isASCII(slash)
	}
	if len(asked) == 0 {
		return yes, nil
	}
	args := []string{"--git-dir=" + layout.GitDir, "--work-tree=" + scratch, "-C", scratch}
	if rules.configured != "" {
		args = append(args, "-c", "core.excludesFile="+rules.configured)
	}
	check := func(extra []string, stdin string) (string, error) {
		cmd := isolateGitCommand(exec.Command("git", append(append(args, "check-ignore", "--no-index"), extra...)...))
		cmd.Stdin = strings.NewReader(stdin)
		var stderr bytes.Buffer
		cmd.Stderr = &stderr
		out, err := cmd.Output()
		if exit, ok := errors.AsType[*exec.ExitError](err); err != nil && (!ok || exit.ExitCode() != 1) {
			return "", fmt.Errorf("git check-ignore against your own ignore rules: %w (%s)", err, bytes.TrimSpace(stderr.Bytes()))
		}
		return string(out), nil
	}
	// Git on macOS composes accents in a path on the command line but not
	// in --stdin, so a name outside ASCII goes on the command line, as the
	// first check passed it.
	matched := map[string]bool{}
	if ascii {
		var stdin strings.Builder
		for rel := range asked {
			stdin.WriteString(rel + "\x00")
		}
		out, err := check([]string{"-z", "--stdin"}, stdin.String())
		if err != nil {
			return nil, err
		}
		for _, rel := range strings.Split(out, "\x00") {
			if _, ok := asked[rel]; ok {
				matched[rel] = true
			}
		}
	} else {
		for rel := range asked {
			out, err := check([]string{"--", rel}, "")
			if err != nil {
				return nil, err
			}
			matched[rel] = out != ""
		}
	}
	var hits []string
	for rel, hit := range matched {
		if hit {
			hits = append(hits, rel)
		}
	}
	if len(hits) == 0 {
		return yes, nil
	}
	cmd := isolateGitCommand(exec.Command("git", append([]string{"--literal-pathspecs", "-C", top, "ls-files", "-z", "--"}, hits...)...))
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("git ls-files to keep tracked files unignored: %w (%s)", err, bytes.TrimSpace(stderr.Bytes()))
	}
	// A folder counts as tracked while the index holds a file below it,
	// as Git answers for it with the index.
	listed := strings.Split(string(out), "\x00")
	for _, rel := range hits {
		if !slices.ContainsFunc(listed, func(t string) bool { return t != "" && (t == rel || strings.HasPrefix(t, rel+"/")) }) {
			for _, path := range asked[rel] {
				yes[path] = true
			}
		}
	}
	return yes, nil
}

// relBelow returns clean as a path below top, trying each spelling with
// and without links, since a folder that does not exist yet keeps its
// spelling, such as /var against /private/var on macOS.
func relBelow(top, clean string) (string, bool) {
	tops := []string{top, realOrSelf(top), realBelowExisting(top)}
	paths := []string{clean, filepath.Join(realOrSelf(filepath.Dir(clean)), filepath.Base(clean)), realOrSelf(clean), realBelowExisting(clean)}
	for _, t := range tops {
		for _, p := range paths {
			rel, err := filepath.Rel(t, p)
			if err == nil && rel != "." && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) && !filepath.IsAbs(rel) {
				return rel, true
			}
		}
	}
	return "", false
}

// userRuleSet is what readUserRules finds: whether any rule may exist,
// and the configured excludes file as a full path, which Git would read
// relative to the scratch work tree. Without one Git finds its default.
type userRuleSet struct {
	any        bool
	configured string
	err        error
}

func readUserRules(top, commonDir string) userRuleSet {
	configured, patterns, err := userIgnorePatterns(top, commonDir)
	if err != nil {
		return userRuleSet{err: err}
	}
	// Go's guess at Git's default file can miss where Git looks, such as
	// Windows homes, so then Git is asked anyway.
	any := configured == "" && runtime.GOOS == "windows"
	for line := range strings.SplitSeq(string(patterns), "\n") {
		if line = strings.TrimSpace(line); line != "" && !strings.HasPrefix(line, "#") {
			any = true
			break
		}
	}
	return userRuleSet{any: any, configured: configured}
}

// realBelowExisting follows the links in the nearest existing folder at
// or above path, which also spells out a Windows short name, and keeps
// the names below it that do not exist yet.
func realBelowExisting(path string) string {
	tail := ""
	for dir := path; ; dir = filepath.Dir(dir) {
		if real, err := filepath.EvalSymlinks(dir); err == nil {
			return filepath.Join(real, tail)
		}
		if filepath.Dir(dir) == dir {
			return path
		}
		tail = filepath.Join(filepath.Base(dir), tail)
	}
}

// realOrSelf follows the links in path, or keeps it when that fails.
func realOrSelf(path string) string {
	if real, err := filepath.EvalSymlinks(path); err == nil {
		return real
	}
	return path
}

// mirrorPath creates rel in scratch: its folders, then an empty file or
// a folder in its place.
func mirrorPath(scratch, rel string, folder bool) error {
	full := filepath.Join(scratch, rel)
	if folder {
		return os.MkdirAll(full, 0o700)
	}
	if err := os.MkdirAll(filepath.Dir(full), 0o700); err != nil {
		return err
	}
	f, err := os.OpenFile(full, os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	return f.Close()
}

// userIgnorePatterns returns the full path of core.excludesFile, empty
// when unset, and the rules of it, or of Git's default file, and of
// info/exclude.
func userIgnorePatterns(top, commonDir string) (configured string, patterns []byte, err error) {
	excludes := ""
	if out, err := isolateGitCommand(exec.Command("git", "-C", top, "config", "--path", "--get", "core.excludesFile")).Output(); err == nil {
		excludes = strings.TrimSpace(string(out))
		// Git reads a relative path from the top of the work tree.
		if excludes != "" && !filepath.IsAbs(excludes) {
			excludes = filepath.Join(top, excludes)
		}
	}
	configured = excludes
	if excludes == "" {
		if home := os.Getenv("HOME"); home != "" && os.Getenv("XDG_CONFIG_HOME") == "" {
			excludes = filepath.Join(home, ".config", "git", "ignore")
		} else if xdg := os.Getenv("XDG_CONFIG_HOME"); xdg != "" {
			excludes = filepath.Join(xdg, "git", "ignore")
		} else if home, err := os.UserHomeDir(); err == nil {
			excludes = filepath.Join(home, ".config", "git", "ignore")
		}
	}
	files := []string{excludes}
	if commonDir != "" {
		files = append(files, filepath.Join(commonDir, "info", "exclude"))
	}
	for _, file := range files {
		if file == "" {
			continue
		}
		data, err := readRuleFile(file)
		if err != nil {
			return "", nil, err
		}
		patterns = append(append(patterns, data...), '\n')
	}
	return configured, patterns, nil
}

// readRuleFile reads an ignore file, or nothing when it is missing. A
// pipe or a device is an error rather than a read that waits for good.
func readRuleFile(path string) ([]byte, error) {
	info, err := os.Stat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		if null, _ := os.Stat(os.DevNull); null != nil && os.SameFile(info, null) {
			return nil, nil
		}
		return nil, fmt.Errorf("%s is not a regular file, so its ignore rules cannot be read; replace it with a file", path)
	}
	return os.ReadFile(path)
}
