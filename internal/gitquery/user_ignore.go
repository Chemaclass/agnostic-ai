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
// own Git folder, so its index keeps a tracked path unignored, over a
// scratch work tree holding only the paths' folders and no .gitignore.
func userRulesIgnore(dir string, paths []string) (map[string]bool, error) {
	layout, err := LayoutAt(dir)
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
	asked := map[string]string{}
	ascii := true
	for _, path := range paths {
		folder := strings.HasSuffix(path, string(filepath.Separator))
		clean := filepath.Clean(path)
		rel, err := filepath.Rel(realOrSelf(top), filepath.Join(realOrSelf(filepath.Dir(clean)), filepath.Base(clean)))
		if err != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			continue
		}
		if info, err := os.Stat(path); err == nil && info.IsDir() {
			folder = true
		}
		if err := mirrorPath(scratch, rel, folder); err != nil {
			return nil, err
		}
		slash := filepath.ToSlash(rel)
		asked[slash] = path
		ascii = ascii && isASCII(slash)
	}
	if len(asked) == 0 {
		return yes, nil
	}
	args := []string{"--git-dir=" + layout.GitDir, "--work-tree=" + scratch, "-C", scratch}
	if rules.excludesFile != "" {
		args = append(args, "-c", "core.excludesFile="+rules.excludesFile)
	}
	check := func(extra []string, stdin string) (string, error) {
		cmd := isolateGitCommand(exec.Command("git", append(append(args, "check-ignore"), extra...)...))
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
			if path, ok := asked[rel]; ok {
				yes[path] = true
			}
		}
		return yes, nil
	}
	for rel, path := range asked {
		out, err := check([]string{"--", rel}, "")
		if err != nil {
			return nil, err
		}
		if out != "" {
			yes[path] = true
		}
	}
	return yes, nil
}

// userRuleSet is what readUserRules finds: whether any rule exists, and
// the excludes file Git should read from the scratch work tree.
type userRuleSet struct {
	any          bool
	excludesFile string
	err          error
}

func readUserRules(top, commonDir string) userRuleSet {
	excludes, patterns, err := userIgnorePatterns(top, commonDir)
	if err != nil {
		return userRuleSet{err: err}
	}
	any := false
	for line := range strings.SplitSeq(string(patterns), "\n") {
		if line = strings.TrimSpace(line); line != "" && !strings.HasPrefix(line, "#") {
			any = true
			break
		}
	}
	return userRuleSet{any: any, excludesFile: excludes}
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

// userIgnorePatterns returns the full path of core.excludesFile, or of
// Git's default one when unset, and the rules of it and info/exclude.
func userIgnorePatterns(top, commonDir string) (excludesFile string, patterns []byte, err error) {
	excludes := ""
	if out, err := isolateGitCommand(exec.Command("git", "-C", top, "config", "--path", "--get", "core.excludesFile")).Output(); err == nil {
		excludes = strings.TrimSpace(string(out))
		// Git reads a relative path from the top of the work tree.
		if excludes != "" && !filepath.IsAbs(excludes) {
			excludes = filepath.Join(top, excludes)
		}
	}
	if excludes == "" {
		if xdg := os.Getenv("XDG_CONFIG_HOME"); xdg != "" {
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
	return excludes, patterns, nil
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
