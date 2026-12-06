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
// lets a committed .gitignore re-include a path with a `!` line over
// both, so a cloned repository could hand sync a file the user ignores
// everywhere, such as .env; the readers ask this for each path a `!`
// line re-includes. Git answers in a scratch repository holding only
// those rules and the path's folders, so a folder pattern matches as
// it does in the work tree.
func userRulesIgnore(dir string, paths []string) (map[string]bool, error) {
	layout, err := LayoutAt(dir)
	if err != nil {
		return nil, err
	}
	if !layout.HasToplevel {
		return nil, errNoAnswer
	}
	top := layout.Toplevel
	patterns, err := userIgnorePatterns(top, layout.CommonDir)
	if err != nil {
		return nil, err
	}
	yes := map[string]bool{}
	if len(bytes.TrimSpace(patterns)) == 0 {
		return yes, nil
	}
	scratch, err := os.MkdirTemp("", "agnostic-ai-user-ignore-")
	if err != nil {
		return nil, err
	}
	defer func() { _ = os.RemoveAll(scratch) }()
	if out, err := isolateGitCommand(exec.Command("git", "-c", "init.templateDir=", "init", "--quiet", scratch)).CombinedOutput(); err != nil {
		return nil, fmt.Errorf("%w (%s)", err, bytes.TrimSpace(out))
	}
	if err := os.MkdirAll(filepath.Join(scratch, ".git", "info"), 0o700); err != nil {
		return nil, err
	}
	if err := os.WriteFile(filepath.Join(scratch, ".git", "info", "exclude"), patterns, 0o600); err != nil {
		return nil, err
	}
	asked := map[string]string{}
	var stdin bytes.Buffer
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
		stdin.WriteString(slash)
		stdin.WriteByte(0)
	}
	if len(asked) == 0 {
		return yes, nil
	}
	cmd := isolateGitCommand(exec.Command("git", "-C", scratch, "-c", "core.excludesFile=", "check-ignore", "-z", "--stdin"))
	cmd.Stdin = &stdin
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if exit, ok := errors.AsType[*exec.ExitError](err); err != nil && (!ok || exit.ExitCode() != 1) {
		return nil, fmt.Errorf("git check-ignore against your own ignore rules: %w (%s)", err, bytes.TrimSpace(stderr.Bytes()))
	}
	for _, rel := range strings.Split(string(out), "\x00") {
		if path, ok := asked[rel]; ok {
			yes[path] = true
		}
	}
	return yes, nil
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

// userIgnorePatterns returns the rules of core.excludesFile, Git's
// default one when unset, then of info/exclude, in the order that lets
// a later line win as Git ranks them.
func userIgnorePatterns(top, commonDir string) ([]byte, error) {
	excludes := ""
	if out, err := isolateGitCommand(exec.Command("git", "-C", top, "config", "--path", "--get", "core.excludesFile")).Output(); err == nil {
		excludes = strings.TrimSpace(string(out))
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
	var patterns []byte
	for _, file := range files {
		if file == "" {
			continue
		}
		data, err := readRuleFile(file)
		if err != nil {
			return nil, err
		}
		patterns = append(append(patterns, data...), '\n')
	}
	return patterns, nil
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
