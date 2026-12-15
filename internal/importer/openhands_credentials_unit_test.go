package importer

import (
	"testing"
)

func TestImportOpenhands_RefusesLiteralMCPConfigCredential(t *testing.T) {
	_, err := openhandsNativeAgentFields([]byte("---\nname: web\ndescription: w\nmcp_config:\n  mcpServers:\n    api:\n      url: https://x.example\n      headers:\n        Authorization: Bearer abc123\n---\nBody\n"))
	if err == nil {
		t.Fatal("mcp_config kept a literal credential")
	}
}
