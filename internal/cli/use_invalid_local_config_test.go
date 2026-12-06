package cli

import (
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/config"
)

// use stops on an agnostic-ai.local.yaml its load refuses before it
// writes the project, with the words its dry run ends with (#4854,
// #4856).
func TestUse_RefusesAnInvalidPersonalConfigBeforeItWrites(t *testing.T) {
	for name, tc := range map[string]struct{ local, want string }{
		"not yaml":    {"targets: [\n", "parse " + config.LocalOverrideFileName},
		"wrong shape": {"sync: 5\n", config.LocalOverrideFileName + ":1: sync: expected a map"},
		"unknown key": {"nope: 5\n", "nope"},
	} {
		t.Run(name, func(t *testing.T) {
			var errs [2]error
			for i, args := range [][]string{{"use", "claude", "--dry-run"}, {"use", "claude"}} {
				root, _ := useDryRunProject(t)
				silence(t)
				isolateGit(t)
				gitInit(t, root)
				writeFile(t, filepath.Join(root, ".claude", "rules", "r.md"), "A rule.\n")
				writeFile(t, filepath.Join(root, config.LocalOverrideFileName), tc.local)
				_, errs[i] = useOutput(t, args...)
				written := []string{config.ConfigFileName, filepath.Join(".agnostic-ai", "AGNOSTIC_AI.md"), filepath.Join(".agnostic-ai", "rules")}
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
				if err == nil || !strings.Contains(err.Error(), tc.want) {
					t.Fatalf("run %d ends with %v, want %q", i, err, tc.want)
				}
			}
			if errs[0].Error() != errs[1].Error() {
				t.Errorf("the dry run ends with %q, the real run with %q", errs[0], errs[1])
			}
		})
	}
}

// A personal config the load accepts still starts the project, and the
// project loads with it as before.
func TestUse_StartsAProjectWithAValidPersonalConfig(t *testing.T) {
	root, _ := useDryRunProject(t)
	silence(t)
	isolateGit(t)
	gitInit(t, root)
	writeFile(t, filepath.Join(root, ".claude", "rules", "r.md"), "A rule.\n")
	writeFile(t, filepath.Join(root, config.LocalOverrideFileName), "on-unsupported: silent\n")
	if _, err := useOutput(t, "use", "claude"); err != nil {
		t.Fatalf("use claude: %v", err)
	}
	cfg, err := config.Load(root)
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if cfg.OnUnsupported != "silent" || !slices.Contains(cfg.Targets, "claude") {
		t.Errorf("loaded on-unsupported %q and targets %v, want silent and claude", cfg.OnUnsupported, cfg.Targets)
	}
}
