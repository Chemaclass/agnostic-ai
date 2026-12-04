package cli

import (
	"encoding/json"
	"fmt"
)

const packApplyTOMLContainer = "mcp_servers"

func readPackApplyMCP(data []byte, entry packApplyMCP) (json.RawMessage, bool, error) {
	servers, err := packApplyMCPServers(data, entry)
	if err != nil {
		return nil, false, err
	}
	value, present := servers[entry.name]
	if !present {
		return nil, false, nil
	}
	if _, ok := value.(map[string]any); !ok {
		return nil, false, fmt.Errorf("%s: MCP server %q is not an object", entry.path, entry.name)
	}
	canonical, err := json.Marshal(value)
	if err != nil {
		return nil, false, fmt.Errorf("encode %s server %q: %w", entry.path, entry.name, err)
	}
	return canonical, true, nil
}

func packApplyMCPContainerExists(data []byte, entry packApplyMCP) (bool, error) {
	servers, err := packApplyMCPServers(data, entry)
	return servers != nil, err
}

func packApplyMCPServers(data []byte, entry packApplyMCP) (map[string]any, error) {
	if data == nil {
		return nil, nil
	}
	var doc map[string]any
	var err error
	switch entry.container {
	case packApplyTOMLContainer:
		doc, err = parsePackApplyTOML(data)
	case "mcpServers", "servers":
		doc, err = parsePackApplyJSON(data)
	default:
		return nil, fmt.Errorf("%s: unsupported MCP container %q", entry.path, entry.container)
	}
	if err != nil {
		return nil, fmt.Errorf("parse %s: %w", entry.path, err)
	}
	value, present := doc[entry.container]
	if !present {
		return nil, nil
	}
	servers, ok := value.(map[string]any)
	if !ok {
		return nil, fmt.Errorf("%s: MCP container %q is not an object", entry.path, entry.container)
	}
	return servers, nil
}

func editPackApplyMCP(data []byte, entry packApplyMCP, remove bool) ([]byte, error) {
	if entry.name == "" {
		return nil, fmt.Errorf("%s: missing MCP server name", entry.path)
	}
	_, present, err := readPackApplyMCP(data, entry)
	if err != nil {
		return nil, err
	}
	if remove && !present {
		return data, nil
	}
	if entry.container == packApplyTOMLContainer {
		return editPackApplyTOML(data, entry, present, remove)
	}
	if entry.container != "mcpServers" && entry.container != "servers" {
		return nil, fmt.Errorf("%s: unsupported MCP container %q", entry.path, entry.container)
	}
	return editPackApplyJSON(data, entry, remove)
}
