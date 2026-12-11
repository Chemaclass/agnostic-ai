//go:build unix

package cli

import (
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

// A Git child that reads ignore rules is not started while .gitignore is a
// pipe, and doctor says which file stops it.
func TestRunGitWithin_DoesNotStartGitOnAPipeAtGitignore(t *testing.T) {
	dir := testutil.TempCwd(t)
	if out, err := exec.Command("git", "init", "-q").CombinedOutput(); err != nil {
		t.Skipf("git init: %v %s", err, out)
	}
	pipeAt(t, ".gitignore")
	returnsWithin(t, "runGitWithin", func() {
		if _, ok := runGitWithin(dir, 30*time.Second, "ls-files", "-z", "--others", "--ignored", "--exclude-standard", "--directory"); ok {
			t.Error("Git must not run")
		}
	})
	returnsWithin(t, "scanUnmanagedConfig", func() {
		_, err := scanUnmanagedConfig(".", &config.Config{Targets: []string{"claude"}})
		if err == nil || !strings.Contains(err.Error(), ".gitignore") {
			t.Errorf("want the scan to name .gitignore, got %v", err)
		}
	})
}

func TestGitCheckIgnoreCallers_DoNotWaitOnAPipeAtGitignore(t *testing.T) {
	dir := testutil.TempCwd(t)
	if out, err := exec.Command("git", "init", "-q").CombinedOutput(); err != nil {
		t.Skipf("git init: %v %s", err, out)
	}
	pipeAt(t, ".gitignore")
	returnsWithin(t, "gitIgnoredUntracked", func() {
		if got := gitIgnoredUntracked(dir, []string{"x.md"}); len(got) != 0 {
			t.Errorf("want none, got %v", got)
		}
	})
	returnsWithin(t, "gitIgnores", func() {
		if gitIgnores(dir, "x.md") {
			t.Error("a pipe holds no rules")
		}
	})
	returnsWithin(t, "gitWouldTrack", func() {
		if !gitWouldTrack(dir, "x.md") {
			t.Error("Git did not answer: the store counts as one Git would track")
		}
	})
}

func TestHandoffGitRun_DoesNotStartCheckIgnoreOnAPipeAtGitignore(t *testing.T) {
	dir := testutil.TempCwd(t)
	if out, err := exec.Command("git", "init", "-q").CombinedOutput(); err != nil {
		t.Skipf("git init: %v %s", err, out)
	}
	pipeAt(t, ".gitignore")
	returnsWithin(t, "handoffGitRun", func() {
		if _, err := handoffGitRun(dir, "x.md\x00", "check-ignore", "-z", "--stdin"); err == nil || !strings.Contains(err.Error(), ".gitignore") {
			t.Errorf("want an error naming .gitignore, got %v", err)
		}
	})
}
