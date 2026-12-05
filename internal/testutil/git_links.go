package testutil

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

var (
	gitLinksOnce   sync.Once
	gitLinksReason string
)

// GitCheckoutKeepsLinksOrSkip skips the test where a Git checkout on this
// machine turns a committed link into a plain file, as Git does on Windows
// when core.symlinks is off. Creating a link can work while Git still checks
// it out as a file, so it commits a link in a scratch repository, clones it
// the way a pack is cloned, and looks at what the clone holds. The answer is
// found once per test binary, with the Git config of the first caller.
func GitCheckoutKeepsLinksOrSkip(t *testing.T) {
	t.Helper()
	gitLinksOnce.Do(func() { gitLinksReason = probeGitLinks() })
	if gitLinksReason != "" {
		t.Skip(gitLinksReason)
	}
}

// probeGitLinks returns the reason a cloned link is not a link, or "".
func probeGitLinks() string {
	if _, err := exec.LookPath("git"); err != nil {
		return "git not on PATH"
	}
	scratch, err := os.MkdirTemp("", "gitlinks")
	if err != nil {
		return "cannot probe whether Git checks out links: " + err.Error()
	}
	defer func() { _ = os.RemoveAll(scratch) }()

	src := filepath.Join(scratch, "src")
	dst := filepath.Join(scratch, "dst")
	if err := os.MkdirAll(src, 0o755); err != nil {
		return "cannot probe whether Git checks out links: " + err.Error()
	}
	if err := os.Symlink("target.txt", filepath.Join(src, "link")); err != nil {
		return "symlinks unavailable: " + err.Error()
	}
	if err := os.WriteFile(filepath.Join(src, "target.txt"), []byte("x"), 0o644); err != nil {
		return "cannot probe whether Git checks out links: " + err.Error()
	}
	url := "file://" + filepath.ToSlash(src)
	if !strings.HasPrefix(filepath.ToSlash(src), "/") {
		url = "file:///" + filepath.ToSlash(src)
	}
	steps := [][]string{
		{"-C", src, "init", "--quiet"},
		{"-C", src, "add", "-A"},
		{"-C", src, "-c", "user.name=probe", "-c", "user.email=probe@example.test", "-c", "commit.gpgsign=false", "commit", "--quiet", "-m", "link"},
		{"clone", "--quiet", "--depth", "1", "--", url, dst},
	}
	for _, args := range steps {
		if out, err := exec.Command("git", args...).CombinedOutput(); err != nil {
			return "cannot probe whether Git checks out links: git " + args[0] + ": " + err.Error() + ": " + strings.TrimSpace(string(out))
		}
	}
	info, err := os.Lstat(filepath.Join(dst, "link"))
	if err != nil {
		return "cannot probe whether Git checks out links: " + err.Error()
	}
	if info.Mode()&os.ModeSymlink == 0 {
		return "Git checks out a link as a plain file on this machine (core.symlinks is off)"
	}
	return ""
}
