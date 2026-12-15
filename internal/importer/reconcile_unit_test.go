package importer

import (
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

func TestImportReconcile_TreeIncludesExecutableAssetsAndRejectsLinks(t *testing.T) {
	dir := setupGitRepo(t)
	testutil.Chdir(t, dir)
	writeFile(t, "native/space name/SKILL.md", "skill")
	writeFile(t, "native/space name/run.sh", "echo example\n")
	writeFile(t, "native/not-a-skill/asset.txt", "unrelated")
	git(t, dir, "add", ".")
	git(t, dir, "update-index", "--chmod=+x", "native/space name/run.sh")
	git(t, dir, "commit", "-qm", "base")
	tree, err := reconciliationTree(t.Context(), "HEAD", "native", true)
	if err != nil {
		t.Fatal(err)
	}
	if len(tree) != 2 || !strings.HasPrefix(tree["space name/run.sh"], "100755 ") {
		t.Errorf("tree: %+v", tree)
	}
	// Build a symlink Git entry without requiring OS symlink privileges.
	git(t, dir, "update-index", "--add", "--cacheinfo", "120000,"+strings.Fields(tree["space name/run.sh"])[2]+",native/space name/link")
	git(t, dir, "commit", "-qm", "link")
	if _, err := reconciliationTree(t.Context(), "HEAD", "native", true); err == nil || !strings.Contains(err.Error(), "unsupported linked") {
		t.Errorf("linked tree: %v", err)
	}
}
