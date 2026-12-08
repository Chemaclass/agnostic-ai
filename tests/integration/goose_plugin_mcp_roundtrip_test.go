package integration

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestGoosePluginMCP_RoundTripsExplicitPlugin(t *testing.T) {
	binary := builtBinary(t)
	dir := t.TempDir()
	const path = ".agents/plugins/tools/.mcp.json"
	const manifest = ".agents/plugins/tools/plugin.json"
	const metadata = "{\"name\":\"tools\",\"version\":\"2.0.0\",\"description\":\"Project tools\"}\n"
	writeProjectFile(t, dir, "agnostic-ai.yaml", "version: 1\ntargets: [goose]\noutputs:\n  goose:\n    mcp-file: "+path+"\n")
	writeProjectFile(t, dir, path, `{"mcpServers":{"docs":{"command":"docs-mcp","args":["--test"],"cwd":"${PLUGIN_ROOT}"}}}`)
	writeProjectFile(t, dir, manifest, metadata)
	run := func(args ...string) string {
		t.Helper()
		cmd := exec.Command(binary, args...)
		cmd.Dir = dir
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("%v: %v\n%s", args, err, out)
		}
		return string(out)
	}
	run("import", "goose")
	imported, err := os.ReadFile(filepath.Join(dir, ".agnostic-ai/mcps/docs.yaml"))
	must(t, err)
	if !strings.Contains(string(imported), "command: docs-mcp") {
		t.Errorf("imported server lacks command:\n%s", imported)
	}
	writeProjectFile(t, dir, path, `{"mcpServers":{"local":{"command":"local-mcp"}}}`)
	writeProjectFile(t, dir, ".agnostic-ai/mcps/remote.yaml", "name: remote\ntype: http\nurl: https://example.test/mcp\n")
	out := run("sync")
	if !strings.Contains(out, "Goose") || !strings.Contains(out, "stdio") {
		t.Errorf("missing unsupported transport note:\n%s", out)
	}
	data, err := os.ReadFile(filepath.Join(dir, path))
	must(t, err)
	var doc struct {
		Servers map[string]map[string]any `json:"mcpServers"`
	}
	must(t, json.Unmarshal(data, &doc))
	if doc.Servers["docs"]["command"] != "docs-mcp" || doc.Servers["docs"]["cwd"] != "${PLUGIN_ROOT}" || doc.Servers["local"]["command"] != "local-mcp" || doc.Servers["remote"] != nil {
		t.Errorf("unexpected MCP servers:\n%s", data)
	}
	data, err = os.ReadFile(filepath.Join(dir, manifest))
	must(t, err)
	if string(data) != metadata {
		t.Errorf("hand written manifest changed:\n%s", data)
	}
	run("sync", "--check")
	run("lint")

	before, err := os.ReadFile(filepath.Join(dir, path))
	must(t, err)
	writeProjectFile(t, dir, ".agnostic-ai/mcps/local.yaml", "name: local\ncommand: different-mcp\n")
	cmd := exec.Command(binary, "sync")
	cmd.Dir = dir
	conflict, err := cmd.CombinedOutput()
	if err == nil || !strings.Contains(string(conflict), "user-owned") {
		t.Errorf("sync should refuse a conflicting unowned server: %v\n%s", err, conflict)
	}
	after, err := os.ReadFile(filepath.Join(dir, path))
	must(t, err)
	if string(before) != string(after) {
		t.Errorf("refused sync changed the Goose MCP file:\n%s", after)
	}
}
