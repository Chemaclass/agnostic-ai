package pi

import (
	"fmt"
	"strings"

	"github.com/chemaclass/agnostic-ai/internal/adapters/internal/emit"
	"github.com/chemaclass/agnostic-ai/internal/spec"
)

func mcpServer(entry spec.Entry, collectors ...*emit.Notes) (map[string]any, error) {
	notes := emit.FirstNotes(collectors)
	if entry.Name == "" || strings.IndexFunc(entry.Name, func(r rune) bool {
		return (r < 'a' || r > 'z') && (r < 'A' || r > 'Z') && (r < '0' || r > '9') && r != '_' && r != '-'
	}) >= 0 {
		return nil, fmt.Errorf("pi: MCP %q: server names use only letters, digits, underscores, or hyphens", entry.Name)
	}
	meta := emit.ResolveMeta(entry.Meta, target)
	kind, _ := meta["type"].(string)
	if kind == "sse" {
		return nil, fmt.Errorf("pi: MCP %s: SSE is unsupported; use streamable HTTP", entry.Name)
	}
	if kind != "" && kind != "stdio" && kind != "http" && kind != "streamable-http" {
		return nil, fmt.Errorf("pi: MCP %s: unsupported transport %q", entry.Name, kind)
	}
	command, _ := meta["command"].(string)
	url, _ := meta["url"].(string)
	if command != "" && url != "" || kind == "stdio" && url != "" || (kind == "http" || kind == "streamable-http") && command != "" {
		return nil, fmt.Errorf("pi: MCP %s: transport conflicts with command or URL", entry.Name)
	}
	controls := IsControlOnlyMCP(entry)
	if command == "" && url == "" && !controls {
		return nil, fmt.Errorf("pi: MCP %s: a command or URL is required", entry.Name)
	}
	out := map[string]any{}
	keys := []string{"description", "exposure", "toolExposure"}
	if command != "" {
		keys = append(keys, "command", "args", "env", "cwd", "protocol")
	} else {
		keys = append(keys, "url", "headers", "oauth", "protocol")
	}
	for _, key := range keys {
		if value, ok := meta[key]; ok {
			out[key] = value
		}
	}
	if value, present := out["protocol"]; present {
		if _, ok := value.(string); !ok {
			return nil, fmt.Errorf("pi: MCP %s: protocol must be a string such as \"2026-07-28\" or \"auto\"", entry.Name)
		}
	}
	if seconds, ok := notes.MCPTimeoutSeconds(target, entry, true); ok {
		out["timeout"] = seconds
	}
	if value, present := meta["toolExposure"]; present {
		tools, ok := value.(map[string]any)
		if !ok || !ValidToolExposure(tools) {
			return nil, fmt.Errorf("pi: MCP %s: toolExposure must map tool names or patterns to native exposure values", entry.Name)
		}
		order := entry.KeyOrder("toolExposure")
		if custom, ok := entry.Meta["x-pi"].(map[string]any); ok {
			if _, present := custom["toolExposure"]; present {
				order = entry.KeyOrder("x-pi", "toolExposure")
			}
		}
		wildcardCount, orderedWildcards := 0, map[string]bool{}
		for key := range tools {
			if strings.Contains(key, "*") {
				wildcardCount++
			}
		}
		for _, key := range order {
			if _, exists := tools[key]; exists && strings.Contains(key, "*") {
				orderedWildcards[key] = true
			}
		}
		if wildcardCount > 1 && len(orderedWildcards) != wildcardCount {
			return nil, fmt.Errorf("pi: MCP %s: toolExposure with multiple wildcard patterns needs complete source key order", entry.Name)
		}
		ordered, err := emit.OrderedObject(tools, order)
		if err != nil {
			return nil, fmt.Errorf("pi: MCP %s toolExposure: %w", entry.Name, err)
		}
		out["toolExposure"] = ordered
	}
	if kind != "" {
		out["type"] = kind
	}
	if disabled, ok := meta["disabled"].(bool); ok {
		out["enabled"] = !disabled
	}
	if enabled, ok := meta["enabled"].(bool); ok {
		out["enabled"] = enabled
	}
	return out, nil
}

func buildMCPServers(entries []spec.Entry, collectors ...*emit.Notes) (map[string]any, error) {
	notes := emit.FirstNotes(collectors)
	servers := map[string]any{}
	names := map[string]string{}
	for _, entry := range entries {
		server, err := mcpServer(entry, notes)
		if err != nil {
			return nil, err
		}
		normalized := strings.ReplaceAll(entry.Name, "-", "_")
		if previous, exists := names[normalized]; exists {
			return nil, fmt.Errorf("pi: MCP %s and %s resolve to the same native server name", previous, entry.Name)
		}
		names[normalized] = entry.Name
		servers[entry.Name] = server
	}
	return servers, nil
}

func (Adapter) CheckedUserMCPServers(entries []spec.Entry, collectors ...*emit.Notes) (map[string]any, error) {
	notes := emit.FirstNotes(collectors)
	servers, err := buildMCPServers(entries, notes)
	if err != nil {
		return nil, err
	}
	for _, entry := range entries {
		meta := emit.ResolveMeta(entry.Meta, target)
		server, _ := servers[entry.Name].(map[string]any)
		if server["url"] != nil {
			if auth, ok := meta["auth"]; ok {
				server["auth"] = auth
			}
		}
	}
	for name, raw := range servers {
		server, _ := raw.(map[string]any)
		if server["command"] == nil && server["url"] == nil {
			return nil, fmt.Errorf("pi: MCP %s: a user-level server needs a command or URL; control-only entries apply only in a project", name)
		}
	}
	return servers, nil
}

func (Adapter) MCPLaunchView() emit.MCPLaunchView { return emit.MCPLaunchView{Resolved: true} }

// Pi 1.4.0 mcp.md documents expansion in env and headers only.
func (Adapter) MCPEnvRefForms() emit.MCPEnvRefForms {
	return emit.MCPEnvRefForms{
		Env:     spec.EnvRefDollar,
		Headers: spec.EnvRefDollar,
	}
}
