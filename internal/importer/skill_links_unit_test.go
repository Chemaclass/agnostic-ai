package importer

import (
	"os"
	"path/filepath"
	"testing"
)

// The same holds for a scoped link, whose destination does not exist yet,
// under a root reached through a symlink (a macOS temp dir).
func TestImportScopedSkillFolders_SkipsAScopedLinkToTheProjectRoot(t *testing.T) {
	root := t.TempDir()
	writeFile(t, filepath.Join(root, "SKILL.md"), "---\nname: root\ndescription: Test.\n---\n\nBody.\n")
	if err := os.MkdirAll(filepath.Join(root, "pkg/.cursor/skills"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.FromSlash("../../.."), filepath.Join(root, "pkg/.cursor/skills/rootskill")); err != nil {
		t.Skipf("symlinks unsupported: %v", err)
	}
	count, err := importScopedSkillFolders(root, filepath.Join(".cursor", "skills"), filepath.Join(root, ".agnostic-ai/skills"))
	if err != nil || count != 0 {
		t.Errorf("a scoped link to the project root imported %d skills (%v)", count, err)
	}
}
