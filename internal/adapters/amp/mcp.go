package amp

import (
	"github.com/chemaclass/agnostic-ai/internal/adapters/internal/emit"
	"github.com/chemaclass/agnostic-ai/internal/spec"
)

// buildMCPMap renders every named MCP server into the map that becomes
// `amp.mcpServers` in `.amp/settings.json`. The write itself lives in
// settings.go, which merges this map and the settings hatch into that
// one file in a single pass.
func buildMCPMap(mcps []spec.Entry) map[string]any {
	return emit.MCPServersBy(mcps, buildMCPEntry)
}

func buildMCPEntry(e spec.Entry) map[string]any {
	transport, _ := e.Meta["type"].(string)
	if transport == "" {
		transport = "stdio"
	}
	entry := map[string]any{}
	switch transport {
	case "stdio":
		if cmd, _ := e.Meta["command"].(string); cmd != "" {
			entry["command"] = cmd
		}
		if args := emit.StringSlice(e.Meta["args"]); len(args) > 0 {
			entry["args"] = args
		}
	case "http", "sse":
		if url, _ := e.Meta["url"].(string); url != "" {
			entry["url"] = url
		}
		if h := emit.StringMap(e.Meta["headers"]); len(h) > 0 {
			entry["headers"] = h
		}
		if remote, _ := e.Meta["transport"].(string); remote == "http" || remote == "sse" || remote == "http-first" {
			entry["transport"] = remote
		}
		oauth, _ := e.Meta["oauth"].(map[string]any)
		clientID, _ := oauth["clientId"].(string)
		authURL, _ := oauth["authUrl"].(string)
		tokenURL, _ := oauth["tokenUrl"].(string)
		if clientID != "" && authURL != "" && tokenURL != "" {
			entry["oauth"] = emit.PickKeys(oauth, []string{"clientId", "authUrl", "tokenUrl", "scopes"})
		}
	}
	if env := emit.StringMap(e.Meta["env"]); len(env) > 0 {
		entry["env"] = env
	}
	var keys []string
	emit.MergeCustomTargetMeta(entry, &keys, e.Meta, target, mcpBuiltKeys...)
	return entry
}

// mcpBuiltKeys are the server keys the MCP builder writes itself, so an
// `x-amp` value never overrides them.
var mcpBuiltKeys = []string{
	"command", "args", "url", "headers", "env",
}

// MCPLaunchView reports the `url` and `args` values the MCP builder
// copies from `x-<target>` as written.
func (Adapter) MCPLaunchView() emit.MCPLaunchView {
	return emit.MCPLaunchView{Passthrough: emit.LaunchPassthrough(mcpBuiltKeys...)}
}

// url: https://ampcode.com/docs/customize/mcp
func (Adapter) MCPEnvRefForms() emit.MCPEnvRefForms {
	return emit.MCPEnvRefForms{
		Headers: spec.EnvRefDollar,
		URL:     spec.EnvRefDollar,
	}
}
