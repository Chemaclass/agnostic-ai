package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

// [dir] is written into sources: and joined under the project root, so
// a base that is absolute, leaves the project or names the config file
// pointed the config at folders init never created.
func TestInitCmd_RefusesADirOutsideTheProject(t *testing.T) {
	for _, base := range []string{"/abs/dir", "../x", "sub/../../x", "agnostic-ai.yaml", "agnostic.config.yaml"} {
		for _, flags := range [][]string{{"--all"}, {"--all", "--dry-run"}} {
			t.Run(base+" "+strings.Join(flags, " "), func(t *testing.T) {
				dir := filepath.Join(t.TempDir(), "project")
				if err := os.Mkdir(dir, 0o755); err != nil {
					t.Fatal(err)
				}
				testutil.Chdir(t, dir)
				out, err := runRoot(t, append([]string{"init", base}, flags...)...)
				if err == nil {
					t.Fatalf("init %s must be refused:\n%s", base, out)
				}
				if !strings.Contains(err.Error(), "[dir]") || !strings.Contains(err.Error(), base) {
					t.Errorf("error should name the [dir] argument and its value, got: %v", err)
				}
				if entries, _ := os.ReadDir(dir); len(entries) != 0 {
					t.Errorf("a refused init left files behind: %v", entries)
				}
				if entries, _ := os.ReadDir(filepath.Dir(dir)); len(entries) != 1 {
					t.Errorf("a refused init wrote outside the project: %v", entries)
				}
			})
		}
	}
}

// The piped list was parsed under the project lock, and taking the lock
// creates the specs folder and the managed .gitignore block.
func TestInitCmd_RejectedPipedTargetWritesNothing(t *testing.T) {
	dir := t.TempDir()
	gitInit(t, dir)
	testutil.Chdir(t, dir)

	_, err := runRootWithInput(t, "claude,bogus\n", "init")
	if err == nil || !strings.Contains(err.Error(), "bogus") {
		t.Fatalf("err = %v, want the unknown target named", err)
	}
	for _, p := range []string{".gitignore", ".agnostic-ai", "agnostic-ai.yaml"} {
		if _, statErr := os.Lstat(p); !os.IsNotExist(statErr) {
			t.Errorf("a refused init left %s behind (%v)", p, statErr)
		}
	}
}

func TestValidateInitBase_AcceptsFoldersInsideTheProject(t *testing.T) {
	for _, base := range []string{".", ".agnostic-ai", "config/ai", "./ai", "a/../b", "..config"} {
		if err := validateInitBase(base); err != nil {
			t.Errorf("validateInitBase(%q) = %v, want nil", base, err)
		}
	}
}
