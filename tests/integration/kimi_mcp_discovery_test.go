package integration

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestKimiMCPDiscovery_ReportsNestedProjectOutput(t *testing.T) {
	binary := builtBinary(t)
	for _, tt := range []struct {
		name     string
		git      bool
		nested   bool
		override string
	}{
		{name: "nested Git project", git: true, nested: true},
		{name: "nested Git project with override", git: true, nested: true, override: "custom/mcp.json"},
		{name: "Git root", git: true},
		{name: "outside Git"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			root := t.TempDir()
			git := func(args ...string) string {
				t.Helper()
				out, err := exec.Command("git", append([]string{"-C", root}, args...)...).CombinedOutput()
				if err != nil {
					t.Fatalf("git %v: %v\n%s", args, err, out)
				}
				return strings.TrimSpace(string(out))
			}
			if tt.git {
				git("init", "-q")
			}
			project := root
			if tt.nested {
				project = filepath.Join(root, "packages", "api")
				writeProjectFile(t, root, ".kimi-code/mcp.json", "{\"mcpServers\":{}}\n")
			}
			config := "version: 1\ntargets: [kimi]\n"
			mcpFile := ".kimi-code/mcp.json"
			if tt.override != "" {
				mcpFile = tt.override
				config += "outputs:\n  kimi:\n    mcp-file: " + mcpFile + "\n"
			}
			writeProjectFile(t, project, "agnostic-ai.yaml", config)
			writeProjectFile(t, project, ".agnostic-ai/mcps/docs.yaml", "name: docs\ncommand: docs-mcp\n")
			run := func(args ...string) string {
				t.Helper()
				cmd := exec.Command(binary, args...)
				cmd.Dir = project
				out, err := cmd.CombinedOutput()
				if err != nil {
					t.Fatalf("%v: %v\n%s", args, err, out)
				}
				return string(out)
			}

			out := run("sync")
			if tt.nested {
				for _, want := range []string{
					"note: Kimi Code 2.9.0 and later",
					filepath.ToSlash(filepath.Join("packages", "api", mcpFile)),
					git("rev-parse", "--show-toplevel"),
					"configure them in .kimi-code/mcp.json",
				} {
					if !strings.Contains(out, want) {
						t.Errorf("sync output lacks %q:\n%s", want, out)
					}
				}
			} else if strings.Contains(out, "Kimi Code 2.9.0 and later") {
				t.Errorf("sync reported an MCP discovery gap:\n%s", out)
			}
			outputPath := filepath.Join(project, mcpFile)
			before, err := os.ReadFile(outputPath)
			must(t, err)
			if !strings.Contains(string(before), "\"command\": \"docs-mcp\"") {
				t.Errorf("MCP server missing from generated file:\n%s", before)
			}
			run("sync", "--check")
			run("sync", "--plan")
			after, err := os.ReadFile(outputPath)
			must(t, err)
			if string(after) != string(before) {
				t.Errorf("check or plan changed %s:\n%s", outputPath, after)
			}
			if tt.nested {
				data, err := os.ReadFile(filepath.Join(root, ".kimi-code", "mcp.json"))
				must(t, err)
				if string(data) != "{\"mcpServers\":{}}\n" {
					t.Errorf("Git-root MCP file changed:\n%s", data)
				}
				if _, err := os.Stat(filepath.Join(root, ".mcp.json")); !os.IsNotExist(err) {
					t.Errorf("Git-root MCP mirror should not exist: %v", err)
				}
			}
		})
	}
}
