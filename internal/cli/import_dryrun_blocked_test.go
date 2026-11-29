package cli

import (
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/errs"
)

// A dry run of an import that would stop says so in its plan, and still
// fails as the real run does.
func TestImport_DryRunSaysTheImportWouldStop(t *testing.T) {
	nativeImportProject(t, "claude, cursor")
	if _, _, err := importOutput(t, "import", "claude"); err != nil {
		t.Fatal(err)
	}
	mine := "---\nname: x\ndescription: mine\n---\nMy edit.\n"
	writeFile(t, ".agnostic-ai/rules/x.md", mine)

	for _, args := range [][]string{{"--dry-run"}, {"--dry-run", "--diff"}} {
		t.Run(strings.Join(args, " "), func(t *testing.T) {
			out, _, err := importOutput(t, append([]string{"import", "claude"}, args...)...)
			if errs.CodeOf(err) != errs.CodeImportWouldReplace {
				t.Fatalf("want the would-replace error, got %v", err)
			}
			if strings.Contains(err.Error(), "no spec was written") {
				t.Errorf("a preview wrote nothing to begin with: %v", err)
			}
			last := lastLine(out)
			if !strings.Contains(last, "--overwrite") || !strings.Contains(last, "would stop") {
				t.Errorf("the total must say the import would stop without --overwrite: %q\n%s", last, out)
			}
			if strings.Contains(out, "0 conflicts") || strings.Contains(out, "next steps:") {
				t.Errorf("the plan reads like a clean import:\n%s", out)
			}
			if got := readFile(t, ".agnostic-ai/rules/x.md"); got != mine {
				t.Errorf("dry run changed the spec: %q", got)
			}
		})
	}
}

// The real run keeps its own wording: it did undo what it wrote.
func TestImport_RealRunStillSaysNoSpecWasWritten(t *testing.T) {
	nativeImportProject(t, "claude, cursor")
	if _, _, err := importOutput(t, "import", "claude"); err != nil {
		t.Fatal(err)
	}
	writeFile(t, ".agnostic-ai/rules/x.md", "---\nname: x\ndescription: mine\n---\nMy edit.\n")
	_, _, err := importOutput(t, "import", "claude")
	if errs.CodeOf(err) != errs.CodeImportWouldReplace || !strings.Contains(err.Error(), "so no spec was written") {
		t.Errorf("real run: %v", err)
	}
}
