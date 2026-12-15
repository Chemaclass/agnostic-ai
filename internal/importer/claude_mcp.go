package importer

import (
	"path/filepath"
)

const (
	// ClaudeMCPFile is the project-root MCP server registry Claude Code reads.
	ClaudeMCPFile = ".mcp.json"
	// ClaudeMCPKey is the top-level JSON object holding the server map.
	ClaudeMCPKey = "mcpServers"
)

// importClaudeMCP reads `<root>/.mcp.json` and writes one yaml per
// `mcpServers.<name>` entry into dstDir. Project settings rejections restore
// the portable disabled flag. No-op when the registry is absent.
func (im Importer) importClaudeMCP(root, dstDir string) (int, error) {
	return im.importClaudeMCPWithSettings(root, dstDir, claudeDir)
}

func (im Importer) importClaudeMCPWithSettings(root, dstDir, settingsDir string) (int, error) {
	servers, err := im.ReadJSONMapAt(filepath.Join(root, ClaudeMCPFile), ClaudeMCPKey)
	if err != nil || len(servers) == 0 {
		return 0, err
	}
	if err := im.ApplyClaudeMCPDisabled(root, settingsDir, servers); err != nil {
		return 0, err
	}
	return im.writeMCPYAMLs("claude", servers, dstDir)
}

func (im Importer) ApplyClaudeMCPDisabled(root, settingsDir string, servers map[string]any) error {
	path := filepath.Join(root, settingsDir, "settings.json")
	settings, found, err := readNativeJSONWithImporter[struct {
		Disabled []string `json:"disabledMcpjsonServers"`
	}](im, path, false)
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
