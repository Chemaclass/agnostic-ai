package importer

import (
	"path/filepath"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

func TestImportAntigravity_ProjectPathUsesPhysicalRoot(t *testing.T) {
	root := config.ResolveSourceExisting(t.TempDir())
	alias := filepath.Join(t.TempDir(), "project-alias")
	testutil.DirectoryAlias(t, root, alias)
	path := filepath.Join(root, ".agents", "plugins", "team", "mcp.json")
	writeFile(t, path, `{"mcpServers":{}}`)
	got, checkRoot, ok := importProjectSourcePath(alias, path)
	if !ok {
		t.Fatal("project file rejected through directory alias")
	}
	if checkRoot != root || got != path {
		t.Errorf("mapped file and root = %q, %q, want %q, %q", got, checkRoot, path, root)
	}
}
