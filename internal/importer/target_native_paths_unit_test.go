package importer

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestImport_ProjectCommandNamespaceRefusesDestinationCollision(t *testing.T) {
	root := t.TempDir()
	native := filepath.Join(root, "native")
	source := filepath.Join(root, "source")
	existing := "---\nname: reuse\n---\n\nKeep this body.\n"
	collision := filepath.Join(source, "team", "check.md")
	writeFile(t, collision, existing)
	writeFile(t, filepath.Join(native, "reuse.md"), "Flat native body.\n")
	writeFile(t, filepath.Join(native, "team", "check.md"), "Nested native body.\n")

	n, err := importNamespacedMarkdownCommands(native, source, "codebuddy", codebuddyReconciledFields, importCodebuddyCommand)
	if err == nil || !strings.Contains(err.Error(), "conflicts with") || n != 0 {
		t.Errorf("expected a collision before writing, got %d imports and %v", n, err)
	}
	if got := readFile(t, collision); got != existing {
		t.Errorf("changed an existing spec after a collision:\n%s", got)
	}
}

func TestImport_ContinueFindsNestedAndYmlMCPBlocks(t *testing.T) {
	root := t.TempDir()
	native := filepath.Join(root, continueMCPServersDir)
	writeFile(t, filepath.Join(native, "root.yml"), "mcpServers:\n  - name: root\n    command: echo\n")
	writeFile(t, filepath.Join(native, "team", "server.yaml"), "mcpServers:\n  - name: nested\n    command: echo\n")
	writeFile(t, filepath.Join(native, "other-team", "server.yaml"), "mcpServers:\n  - name: other\n    command: echo\n")
	writeFile(t, filepath.Join(native, "team", "ignored.json"), "{")
	dst := filepath.Join(root, "mcps")
	if n, err := importContinueMCPs(root, dst); err != nil || n != 3 {
		t.Fatalf("imported %d MCP blocks, error %v", n, err)
	}
	for _, name := range []string{"root", "nested", "other"} {
		got := readContinueImportedMCP(t, filepath.Join(dst, name+".yaml"))
		if got["name"] != name || got["command"] != "echo" {
			t.Errorf("imported %s as %#v", name, got)
		}
	}
}
