package cli

import (
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/spec"
)

func TestImportSummaryLine(t *testing.T) {
	for _, tc := range []struct {
		name   string
		counts map[spec.Kind]int
		source string
		note   string
		want   string
	}{
		{"singular and plural", map[spec.Kind]int{spec.KindRule: 1, spec.KindAgent: 2}, "claude", "", "imported 1 rule, 2 agents\n"},
		{"fixed order, zeros dropped", map[spec.Kind]int{spec.KindMCP: 1, spec.KindHook: 0, spec.KindSkill: 3, spec.KindRule: 2}, "cursor", "", "imported 2 rules, 3 skills, 1 MCP server\n"},
		{"nothing", map[spec.Kind]int{spec.KindRule: 0}, "zed", "", "nothing to import from zed\n"},
		{"note", map[spec.Kind]int{spec.KindIgnore: 1}, "kilo", "other Kilo configuration is not imported", "imported 1 ignore file (other Kilo configuration is not imported)\n"},
		{"nothing with note", nil, "kilo", "other Kilo configuration is not imported", "nothing to import from kilo (other Kilo configuration is not imported)\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := importSummaryLine(tc.counts, tc.source, tc.note); got != tc.want {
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
