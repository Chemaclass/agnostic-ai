package cli

import (
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

// AGENTS.md is read by codex later in the same run, so the claude step
// must not warn that its content is lost.
func TestImport_NoUncapturedWarningForAFileALaterSourceReads(t *testing.T) {
	nativeImportProject(t, "claude, cursor")
	writeFile(t, "AGENTS.md", "# Other\n\nUse spaces.\n")

	out, err := importOutput(t, "import", "claude", "codex")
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
	out, err := importOutput(t, "import", "claude")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "unique content not captured") {
		t.Errorf("a file no source reads must still be reported:\n%s", out)
	}
}

// A later source that fails before it reads AGENTS.md captured nothing,
// so the warning that protects the file must still print.
func TestImport_UncapturedWarningStaysWhenTheLaterSourceFails(t *testing.T) {
	nativeImportProject(t, "claude, cursor")
	writeFile(t, "AGENTS.md", "# Other\n\nUse spaces.\n")
	writeFile(t, ".codex/config.toml", "[mcp_servers\nbroken = \n")

	out, err := importOutput(t, "import", "claude", "codex")
	if err == nil {
		t.Fatalf("a malformed codex config must fail the codex step:\n%s", out)
	}
	if strings.Contains(readFile(t, ".agnostic-ai/AGNOSTIC_AI.md"), "Use spaces.") {
		t.Fatal("the fixture must fail before AGENTS.md is merged")
	}
	if !strings.Contains(out, "AGENTS.md has unique content not captured") {
		t.Errorf("the run kept the claude import and dropped the warning:\n%s", out)
	}
}

func TestImport_HelpDoesNotSayLastWins(t *testing.T) {
	out, err := importOutput(t, "import", "--help")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out, "last-wins") {
		t.Errorf("help still says multi-source import is last-wins:\n%s", out)
	}
}

// use imports several sources in one run too, so codex merging AGENTS.md
// after claude settles the warning there as well.
func TestUse_NoUncapturedWarningForAFileALaterSourceReads(t *testing.T) {
	testutil.Chdir(t, t.TempDir())
	writeFile(t, "CLAUDE.md", "# Project\n\nUse tabs.\n")
	writeFile(t, "AGENTS.md", "# Other\n\nUse spaces.\n")
	writeFile(t, ".codex/config.toml", "model = \"gpt-5\"\n")
	log := captureLog(t)

	if out, err := runCLI(t, "use", "gemini"); err != nil {
		t.Fatalf("use gemini: %v\n%s", err, out)
	}
	if strings.Contains(log.String(), "unique content not captured") {
		t.Errorf("warned about a file the same run merges:\n%s", log.String())
	}
	if main := readFile(t, ".agnostic-ai/AGNOSTIC_AI.md"); !strings.Contains(main, "Use tabs.") || !strings.Contains(main, "Use spaces.") {
		t.Errorf("both files must be merged: %q", main)
	}
}
