package cli

import (
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/errs"
)

func TestImport_UnknownSourceSuggestsTheClosestName(t *testing.T) {
	nativeImportProject(t, "claude")
	_, _, err := importOutput(t, "import", "claud")
	if errs.CodeOf(err) != errs.CodeImportFileUnknown || !strings.Contains(err.Error(), "did you mean claude?") {
		t.Errorf("want a suggestion, got %v", err)
	}
	_, _, err = importOutput(t, "import", "claude", "cursr")
	if err == nil || !strings.Contains(err.Error(), "did you mean cursor?") {
		t.Errorf("want a suggestion for the second source, got %v", err)
	}
	_, _, err = importOutput(t, "import", "nothinglikeit")
	if err == nil || strings.Contains(err.Error(), "did you mean") || !strings.Contains(err.Error(), "supported: ") {
		t.Errorf("a name close to nothing lists the sources: %v", err)
	}
}

func TestImport_SourceNamesIgnoreLetterCase(t *testing.T) {
	nativeImportProject(t, "claude")
	if _, _, err := importOutput(t, "import", "Claude"); err != nil {
		t.Fatalf("import Claude: %v", err)
	}
	if got := readFile(t, ".agnostic-ai/rules/x.md"); !strings.Contains(got, "Rule x body.") {
		t.Errorf("rule not imported: %q", got)
	}
	if _, _, err := importOutput(t, "import", "ALL", "--dry-run"); err != nil {
		t.Errorf("import ALL: %v", err)
	}
}
