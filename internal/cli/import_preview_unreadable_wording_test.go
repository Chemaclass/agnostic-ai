//go:build !windows

package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

// The real import reads each file before it writes it and drops what it
// printed when it undoes its writes. The preview does the same, so it
// ends with the real run's words on a path the user cannot read (#4708).
func TestImportPreview_WordsAnUnreadablePathAsTheImport(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root reads a file of mode 000")
	}
	for _, tc := range []struct {
		name, locked string
		mode         os.FileMode
	}{
		{name: "instructions spec the import writes", locked: ".agnostic-ai/AGNOSTIC_AI.md", mode: 0},
		{name: "tool folder that lists but does not open", locked: ".claude", mode: 0o400},
		{name: "tool folder that neither lists nor opens", locked: ".claude", mode: 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, previewErr := previewAndFailedImport(t, func(t *testing.T, root, _ string) {
				t.Helper()
				buildUnreadableWording(t, root, tc.locked, tc.mode)
			}, "claude")
			if previewErr == nil {
				t.Fatal("the preview passed")
			}
			// previewAndImport silences standard error, so the preview runs
			// again with it captured.
			root := filepath.Join(t.TempDir(), "project")
			gitInit(t, root)
			buildUnreadableWording(t, root, tc.locked, tc.mode)
			testutil.Chdir(t, root)
			stderr := captureStderr(t, func() { _, _ = runCLI(t, "import", "claude", "--dry-run") })
			if strings.Contains(stderr, "! stat") {
				t.Errorf("the preview printed what the stopped import drops:\n%s", stderr)
			}
		})
	}
}

func buildUnreadableWording(t *testing.T, root, locked string, mode os.FileMode) {
	t.Helper()
	writeFile(t, filepath.Join(root, "agnostic-ai.yaml"), "version: 1\ntargets: [gemini]\n")
	writeFile(t, filepath.Join(root, "AGENTS.md"), "# Notes\n")
	writeFile(t, filepath.Join(root, ".claude", "rules", "x.md"), "Rule.\n")
	writeFile(t, filepath.Join(root, ".claude", "skills", "s", "SKILL.md"), "---\nname: s\ndescription: d\n---\nBody\n")
	writeFile(t, filepath.Join(root, ".agnostic-ai", "AGNOSTIC_AI.md"), "# Notes\n")
	at := filepath.Join(root, locked)
	if err := os.Chmod(at, mode); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(at, 0o755) })
}
