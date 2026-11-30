package cli

import (
	"slices"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/spec"
)

func TestImportSummaryLine(t *testing.T) {
	for _, tc := range []struct {
		name   string
		counts map[spec.Kind]int
		source string
		same   int
		note   string
		want   string
	}{
		{"singular and plural", map[spec.Kind]int{spec.KindRule: 1, spec.KindAgent: 2}, "claude", 0, "", "imported 1 rule, 2 agents\n"},
		{"fixed order, zeros dropped", map[spec.Kind]int{spec.KindMCP: 1, spec.KindHook: 0, spec.KindSkill: 3, spec.KindRule: 2}, "cursor", 0, "", "imported 2 rules, 3 skills, 1 MCP server\n"},
		{"nothing", map[spec.Kind]int{spec.KindRule: 0}, "zed", 0, "", "nothing to import from zed\n"},
		{"note", map[spec.Kind]int{spec.KindIgnore: 1}, "kilo", 0, "other Kilo configuration is not imported", "imported 1 ignore file (other Kilo configuration is not imported)\n"},
		{"written and unchanged", map[spec.Kind]int{spec.KindRule: 1, spec.KindAgent: 2}, "claude", 1, "", "imported 1 rule, 2 agents (1 unchanged)\n"},
		{"only unchanged", nil, "claude", 4, "", "nothing new to import from claude (4 unchanged)\n"},
		{"unchanged with note", map[spec.Kind]int{spec.KindIgnore: 1}, "kilo", 2, "other Kilo configuration is not imported", "imported 1 ignore file (2 unchanged; other Kilo configuration is not imported)\n"},
		{"nothing with note", nil, "kilo", 0, "other Kilo configuration is not imported", "nothing to import from kilo (other Kilo configuration is not imported)\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := importSummaryLine(tc.counts, tc.same, tc.source, tc.note); got != tc.want {
				t.Errorf("got %q, want %q", got, tc.want)
			}
		})
	}
}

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
