package cline

import (
	"github.com/chemaclass/agnostic-ai/internal/adapters/internal/emit"
	"github.com/chemaclass/agnostic-ai/internal/spec"
)

func (Adapter) UserMCPServers(mcps []spec.Entry, collectors ...*emit.Notes) map[string]any {
	notes := emit.FirstNotes(collectors)
	unsupported := 0
	servers := emit.MCPServersBy(mcps, func(entry spec.Entry) map[string]any {
		meta := notes.ResolveMeta(entry.Meta, target)
		kind, _ := meta["type"].(string)
		server := map[string]any{}
		switch kind {
		case "", "stdio", "local":
			command, _ := meta["command"].(string)
			if command == "" {
				return nil
			}
			server["command"] = command
			if args := emit.StringSlice(meta["args"]); len(args) > 0 {
				server["args"] = args
			}
			if env := emit.StringMap(meta["env"]); len(env) > 0 {
				server["env"] = env
			}
			if cwd, _ := meta["cwd"].(string); cwd != "" {
				server["cwd"] = cwd
			}
		case "http", "sse":
			url, _ := meta["url"].(string)
			if url == "" {
				return nil
			}
			server["url"] = url
			server["type"] = kind
			if kind == "http" {
				server["type"] = "streamableHttp"
			}
			if headers := emit.StringMap(meta["headers"]); len(headers) > 0 {
				server["headers"] = headers
			}
			if client, _ := meta["oauthClient"].(map[string]any); client != nil {
				if id, _ := client["clientId"].(string); id != "" {
					oauthClient := map[string]any{"clientId": id}
					if secret, _ := client["clientSecret"].(string); secret != "" {
						oauthClient["clientSecret"] = secret
					}
					server["oauthClient"] = oauthClient
				}
			}
		default:
			unsupported++
			notes.EntryOmitted(target, spec.KindMCP, entry.Name)
			return nil
		}
		if disabled, _ := meta["disabled"].(bool); disabled {
			server["disabled"] = true
		}
		if timeout, ok := notes.MCPTimeoutSeconds(target, entry, true); ok {
			server["timeout"] = timeout
		}
		return server
	})
	notes.CoverageGap(target, spec.KindMCP, unsupported, "Cline CLI supports stdio, Streamable HTTP and legacy SSE transports")
	return servers
}
