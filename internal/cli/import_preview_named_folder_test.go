//go:build !windows

package cli

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

// A spec folder inside a folder the user can enter but neither list nor
// write is reached by name, so the real import writes into it. The
// preview copy holds it the same way (#4656).
func TestImportPreview_PlansAKeptFolderInAFolderThatDoesNotList(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root lists every folder")
	}
	silence(t)
	isolateGit(t)
	root := filepath.Join(t.TempDir(), "project")
	gitInit(t, root)
	testutil.Chdir(t, root)
	writeFile(t, "agnostic-ai.yaml", "version: 1\ntargets: [codex]\nsources:\n  rules: specs/rules\n")
	writeFile(t, "AGENTS.md", "# Notes\n")
	writeFile(t, ".claude/rules/p.md", "Rule p\n")
	writeFile(t, "specs/rules/q.md", "Rule q\n")
	if err := os.Chmod("specs", 0o100); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(filepath.Join(root, "specs"), 0o755) })

	preview, err := planImportPreview([]string{"claude"})
	if err != nil {
		t.Fatalf("preview: %v", err)
	}
	planned := false
	for _, e := range preview.entries {
		if e.path == "specs/rules/p.md" {
			planned = true
		}
	}
	if !planned {
		t.Errorf("the preview does not plan specs/rules/p.md")
	}
	if _, err := runCLI(t, "import", "claude"); err != nil {
		t.Fatalf("import: %v", err)
	}
	if _, err := os.Lstat(filepath.Join("specs", "rules", "p.md")); err != nil {
		t.Errorf("the import did not write the planned rule: %v", err)
	}
}
