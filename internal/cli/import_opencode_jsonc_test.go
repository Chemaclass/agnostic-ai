package cli

import (
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

// OpenCode reads its config as JSONC, so a comment or a trailing comma
// in opencode.json is valid. The MCP reader refused it and stopped the
// whole import.
func TestImportOpencode_ReadsMCPServersFromAConfigWithComments(t *testing.T) {
	testutil.TempCwd(t)
	silence(t)
	writeFile(t, "agnostic-ai.yaml", "version: 1\ntargets: [opencode]\n")
	writeFile(t, "opencode.json", `{
  // the database server
  "mcp": {
    "db": {"type": "local", "command": ["npx", "-y", "srv"],},
  },
}
`)
	execCLI(t, "import", "opencode")
	got := readFile(t, ".agnostic-ai/mcps/db.yaml")
	for _, want := range []string{"command: npx", "srv"} {
		if !strings.Contains(got, want) {
			t.Errorf("mcps/db.yaml lacks %q:\n%s", want, got)
		}
	}
}
