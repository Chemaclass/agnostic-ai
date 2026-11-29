package cli

import (
	"strings"
	"testing"
)

// AGENTS.md is read by codex later in the same run, so the claude step
// must not warn that its content is lost.
func TestImport_NoUncapturedWarningForAFileALaterSourceReads(t *testing.T) {
	nativeImportProject(t, "claude, cursor")
	writeFile(t, "AGENTS.md", "# Other\n\nUse spaces.\n")

	out, _, err := importOutput(t, "import", "claude", "codex")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out, "unique content not captured") {
		t.Errorf("warned about a file the same run merges:\n%s", out)
	}
	main := readFile(t, ".agnostic-ai/AGNOSTIC_AI.md")
	if !strings.Contains(main, "Use tabs.") || !strings.Contains(main, "Use spaces.") {
		t.Errorf("both files must be merged: %q", main)
	}
}

// Claude alone still warns: nothing else in the run reads AGENTS.md.
func TestImport_UncapturedWarningStaysForASingleSource(t *testing.T) {
	nativeImportProject(t, "claude, cursor")
	writeFile(t, "AGENTS.md", "# Other\n\nUse spaces.\n")
	out, _, err := importOutput(t, "import", "claude")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "unique content not captured") {
		t.Errorf("a file no source reads must still be reported:\n%s", out)
	}
}

func TestImport_HelpDoesNotSayLastWins(t *testing.T) {
	out, _, err := importOutput(t, "import", "--help")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out, "last-wins") {
		t.Errorf("help still says multi-source import is last-wins:\n%s", out)
	}
}
