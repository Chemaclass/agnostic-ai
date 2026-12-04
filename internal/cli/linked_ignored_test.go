package cli

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

// A cloned repository can commit a spec or an instructions file that
// links to .env, which the user creates later and Git ignores (#4546).
func TestSync_StopsOnASpecLinkedToAFileGitIgnores(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("file links need privileges on Windows")
	}
	files := append(slices.Clone(instructionsFiles), ".agnostic-ai/rules/style.md")
	for _, file := range files {
		t.Run(file, func(t *testing.T) {
			root := testutil.TempCwd(t)
			silence(t)
			gitInit(t, root)
			writeFile(t, filepath.Join(root, config.ConfigFileName), "version: 1\ntargets: [codex, junie]\n")
			writeFile(t, filepath.Join(root, ".gitignore"), ".env\n")
			writeFile(t, filepath.Join(root, ".env"), linkedMarker+"\n")
			link := filepath.Join(root, filepath.FromSlash(file))
			testutil.SymlinkOrSkip(t, relativeTo(t, link, filepath.Join(root, ".env")), link)
			// Tracked, as a clone checks it out: sync keeps the personal
			// folder out of Git, yet a tracked file there is not ignored.
			git(t, root, "add", "-f", file)

			err := runSync(t, "--gitignore=off")
			if _, ok := errors.AsType[*config.LinkRefusal](err); !ok || !strings.Contains(err.Error(), "Git ignores") {
				t.Fatalf("want a refusal saying Git ignores the target, got %v", err)
			}
			if strings.Contains(err.Error(), linkedMarker) {
				t.Errorf("the refusal leaks the linked text: %v", err)
			}
			for _, out := range []string{"AGENTS.md", ".junie/AGENTS.md"} {
				if data, _ := os.ReadFile(filepath.Join(root, filepath.FromSlash(out))); strings.Contains(string(data), linkedMarker) {
					t.Errorf("%s holds the ignored file's text", out)
				}
			}
		})
	}
}
