package cli

import (
	"os"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

// An import that stops on a file it cannot read writes nothing: half an
// import looks finished, and the next run then meets its own leftovers.
func TestImport_AFailedRunLeavesNoSpecsBehind(t *testing.T) {
	testutil.TempCwd(t)
	silence(t)
	writeFile(t, "agnostic-ai.yaml", "version: 1\ntargets: [claude]\n")
	writeFile(t, ".claude/rules/r.md", "rule body\n")
	writeFile(t, "CLAUDE.md", "# Project\n")
	writeFile(t, ".mcp.json", `{"mcpServers": {`)
	root := NewRootCmd("test")
	root.SetArgs([]string{"import", "claude"})
	if err := root.Execute(); err == nil {
		t.Fatal("import of a broken .mcp.json succeeded")
	}
	for _, path := range []string{".agnostic-ai/rules/r.md", ".agnostic-ai/AGNOSTIC_AI.md"} {
		if _, err := os.Stat(path); !os.IsNotExist(err) {
			t.Errorf("%s was left behind by the failed import (err=%v)", path, err)
		}
	}
}
