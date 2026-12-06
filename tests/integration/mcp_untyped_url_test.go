package integration

import (
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// A url with no `type` is a stdio server with no command, so most targets
// cannot write it. These four read the url as a remote server.
func TestSync_MCPWithURLAndNoTypeAcrossTargets(t *testing.T) {
	binary := builtBinary(t)
	for _, tc := range []struct {
		target string
		writes bool
		file   string
	}{
		{"junie", false, ".junie/mcp/mcp.json"},
		{"claude", false, ".mcp.json"},
		{"cursor", false, ".cursor/mcp.json"},
		{"codex", false, ".codex/config.toml"},
		{"copilot", false, ".vscode/mcp.json"},
		{"opencode", false, "opencode.json"},
		{"grok", true, ".grok/config.toml"},
		{"kimi", true, ".kimi-code/mcp.json"},
		{"pi", true, ".pi/mcp.json"},
		{"vibe", true, ".vibe/config.toml"},
	} {
		t.Run(tc.target, func(t *testing.T) {
			dir := t.TempDir()
			for path, body := range map[string]string{
				"agnostic-ai.yaml":                "targets: [" + tc.target + "]\n",
				".agnostic-ai/mcps/typeless.yaml": "name: typeless\nurl: https://example.test/mcp\n",
			} {
				if err := os.MkdirAll(filepath.Dir(filepath.Join(dir, path)), 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(filepath.Join(dir, path), []byte(body), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			cmd := exec.Command(binary, "sync")
			cmd.Dir = dir
			cmd.Env = append(os.Environ(), "HOME="+filepath.Join(dir, "home"))
			out, err := cmd.CombinedOutput()
			if err != nil {
				t.Fatalf("sync: %v\n%s", err, out)
			}
			written := ""
			_ = filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
				rel, _ := filepath.Rel(dir, path)
				if err != nil || d.IsDir() || strings.HasPrefix(rel, ".agnostic-ai") || rel == "agnostic-ai.yaml" {
					return nil
				}
				if data, _ := os.ReadFile(path); strings.Contains(string(data), "typeless") {
					written += filepath.ToSlash(rel) + " "
				}
				return nil
			})
			if tc.writes {
				if written != tc.file+" " {
					t.Errorf("wrote the server to %q, want %s\n%s", written, tc.file, out)
				}
				if !strings.Contains(readFileString(t, filepath.Join(dir, tc.file)), "https://example.test/mcp") {
					t.Errorf("%s lost the url", tc.file)
				}
				if strings.Contains(string(out), "type: http") {
					t.Errorf("a target that writes the server must not get the type note:\n%s", out)
				}
				return
			}
			if written != "" {
				t.Errorf("wrote the server to %q, want no entry for it\n%s", written, out)
			}
			if !strings.Contains(string(out), `"typeless"`) || !strings.Contains(string(out), "type: http") {
				t.Errorf("want one note naming the server and the missing type:\n%s", out)
			}
			if strings.Contains(string(out), "1 MCP server") {
				t.Errorf("the summary counts a server that was not written:\n%s", out)
			}
		})
	}
}

func readFileString(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}
