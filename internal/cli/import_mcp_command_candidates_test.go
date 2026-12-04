package cli

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/errs"
	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

const importMCPCommandCandidates = `name: demo
description: Original label
# Keep the launch choice in the source.
command-candidates:
  - command: ./node_modules/.bin/demo
    args: [mcp]
  - command: global-demo
    args: [mcp]
`

func TestImport_MCPCommandCandidatesKeepExactSourceInPreviewAndImport(t *testing.T) {
	testutil.TempCwd(t)
	silence(t)
	source := t.TempDir()
	path := filepath.Join(source, "demo.yaml")
	writeFile(t, "agnostic-ai.yaml", "version: 1\ntargets: [claude]\nsources:\n  mcps: "+filepath.ToSlash(source)+"\n")
	writeFile(t, path, importMCPCommandCandidates)
	writeFile(t, "node_modules/.bin/demo", "")
	mustSync(t)

	out, err := runAbsoluteImportCLI(t, "import", "claude", "--dry-run", "--diff")
	if err != nil || !strings.Contains(filepath.ToSlash(out), "unchanged "+filepath.ToSlash(path)) {
		t.Errorf("preview should leave the candidate list unchanged: %v\n%s", err, out)
	}
	if out, err := runAbsoluteImportCLI(t, "import", "claude"); err != nil {
		t.Fatalf("import should retain the source: %v\n%s", err, out)
	}
	if got := readFile(t, path); got != importMCPCommandCandidates {
		t.Errorf("import changed the source bytes:\n%s", got)
	}
}

func TestImport_MCPCommandCandidatesKeepTheListWhenAnotherFieldChanges(t *testing.T) {
	testutil.TempCwd(t)
	silence(t)
	const path = ".agnostic-ai/mcps/demo.yaml"
	writeFile(t, "agnostic-ai.yaml", "version: 1\ntargets: [claude]\n")
	writeFile(t, path, importMCPCommandCandidates)
	writeFile(t, "node_modules/.bin/demo", "")
	mustSync(t)
	native := readFile(t, ".mcp.json")
	if !strings.Contains(native, "Original label") {
		t.Fatalf("missing source description in native MCP:\n%s", native)
	}
	writeFile(t, ".mcp.json", strings.Replace(native, "Original label", "Edited label", 1))

	if out, err := runCLI(t, "import", "claude"); err != nil {
		t.Fatalf("import edited description: %v\n%s", err, out)
	}
	got := readFile(t, path)
	for _, want := range []string{"description: Edited label", "command-candidates:", "global-demo", "# Keep the launch choice in the source."} {
		if !strings.Contains(got, want) {
			t.Errorf("import omitted %q:\n%s", want, got)
		}
	}
	if strings.Contains(got, "\ncommand:") || strings.Contains(got, "\nargs:") {
		t.Errorf("import flattened part of the list:\n%s", got)
	}
}

func TestImport_MCPCommandCandidatesRequireOverwriteForAnEditedLaunch(t *testing.T) {
	testutil.TempCwd(t)
	silence(t)
	const path = ".agnostic-ai/mcps/demo.yaml"
	writeFile(t, "agnostic-ai.yaml", "version: 1\ntargets: [claude]\n")
	writeFile(t, path, importMCPCommandCandidates)
	writeFile(t, "node_modules/.bin/demo", "")
	mustSync(t)
	writeFile(t, ".mcp.json", strings.Replace(readFile(t, ".mcp.json"), "./node_modules/.bin/demo", "different-command", 1))

	if _, err := runCLI(t, "import", "claude"); errs.CodeOf(err) != errs.CodeImportWouldReplace || !strings.Contains(err.Error(), "command-candidates") {
		t.Fatalf("import should report the candidate list would be lost: %v", err)
	}
	if got := readFile(t, path); got != importMCPCommandCandidates {
		t.Errorf("refused import changed the source:\n%s", got)
	}
	if out, err := runCLI(t, "import", "claude", "--overwrite"); err != nil {
		t.Fatalf("overwrite changed command: %v\n%s", err, out)
	}
	got := readFile(t, path)
	if !strings.Contains(got, "command: different-command") || strings.Contains(got, "command-candidates:") {
		t.Errorf("overwrite should write only the new launch:\n%s", got)
	}
}
