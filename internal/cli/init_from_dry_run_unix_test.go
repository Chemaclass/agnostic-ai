//go:build !windows

package cli

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

// A personal config the real init cannot read stops it after the
// scaffold, in its words; the dry run ends with the same message
// (#4820). Unix only: Windows has no named pipe in a folder.
func TestInitFromDryRun_WordsAConfigLoadErrorAsTheRealRun(t *testing.T) {
	var errs [2]error
	for i, args := range [][]string{{"--from", "claude", "--dry-run"}, {"--from", "claude"}} {
		root := t.TempDir()
		testutil.Chdir(t, root)
		captureLogOut(t)
		isolateGit(t)
		t.Setenv("HOME", t.TempDir())
		t.Setenv("AGNOSTIC_AI_HOME", "")
		gitInit(t, root)
		writeFile(t, filepath.Join(root, ".claude", "rules", "r.md"), "A rule.\n")
		fifoAt(t, filepath.Join(root, config.LocalOverrideFileName))
		_, errs[i] = runInitCapturingStdout(t, args...)
	}
	for i, err := range errs {
		if err == nil || !strings.Contains(err.Error(), "pipe or a device") {
			t.Fatalf("run %d ends with %v, want the pipe refusal", i, err)
		}
	}
	if errs[0].Error() != errs[1].Error() {
		t.Errorf("the dry run ends with %q, the real run with %q", errs[0], errs[1])
	}
}
