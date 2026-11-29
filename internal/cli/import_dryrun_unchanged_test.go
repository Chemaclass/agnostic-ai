package cli

import (
	"strings"
	"testing"
)

// A re-import that changes nothing must not list its files as writes.
func TestImport_DryRunLeavesOutUnchangedFiles(t *testing.T) {
	nativeImportProject(t, "claude, cursor")
	if _, _, err := importOutput(t, "import", "claude"); err != nil {
		t.Fatal(err)
	}

	out, _, err := importOutput(t, "import", "claude", "--dry-run")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out, "would write") || !strings.Contains(out, "dry-run: no file would change (4 unchanged)") {
		t.Errorf("dry run of a re-import lists unchanged files as writes:\n%s", out)
	}

	out, _, err = importOutput(t, "import", "claude", "--dry-run", "--diff")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out, "would be written") || !strings.Contains(out, "0 created, 0 changed, 4 unchanged") {
		t.Errorf("diff total counts unchanged files as written:\n%s", out)
	}
}

// One changed file among unchanged ones is the only write listed.
func TestImport_DryRunListsOnlyTheChangedFile(t *testing.T) {
	nativeImportProject(t, "claude, cursor")
	if _, _, err := importOutput(t, "import", "claude"); err != nil {
		t.Fatal(err)
	}
	writeFile(t, ".claude/rules/x.md", "---\ndescription: rule x\n---\nRule x body, edited.\n")

	out, _, err := importOutput(t, "import", "claude", "--dry-run")
	if err != nil {
		t.Fatal(err)
	}
	if n := strings.Count(out, "would write "); n != 1 || !strings.Contains(out, "dry-run: 1 file would be written (3 unchanged)") {
		t.Errorf("want the one changed rule listed, got %d writes:\n%s", n, out)
	}
}
