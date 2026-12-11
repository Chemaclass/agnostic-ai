package cli

import (
	"slices"
	"strings"
	"testing"
)

// Every importer reports through the one helper.
func TestImport_SummaryIsTheSameShapeForEverySource(t *testing.T) {
	nativeImportProject(t, "claude, cursor")
	out, err := importOutput(t, "import", "claude", "cursor")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"imported 1 rule, 1 agent, 1 skill, 1 MCP server, 1 instructions file\n", "imported 1 rule\n"} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q:\n%s", want, out)
		}
	}
	out, err = importOutput(t, "import", "zed")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "nothing to import from zed\n") {
		t.Errorf("an empty import must say so:\n%s", out)
	}
}

// A re-import tells what it wrote from what it left as it was, in the
// same shape for every source.
func TestImport_SummarySeparatesWrittenFromUnchanged(t *testing.T) {
	nativeImportProject(t, "claude, cursor")
	if _, err := importOutput(t, "import", "claude", "cursor"); err != nil {
		t.Fatal(err)
	}
	writeFile(t, ".claude/agents/b.md", "---\nname: b\ndescription: agent b\n---\nDo more.\n")
	out, err := importOutput(t, "import", "claude", "cursor")
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(out, "\n")
	for _, want := range []string{"imported 1 agent (5 unchanged)", "nothing new to import from cursor (1 unchanged)"} {
		if !slices.Contains(lines, want) {
			t.Errorf("missing the line %q:\n%s", want, out)
		}
	}
}
