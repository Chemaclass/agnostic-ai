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
	writeProjectFile(t, dir, path, `{"mcpServers":{"docs":{"command":"docs-mcp","args":["--test","${PLUGIN_ROOT}/config.json"],"env":{"DB_PATH":"${PLUGIN_ROOT}/data","API_TOKEN":"${PLUGIN_ROOT}/example-secret","URL":"${PLUGIN_ROOT}/data?access_token=example-secret"},"cwd":"${PLUGIN_ROOT}"}}}`)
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
	for _, want := range []string{"DB_PATH: !literal $${PLUGIN_ROOT}/data", "API_TOKEN: ${API_TOKEN}", "URL: ${URL}"} {
		if !strings.Contains(string(imported), want) {
			t.Errorf("imported server lacks %q:\n%s", want, imported)
		}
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
	env, _ := doc.Servers["docs"]["env"].(map[string]any)
	if len(env) != 1 || env["DB_PATH"] != "${PLUGIN_ROOT}/data" {
		t.Errorf("unexpected docs server env: %v", env)
	}
	args, _ := doc.Servers["docs"]["args"].([]any)
	if len(args) != 2 || args[1] != "${PLUGIN_ROOT}/config.json" {
		t.Errorf("unexpected docs server args: %v", args)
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

func TestGoosePluginMCP_RespectsExclusiveManifestPaths(t *testing.T) {
	binary := builtBinary(t)
	const plugin = ".agents/plugins/tools/"
	for _, tt := range []struct {
		name     string
		paths    string
		manifest string
		loads    bool
	}{
		{name: "excludes default", paths: `["./custom.json"]`, manifest: "plugin.json"},
		{name: "lists default", paths: `["./custom.json","./.mcp.json"]`, manifest: ".plugin/plugin.json", loads: true},
		{name: "names default", paths: `"./.mcp.json"`, manifest: ".goose-plugin/plugin.json", loads: true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			manifest := `{"name":"tools","mcpServers":{"paths":` + tt.paths + `,"exclusive":true}}`
			writeProjectFile(t, dir, "agnostic-ai.yaml", "version: 1\ntargets: [goose]\noutputs:\n  goose:\n    mcp-file: "+plugin+".mcp.json\n")
			writeProjectFile(t, dir, plugin+tt.manifest, manifest)
			writeProjectFile(t, dir, ".agnostic-ai/mcps/docs.yaml", "name: docs\ncommand: docs-mcp\n")
			cmd := exec.Command(binary, "sync")
			cmd.Dir = dir
			output, err := cmd.CombinedOutput()
			if err != nil {
				t.Fatalf("sync: %v\n%s", err, output)
			}
			data, err := os.ReadFile(filepath.Join(dir, plugin+".mcp.json"))
			if tt.loads {
				if err != nil || !strings.Contains(string(data), "docs-mcp") {
					t.Errorf("Goose MCP configuration = %s, %v", data, err)
				}
			} else {
				if !os.IsNotExist(err) || !strings.Contains(string(output), "exclusive") {
					t.Errorf("sync should skip an undiscoverable file: %v\n%s", err, output)
				}
			}
			after, err := os.ReadFile(filepath.Join(dir, plugin+tt.manifest))
			must(t, err)
			if string(after) != manifest {
				t.Errorf("hand written manifest changed:\n%s", after)
			}
			writeProjectFile(t, dir, plugin+".mcp.json", `{"mcpServers":{"native":{"command":"native-mcp"}}}`)
			cmd = exec.Command(binary, "import", "goose")
			cmd.Dir = dir
			output, err = cmd.CombinedOutput()
			if err != nil {
				t.Fatalf("import: %v\n%s", err, output)
			}
			native, err := os.ReadFile(filepath.Join(dir, ".agnostic-ai/mcps/native.yaml"))
			if tt.loads {
				if err != nil || !strings.Contains(string(native), "native-mcp") {
					t.Errorf("Goose native server was not imported: %s, %v", native, err)
				}
			} else if !os.IsNotExist(err) || !strings.Contains(string(output), "exclusive") {
				t.Errorf("import should skip an undiscoverable server: %v\n%s", err, output)
			}
		})
	}
}

func TestGoosePluginMCP_ImportRejectsMissingCommandWithoutPartialSpecs(t *testing.T) {
	dir := t.TempDir()
	path := ".agents/plugins/tools/.mcp.json"
	writeProjectFile(t, dir, "agnostic-ai.yaml", "version: 1\ntargets: [goose]\noutputs:\n  goose:\n    mcp-file: "+path+"\n")
	writeProjectFile(t, dir, path, `{"mcpServers":{"docs":{"command":"docs-mcp","metadata":"extra"},"remote":{"url":"https://example.test/mcp"}}}`)
	cmd := exec.Command(builtBinary(t), "import", "goose")
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	if err == nil || !strings.Contains(string(out), `"remote" requires a command`) {
		t.Errorf("import should reject the invalid server: %v\n%s", err, out)
	}
	files, err := filepath.Glob(filepath.Join(dir, ".agnostic-ai/mcps/*.yaml"))
	must(t, err)
	if len(files) > 0 {
		t.Errorf("import wrote partial specs: %v", files)
	}
	writeProjectFile(t, dir, path, `{"mcpServers":{"docs":{"command":"docs-mcp","metadata":"extra"}}}`)
	cmd = exec.Command(builtBinary(t), "import", "goose")
	cmd.Dir = dir
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Errorf("import should accept extra metadata on a runnable server: %v\n%s", err, out)
	}
}

func TestGoosePluginMCP_ImportRejectsInvalidNativeFieldTypes(t *testing.T) {
	binary := builtBinary(t)
	for _, tt := range []struct {
		name  string
		field string
	}{
		{name: "args", field: `"args":[null]`},
		{name: "env", field: `"env":{"TOKEN":12}`},
		{name: "cwd", field: `"cwd":{}`},
	} {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			const path = ".agents/plugins/tools/.mcp.json"
			writeProjectFile(t, dir, "agnostic-ai.yaml", "version: 1\ntargets: [goose]\noutputs:\n  goose:\n    mcp-file: "+path+"\n")
			writeProjectFile(t, dir, path, `{"mcpServers":{"valid":{"command":"valid-mcp"},"broken":{"command":"broken-mcp",`+tt.field+`}}}`)
			cmd := exec.Command(binary, "import", "goose")
			cmd.Dir = dir
			out, err := cmd.CombinedOutput()
			if err == nil || !strings.Contains(string(out), `"broken": `+tt.name+" must") {
				t.Errorf("import should reject the invalid field: %v\n%s", err, out)
			}
			files, err := filepath.Glob(filepath.Join(dir, ".agnostic-ai/mcps/*.yaml"))
			must(t, err)
			if len(files) > 0 {
				t.Errorf("import wrote partial specs: %v", files)
			}
		})
	}
}
