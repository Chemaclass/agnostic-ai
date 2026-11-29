package cli

import (
	"strings"
	"testing"
)

// A tool whose files an import already read, or sync wrote, is not a
// source left to import.
func TestImport_HintsLeaveOutSourcesAlreadyInTheSpecs(t *testing.T) {
	nativeImportProject(t, "claude, cursor")
	out, _, err := importOutput(t, "import", "claude")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "also detected cursor: run 'agnostic-ai import cursor' to import it") {
		t.Errorf("a source not imported yet must be suggested, without a slash:\n%s", out)
	}
	if _, _, err := importOutput(t, "import", "cursor"); err != nil {
		t.Fatal(err)
	}

	out, _, err = importOutput(t, "import", "cursor")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out, "also detected") {
		t.Errorf("suggests a source an earlier run imported:\n%s", out)
	}

	if _, _, err := importOutput(t, "sync"); err != nil {
		t.Fatal(err)
	}
	out, _, err = importOutput(t, "import", "cursor")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out, "also detected") {
		t.Errorf("suggests a tool whose files sync wrote:\n%s", out)
	}

	// A file of the tool's own that no import read and sync did not
	// write is still there to migrate.
	writeFile(t, "agnostic-ai.yaml", "version: 1\ntargets: [claude, cursor, gemini]\n")
	if _, _, err := importOutput(t, "sync"); err != nil {
		t.Fatal(err)
	}
	out, _, err = importOutput(t, "import", "cursor")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out, "also detected") {
		t.Errorf("suggests gemini, which holds only what sync wrote:\n%s", out)
	}
	writeFile(t, ".gemini/commands/mine.toml", "description = \"Mine\"\nprompt = \"Do it.\"\n")
	out, _, err = importOutput(t, "import", "cursor")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "also detected gemini") {
		t.Errorf("a hand-written file next to synced ones must be suggested:\n%s", out)
	}
}
