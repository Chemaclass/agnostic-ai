package importer

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestOpencodeMCPReview_V1NamedServersAcceptsURLHeader(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, OpencodeMCPFile), `{"mcp":{"servers":{"type":"local","command":["srv"],"headers":{"url":"https://example.test"}}}}`)
	if err := importFromOpencode(dir, rootSources()); err != nil {
		t.Fatalf("valid V1 server with URL header: %v", err)
	}
	if got := readFile(t, filepath.Join(dir, "mcps", "servers.yaml")); !strings.Contains(got, "command: srv") {
		t.Errorf("V1 server was not adopted: %s", got)
	}
}

func TestImportFromOpencode_V1ServerNamedServers(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, OpencodeMCPFile), `{"mcp":{"servers":{"type":"local","command":["srv"]}}}`)
	if err := importFromOpencode(dir, rootSources()); err != nil {
		t.Fatal(err)
	}
	if got := readFile(t, filepath.Join(dir, "mcps", "servers.yaml")); !strings.Contains(got, "command: srv") {
		t.Errorf("V1 server named servers was not imported: %s", got)
	}
}
