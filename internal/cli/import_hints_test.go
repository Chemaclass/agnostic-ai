package cli

import (
	"slices"
	"strings"
	"testing"
)

// A tool whose files an import already read, or sync wrote, is not a
// source left to import.
func TestImport_HintsLeaveOutSourcesAlreadyInTheSpecs(t *testing.T) {
	nativeImportProject(t, "claude, cursor")
	out, err := importOutput(t, "import", "claude")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "also detected cursor: run 'agnostic-ai import cursor' to import it") {
		t.Errorf("a source not imported yet must be suggested, without a slash:\n%s", out)
	}
	if _, err := importOutput(t, "import", "cursor"); err != nil {
		t.Fatal(err)
	}

	out, err = importOutput(t, "import", "cursor")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out, "also detected") {
		t.Errorf("suggests a source an earlier run imported:\n%s", out)
	}

	if _, err := importOutput(t, "sync"); err != nil {
		t.Fatal(err)
	}
	out, err = importOutput(t, "import", "cursor")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out, "also detected") {
		t.Errorf("suggests a tool whose files sync wrote:\n%s", out)
	}

	// A file of the tool's own that no import read and sync did not
	// write is still there to migrate.
	writeFile(t, "agnostic-ai.yaml", "version: 1\ntargets: [claude, cursor, gemini]\n")
	if _, err := importOutput(t, "sync"); err != nil {
		t.Fatal(err)
	}
	out, err = importOutput(t, "import", "cursor")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out, "also detected") {
		t.Errorf("suggests gemini, which holds only what sync wrote:\n%s", out)
	}
	writeFile(t, ".gemini/commands/mine.toml", "description = \"Mine\"\nprompt = \"Do it.\"\n")
	out, err = importOutput(t, "import", "cursor")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "also detected gemini") {
		t.Errorf("a hand-written file next to synced ones must be suggested:\n%s", out)
	}
}

// A tool file edited by hand after sync wrote it, or after an import read
// it, holds something no spec has yet, so the tool is a hint again.
func TestImport_HintComesBackForAToolFileEditedSince(t *testing.T) {
	const hint = "  also detected cursor: run 'agnostic-ai import cursor' to import it"
	hinted := func(out string) bool { return slices.Contains(strings.Split(out, "\n"), hint) }
	nativeImportProject(t, "claude, cursor")
	if _, err := importOutput(t, "import", "claude", "cursor"); err != nil {
		t.Fatal(err)
	}
	if _, err := importOutput(t, "sync"); err != nil {
		t.Fatal(err)
	}
	out, err := importOutput(t, "import", "claude")
	if err != nil {
		t.Fatal(err)
	}
	if hinted(out) {
		t.Fatalf("cursor holds only what sync wrote:\n%s", out)
	}

	writeFile(t, ".cursor/rules/y.mdc", readFile(t, ".cursor/rules/y.mdc")+"Edited by hand.\n")
	out, err = importOutput(t, "import", "claude")
	if err != nil {
		t.Fatal(err)
	}
	if !hinted(out) {
		t.Errorf("a cursor file edited after sync must bring the hint back:\n%s", out)
	}

	if _, err := importOutput(t, "import", "cursor"); err != nil {
		t.Fatal(err)
	}
	out, err = importOutput(t, "import", "claude")
	if err != nil {
		t.Fatal(err)
	}
	if hinted(out) {
		t.Errorf("the import read the edit, so cursor has nothing left:\n%s", out)
	}

	writeFile(t, ".cursor/rules/z.mdc", "---\ndescription: rule z\nalwaysApply: true\n---\nRule z body.\n")
	out, err = importOutput(t, "import", "claude")
	if err != nil {
		t.Fatal(err)
	}
	if !hinted(out) {
		t.Errorf("a cursor file added after its import must bring the hint back:\n%s", out)
	}
}

// Claude reads MCP servers from the project root .mcp.json, outside its
// folder, so a server added there after the import brings the hint back.
func TestImport_HintComesBackForANewServerInTheRootMCPFile(t *testing.T) {
	const hint = "  also detected claude: run 'agnostic-ai import claude' to import it"
	nativeImportProject(t, "claude, cursor")
	if _, err := importOutput(t, "import", "claude"); err != nil {
		t.Fatal(err)
	}
	out, err := importOutput(t, "import", "cursor")
	if err != nil {
		t.Fatal(err)
	}
	if slices.Contains(strings.Split(out, "\n"), hint) {
		t.Fatalf("claude was just imported:\n%s", out)
	}
	writeFile(t, ".mcp.json", `{"mcpServers":{"fs":{"command":"npx","args":["-y","fs"]},"git":{"command":"git-mcp"}}}`+"\n")
	out, err = importOutput(t, "import", "cursor")
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(strings.Split(out, "\n"), hint) {
		t.Errorf("a server added to .mcp.json must bring the claude hint back:\n%s", out)
	}
}
