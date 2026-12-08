package windsurf

import (
	"fmt"

	"github.com/chemaclass/agnostic-ai/internal/adapters/internal/emit"
	"github.com/chemaclass/agnostic-ai/internal/spec"
)

// emitMCP writes .devin/mcp_config.json (default; override via
// outputs.windsurf.mcp-file). No file is written when mcps is empty or
// every entry renders empty. See the package doc for the confirmed
// schema.
func emitMCP(sess *emit.Session, mcps []spec.Entry, path string, dryRun bool) error {
	doc, err := buildMCPDocument(mcps, sess.Notes())
	if err != nil {
		return err
	}
	if doc == "" {
		return nil
	}
	return sess.WriteFile(path, doc, dryRun)
}

// buildMCPDocument renders the {"mcpServers": {...}} document Devin
// Local's project-scoped MCP config file expects. Entries missing
// their transport's required field render empty and are skipped, so a
// spec with nothing to run or connect to never produces a dead entry.
func buildMCPDocument(mcps []spec.Entry, collectors ...*emit.Notes) (string, error) {
	servers := (Adapter{}).UserMCPServers(mcps, collectors...)
	if len(servers) == 0 {
		return "", nil
	}
	raw, err := emit.MarshalJSONIndent(map[string]any{"mcpServers": servers})
	if err != nil {
		return "", fmt.Errorf("windsurf: marshal mcp: %w", err)
	}
	return string(raw) + "\n", nil
}

func (Adapter) UserMCPServers(mcps []spec.Entry, collectors ...*emit.Notes) map[string]any {
	notes := emit.FirstNotes(collectors)
	dropped := 0
	servers := emit.MCPServersBy(mcps, func(e spec.Entry) map[string]any {
		if e.Meta["type"] == "ws" {
			dropped++
			notes.EntryOmitted(target, spec.KindMCP, e.Name)
			return nil
		}
		return buildMCPServer(e)
	})
	notes.CoverageGap(target, spec.KindMCP, dropped,
		"WebSocket transport is not supported; Devin documents only http and legacy sse for URL servers")
	return servers
}

// buildMCPServer renders one `mcpServers` entry with the fields
// docs.devin.ai/cli/extensibility/mcp/configuration confirms for
// project scope (`.devin/mcp_config.json`). Local (stdio) carries
// `command` (required) plus optional `args` / `env`. Remote (Streamable
// HTTP by default, or legacy SSE) carries `url` (required) plus
// optional `transport` (`http` or `sse`), `headers`, `oauthClientId`,
// `oauthClientSecret`, `oauthResource`, and `oauthScopes`. Both
// transports accept `disabledTools` (tool names hidden from the agent)
// and `disabled`. The CLI's own `devin mcp enable|disable` commands
// toggle the literal `disabled` key on the same file, unlike the trae and antigravity
// adapters, where the same key is unconfirmed and stripped before it
// ever reaches the file (see StripMCPDisabled in the shared emit
// package).
//
// The shared emit.MCPSchemaServersMap builder always writes the
// transport discriminant under the key `type`. Devin's own field is
// spelled `transport`, so this adapter holds its own schema here
// rather than reuse that builder, the same reason trae and antigravity
// hold their own.
func buildMCPServer(e spec.Entry) map[string]any {
	transport, _ := e.Meta["type"].(string)
	if transport == "" {
		transport = "stdio"
	}
	out := map[string]any{}
	switch transport {
	case "http", "sse":
		url, _ := e.Meta["url"].(string)
		if url == "" {
			return nil
		}
		out["url"] = url
		out["transport"] = transport
		if h := emit.StringMap(e.Meta["headers"]); len(h) > 0 {
			out["headers"] = h
		}
		if id, _ := e.Meta["oauthClientId"].(string); id != "" {
			out["oauthClientId"] = id
		}
		if secret, _ := e.Meta["oauthClientSecret"].(string); secret != "" {
			out["oauthClientSecret"] = secret
		}
		// oauthResource has three vendor-documented states: unset
		// (default, the server URL), a non-empty override, and an
		// explicit "" that omits the OAuth resource parameter
		// entirely. The `ok` check (rather than a non-empty guard)
		// keeps that third state distinguishable from "not set".
		if resource, ok := e.Meta["oauthResource"].(string); ok {
			out["oauthResource"] = resource
		}
		if scopes := emit.StringSlice(e.Meta["oauthScopes"]); len(scopes) > 0 {
			out["oauthScopes"] = scopes
		}
	default: // stdio
		cmd, _ := e.Meta["command"].(string)
		if cmd == "" {
			return nil
		}
		out["command"] = cmd
		if args := emit.StringSlice(e.Meta["args"]); len(args) > 0 {
			out["args"] = args
		}
		if env := emit.StringMap(e.Meta["env"]); len(env) > 0 {
			out["env"] = env
		}
	}
	if disabled, _ := e.Meta["disabled"].(bool); disabled {
		out["disabled"] = true
	}
	if tools := emit.StringSlice(e.Meta["disabledTools"]); len(tools) > 0 {
		out["disabledTools"] = tools
	}
	return out
}

// url, args: https://docs.devin.ai/desktop/cascade/mcp#config-interpolation
func (Adapter) MCPEnvRefForms() emit.MCPEnvRefForms {
	return emit.MCPEnvRefForms{
		Env:     spec.EnvRefDollarEnv,
		Headers: spec.EnvRefDollarEnv,
		URL:     spec.EnvRefDollarEnv,
		Args:    spec.EnvRefDollarEnv,
	}
}
