package cli

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/config"
)

// use stops on an agnostic-ai.local.yaml it cannot parse before it
// writes the project, with the words its dry run ends with (#4854).
func TestUse_RefusesAnInvalidPersonalConfigBeforeItWrites(t *testing.T) {
	var errs [2]error
	for i, args := range [][]string{{"use", "claude", "--dry-run"}, {"use", "claude"}} {
		root, _ := useDryRunProject(t)
		silence(t)
		isolateGit(t)
		gitInit(t, root)
		writeFile(t, filepath.Join(root, ".claude", "rules", "r.md"), "A rule.\n")
		writeFile(t, filepath.Join(root, config.LocalOverrideFileName), "targets: [\n")
		_, errs[i] = useOutput(t, args...)
		written := []string{config.ConfigFileName, filepath.Join(".agnostic-ai", "AGNOSTIC_AI.md")}
		if runtime.GOOS != "windows" {
			// Windows removes no open file, so the lock and its ignore
			// entries stay there.
			written = append(written, ".gitignore", filepath.Join(".agnostic-ai", projectLockName))
		}
		for _, written := range written {
			if _, err := os.Stat(filepath.Join(root, written)); err == nil {
				t.Errorf("%s wrote %s before it refused", strings.Join(args, " "), written)
			}
		}
	}
	for i, err := range errs {
		if err == nil || !strings.Contains(err.Error(), "parse "+config.LocalOverrideFileName) {
			t.Fatalf("run %d ends with %v, want the parse refusal", i, err)
		}
	}
	if errs[0].Error() != errs[1].Error() {
		t.Errorf("the dry run ends with %q, the real run with %q", errs[0], errs[1])
	}
}
