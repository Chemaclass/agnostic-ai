package cli

import (
	"maps"
	"strings"
	"testing"
)

// A dry run wrote nothing, so it must not say the import happened or
// that sync is next.
func TestImport_DryRunPrintsOnlyThePlan(t *testing.T) {
	dir := nativeImportProject(t, "claude, cursor")
	before := snapshotProject(t, dir)

	out, _, err := importOutput(t, "import", "claude", "--dry-run")
	if err != nil {
		t.Fatal(err)
	}

	if strings.Contains(out, "next steps:") || strings.Contains(out, "also detected") {
		t.Errorf("dry run printed the next steps of a real import:\n%s", out)
	}
	for _, line := range strings.Split(out, "\n") {
		if strings.HasPrefix(line, "imported ") || strings.Contains(line, "seeded from") {
			t.Errorf("dry run says the import happened: %q\n%s", line, out)
		}
	}
	if !strings.Contains(out, "agnostic-ai import claude") || !strings.Contains(out, "nothing was written") {
		t.Errorf("dry run must name the command that writes the plan:\n%s", out)
	}
	if after := snapshotProject(t, dir); !maps.Equal(before, after) {
		t.Errorf("dry run changed the project")
	}
}

// A warning is not routine status: the dry run keeps it.
func TestImport_DryRunKeepsWarnings(t *testing.T) {
	nativeImportProject(t, "claude, cursor")
	writeFile(t, "AGENTS.md", "# Other\n\nUse spaces.\n")
	out, _, err := importOutput(t, "import", "claude", "--dry-run")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "AGENTS.md has unique content not captured") {
		t.Errorf("dry run dropped a warning:\n%s", out)
	}
}
