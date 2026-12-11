package cli

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

// danglingRulesLinkProject is a gemini project whose rules folder is a
// link to a missing folder, next to a claude rule the import would write
// there.
func danglingRulesLinkProject(t *testing.T) {
	t.Helper()
	testutil.Chdir(t, t.TempDir())
	writeFile(t, "agnostic-ai.yaml", "version: 1\ntargets: [gemini]\n")
	writeFile(t, "AGENTS.md", "# Project\n")
	writeFile(t, ".claude/rules/x.md", "Rule\n")
	testutil.SymlinkOrSkip(t, filepath.Join("..", "docs"), filepath.Join(".agnostic-ai", "rules"))
}

func assertRulesLinkKept(t *testing.T) {
	t.Helper()
	target, err := os.Readlink(filepath.Join(".agnostic-ai", "rules"))
	if err != nil || target != filepath.Join("..", "docs") {
		t.Errorf("the rules link = %q (%v), want it kept as ../docs", target, err)
	}
}

func TestImport_AFailedImportKeepsASpecFolderLinkWhoseTargetIsMissing(t *testing.T) {
	danglingRulesLinkProject(t)

	if out, err := runCLI(t, "import", "claude"); err == nil {
		t.Fatalf("import wrote through a link to a missing folder:\n%s", out)
	}

	assertRulesLinkKept(t)
}

// The preview rolls back in its copy, never in the project.
func TestImportDryRun_LeavesTheRealSpecFolderLinkAlone(t *testing.T) {
	danglingRulesLinkProject(t)

	_, _ = runCLI(t, "import", "claude", "--dry-run")

	assertRulesLinkKept(t)
}
