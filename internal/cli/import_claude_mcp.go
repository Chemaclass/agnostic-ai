package cli

import (
	"path/filepath"
)

const (
	// claudeMCPFile is the project-root MCP server registry Claude Code reads.
	claudeMCPFile = ".mcp.json"
	// claudeMCPKey is the top-level JSON object holding the server map.
	claudeMCPKey = "mcpServers"
)

// importClaudeMCP reads `<root>/.mcp.json` and writes one yaml per
// `mcpServers.<name>` entry into dstDir. Project settings rejections restore
// the portable disabled flag. No-op when the registry is absent.
func importClaudeMCP(root, dstDir string) (int, error) {
	return importClaudeMCPWithSettings(root, dstDir, claudeDir)
}

func importClaudeMCPWithSettings(root, dstDir, settingsDir string) (int, error) {
	servers, err := readJSONMapAt(filepath.Join(root, claudeMCPFile), claudeMCPKey)
	if err != nil || len(servers) == 0 {
		return 0, err
	}
	if err := applyClaudeMCPDisabled(root, settingsDir, servers); err != nil {
		return 0, err
	}
	return writeMCPYAMLs("claude", servers, dstDir)
}

func applyClaudeMCPDisabled(root, settingsDir string, servers map[string]any) error {
	path := filepath.Join(root, settingsDir, "settings.json")
	settings, found, err := readNativeJSON[struct {
		Disabled []string `json:"disabledMcpjsonServers"`
	}](path, false)
	if err != nil || !found {
		return err
	}
	for _, name := range settings.Disabled {
		if server, ok := servers[name].(map[string]any); ok {
			server["disabled"] = true
		}
	}
	return nil
}
