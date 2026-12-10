package testutil

import (
	"os"
	"os/exec"
	"strconv"
	"strings"
	"testing"
)

var quietGitConfig = [][2]string{
	{"maintenance.auto", "false"},
	{"gc.auto", "0"},
	{"core.fsmonitor", "false"},
}

// DisableGitBackgroundWork stops every git command the test process runs,
// including those started by the code under test, from leaving detached
// maintenance, gc, or fsmonitor work that writes into a repository while
// t.TempDir cleanup removes it. It replaces any inherited GIT_CONFIG_COUNT
// entries, so call it once from TestMain.
func DisableGitBackgroundWork() error {
	for i, kv := range quietGitConfig {
		n := strconv.Itoa(i)
		if err := os.Setenv("GIT_CONFIG_KEY_"+n, kv[0]); err != nil {
			return err
		}
		if err := os.Setenv("GIT_CONFIG_VALUE_"+n, kv[1]); err != nil {
			return err
		}
	}
	return os.Setenv("GIT_CONFIG_COUNT", strconv.Itoa(len(quietGitConfig)))
}

// HideUserGitSettings makes Git ignore the developer's own config and
// ignore file for the test. Git reads $XDG_CONFIG_HOME/git/ignore even
// when GIT_CONFIG_GLOBAL is /dev/null, so the folder must move too.
func HideUserGitSettings(t *testing.T) {
	t.Helper()
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
}

// RunGit runs Git in dir. core.autocrlf is off so a checkout holds the
// bytes a test committed: Git for Windows turns it on by default.
func RunGit(t *testing.T, dir string, args ...string) {
	t.Helper()
	full := append([]string{"-C", dir, "-c", "user.name=t", "-c", "user.email=t@example.com", "-c", "commit.gpgsign=false", "-c", "core.autocrlf=false"}, args...)
	if out, err := exec.Command("git", full...).CombinedOutput(); err != nil {
		t.Fatalf("git %s: %v\n%s", strings.Join(args, " "), err, out)
	}
}
