//go:build !windows

package cli

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/chemaclass/agnostic-ai/internal/config"
)

// In a project with no agnostic-ai.yaml, use reads the personal config
// before it starts the project. A personal config linked to a pipe is
// refused without waiting on it, and the dry run ends with the same
// words (#4819). Unix only: Windows has no named pipe in a folder.
func TestUse_RefusesAPersonalConfigLinkedToAPipeWithoutWaiting(t *testing.T) {
	var errs [2]error
	for i, args := range [][]string{{"use", "claude", "--dry-run"}, {"use", "claude"}} {
		root, _ := useDryRunProject(t)
		silence(t)
		isolateGit(t)
		gitInit(t, root)
		// Listed from the start: whether the link counts as ignored
		// before the run lists the file itself is #4839's question.
		writeFile(t, filepath.Join(root, ".gitignore"), "ignored/\n/"+config.LocalOverrideFileName+"\n")
		writeFile(t, filepath.Join(root, ".claude", "rules", "r.md"), "A rule.\n")
		pipe := filepath.Join(root, "ignored", "x.md")
		fifoAt(t, pipe)
		if err := os.Symlink(filepath.Join("ignored", "x.md"), filepath.Join(root, config.LocalOverrideFileName)); err != nil {
			t.Fatal(err)
		}
		done := make(chan error, 1)
		go func() {
			_, err := useOutput(t, args...)
			done <- err
		}()
		select {
		case errs[i] = <-done:
		case <-time.After(20 * time.Second):
			// Opening the other end lets the waiting read end.
			if f, err := os.OpenFile(pipe, os.O_RDWR, 0); err == nil {
				_ = f.Close()
			}
			t.Fatalf("%s waited on the pipe, then ended with %v", strings.Join(args, " "), <-done)
		}
		if _, err := os.Stat(filepath.Join(root, config.ConfigFileName)); err == nil {
			t.Errorf("%s wrote %s before it refused", strings.Join(args, " "), config.ConfigFileName)
		}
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

// A personal config the loader skips, a link to a missing file outside
// the project or to itself, is still skipped when use asks whether it
// sets targets, in a new project and when a tool is added (#4819).
func TestUse_SkipsAPersonalConfigLinkedToNothing(t *testing.T) {
	for _, link := range []string{"outside", "self"} {
		for _, existing := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s existing=%v", link, existing), func(t *testing.T) {
				root, _ := useDryRunProject(t)
				silence(t)
				isolateGit(t)
				gitInit(t, root)
				writeFile(t, filepath.Join(root, ".claude", "rules", "r.md"), "A rule.\n")
				if existing {
					writeFile(t, filepath.Join(root, config.ConfigFileName), "version: 1\ntargets: [gemini]\n")
				}
				to := filepath.Join(t.TempDir(), "missing.yaml")
				if link == "self" {
					to = config.LocalOverrideFileName
				}
				if err := os.Symlink(to, filepath.Join(root, config.LocalOverrideFileName)); err != nil {
					t.Fatal(err)
				}
				if _, err := useOutput(t, "use", "claude"); err != nil {
					t.Fatalf("use claude: %v", err)
				}
			})
		}
	}
}
