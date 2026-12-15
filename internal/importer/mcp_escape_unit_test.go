package importer

import (
	"testing"
)

func TestNormalizeImportedMCP_GeminiHTTPURLKeepsNativeEscape(t *testing.T) {
	servers := map[string]any{"api": map[string]any{"httpUrl": "https://example.com/$${TENANT}/mcp"}}
	NormalizeImportedMCP("gemini", servers)
	server := servers["api"].(map[string]any)
	if server["type"] != "http" || server["url"] != "https://example.com/$$${TENANT}/mcp" {
		t.Errorf("httpUrl should become an escaped url, got %v", server)
	}
}
