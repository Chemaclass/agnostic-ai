//go:build !windows

package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

// A personal config the real init cannot load stops it after the
// scaffold, in its words; the dry run ends with the same message
// (#4820). Unix only: Windows has no named pipe in a folder.
func TestInitFromDryRun_WordsAConfigLoadErrorAsTheRealRun(t *testing.T) {
	valid, invalid := filepath.Join(t.TempDir(), "local.yaml"), filepath.Join(t.TempDir(), "local.yaml")
	writeFile(t, valid, "targets: [claude]\n")
	writeFile(t, invalid, "bogus: 1\n")
	for name, place := range map[string]func(t *testing.T, root string){
		"pipe": func(t *testing.T, root string) {
			t.Helper()
			fifoAt(t, filepath.Join(root, config.LocalOverrideFileName))
		},
		"link out of the project": func(t *testing.T, root string) {
			t.Helper()
			symlinkLocal(t, root, valid)
		},
		"link out of the project to an invalid file": func(t *testing.T, root string) {
			t.Helper()
			symlinkLocal(t, root, invalid)
		},
	} {
		t.Run(name, func(t *testing.T) {
			var errs [2]string
			for i, args := range [][]string{{"--from", "claude", "--dry-run"}, {"--from", "claude"}} {
				root := t.TempDir()
				testutil.Chdir(t, root)
				captureLogOut(t)
				isolateGit(t)
				t.Setenv("HOME", t.TempDir())
				t.Setenv("AGNOSTIC_AI_HOME", "")
				gitInit(t, root)
				writeFile(t, filepath.Join(root, ".claude", "rules", "r.md"), "A rule.\n")
				place(t, root)
				_, err := runInitCapturingStdout(t, args...)
				if err == nil {
					t.Fatalf("init %s succeeds", strings.Join(args, " "))
				}
				errs[i] = strings.ReplaceAll(err.Error(), root, "<project>")
			}
			if errs[0] != errs[1] {
				t.Errorf("the dry run ends with %q, the real run with %q", errs[0], errs[1])
			}
		})
	}
}

func symlinkLocal(t *testing.T, root, outside string) {
	t.Helper()
	if err := os.Symlink(outside, filepath.Join(root, config.LocalOverrideFileName)); err != nil {
		t.Fatal(err)
	}
}
