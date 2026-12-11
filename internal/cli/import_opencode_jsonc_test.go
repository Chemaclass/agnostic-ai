package cli

import (
	"path/filepath"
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

func TestReadOpencodeProjectConfig_RejectsDataAfterObject(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, ".opencode", "opencode.jsonc")
	writeFile(t, path, "{}\nnull\n")

	im := newCLIImporter(defaultOutput())
	_, err := im.readOpencodeProjectConfig(root)
	if err == nil || !strings.Contains(err.Error(), "unexpected data after configuration object") || !strings.Contains(err.Error(), path) {
		t.Errorf("readOpencodeProjectConfig = %v, want the invalid file and trailing data error", err)
	}
}
