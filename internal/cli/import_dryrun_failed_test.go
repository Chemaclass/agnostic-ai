package cli

import (
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/projectfs"
)

// A real run undoes every write when its only source fails, so the
// preview must not list them or offer the command.
func TestImport_DryRunOfAFailingImportListsNoWrites(t *testing.T) {
	for _, flags := range [][]string{{"--dry-run"}, {"--dry-run", "--diff"}} {
		nativeImportProject(t, "claude, cursor")
		writeFile(t, ".claude/settings.json", "{ not json\n")

		out, err := importOutput(t, append([]string{"import", "claude"}, flags...)...)
		if err == nil || !strings.Contains(err.Error(), "settings.json") {
			t.Fatalf("%v: err = %v, want the settings.json parse failure", flags, err)
		}
		for _, bad := range []string{"would write ", "to write this plan", ".agnostic-ai/rules/x.md"} {
			if strings.Contains(out, bad) {
				t.Errorf("%v: a failed preview printed %q:\n%s", flags, bad, out)
			}
		}
		if !strings.Contains(out, "dry-run: 0 files") {
			t.Errorf("%v: the preview must report an empty plan:\n%s", flags, out)
		}
		if _, statErr := importOutput(t, "import", "claude"); statErr == nil {
			t.Errorf("%v: the real run must fail too", flags)
		}
		if projectfs.FileExists(".agnostic-ai/rules/x.md") {
			t.Errorf("%v: the real run kept a write of a failed import", flags)
		}
	}
}
