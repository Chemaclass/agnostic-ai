package cli

import (
	"path/filepath"
	"testing"
)

// Grok and CodeBuddy check their user-level servers before they render them.
func TestSyncUser_MCPTypeNamesWriteTheSameEntry(t *testing.T) {
	for target, file := range map[string]string{"grok": ".grok/config.toml", "codebuddy": ".codebuddy/.mcp.json"} {
		for name, portable := range map[string]string{"local": "stdio", "streamable-http": "http", "remote": "http"} {
			t.Run(target+"/"+name, func(t *testing.T) {
				written := func(kind string) string {
					home, source := userAgentTestHome(t)
					t.Setenv("GROK_HOME", "")
					server := "url: https://server.example/mcp\n"
					if portable == "stdio" {
						server = "command: server\n"
					}
					writeFile(t, filepath.Join(source, "mcps", "docs.yaml"), "name: docs\ntype: "+kind+"\n"+server)
					if _, warnings, err := runUserAgentTest("--only", target); err != nil {
						t.Fatalf("type: %s: %v %s", kind, err, warnings)
					}
					return readFile(t, filepath.Join(home, filepath.FromSlash(file)))
				}
				if got, want := written(name), written(portable); got != want {
					t.Errorf("type: %s wrote\n%s\nwant what type: %s writes:\n%s", name, got, portable, want)
				}
			})
		}
	}
}

// Qoder reads both spellings as Streamable HTTP, so a hand-written entry
// with the longer one is the server the spec describes.
func TestSyncUser_QoderAdoptsAStreamableHTTPServer(t *testing.T) {
	home, source := userAgentTestHome(t)
	writeFile(t, filepath.Join(source, "mcps", "docs.yaml"), "name: docs\ntype: streamable-http\nurl: https://server.example/mcp\n")
	path := filepath.Join(home, ".qoder", "settings.json")
	writeFile(t, path, `{"mcpServers":{"docs":{"type":"streamable-http","url":"https://server.example/mcp"}}}`)
	if _, warnings, err := runUserAgentTest("--only", "qoder"); err != nil {
		t.Fatalf("%v %s", err, warnings)
	}
}
