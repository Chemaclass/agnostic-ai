package cli

import (
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/errs"
	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

// --check --against reads the targets Git holds, so an unstaged edit
// that narrows them must not decide whether --except left any.
func TestSyncCheckAgainst_ExceptReadsTheTargetsOfTheCheckedTree(t *testing.T) {
	dir := t.TempDir()
	testutil.Chdir(t, dir)
	isolateGit(t)
	silence(t)
	git(t, dir, "init", "-q")
	writeFile(t, "agnostic-ai.yaml", "version: 1\ntargets: [claude, cursor]\ngitignore:\n  enabled: false\n")
	writeFile(t, ".agnostic-ai/rules/r1.md", "---\nname: r1\ndescription: R1.\n---\nRule.\n")
	if out, err := runCLI(t, "sync", "--all"); err != nil {
		t.Fatalf("sync: %v\n%s", err, out)
	}
	git(t, dir, "add", "-A")
	git(t, dir, "commit", "-q", "-m", "base")
	// Unstaged: the working tree keeps only claude.
	writeFile(t, "agnostic-ai.yaml", "version: 1\ntargets: [claude]\ngitignore:\n  enabled: false\n")

	out, stderr, err := checkAgainst(t, "index", "--except", "claude")
	if err != nil {
		t.Errorf("--except claude against an index with cursor: %v\nOUT:%s\nERR:%s", err, out, stderr)
	}

	_, _, err = checkAgainst(t, "index", "--except", "claude,cursor")
	if errs.CodeOf(err) != errs.CodeFlagConflict || !strings.Contains(err.Error(), "--except leaves no target to sync: it excludes claude, cursor") {
		t.Errorf("--except claude,cursor against that index: err = %v, want the empty selection flag error", err)
	}
}
