package antigravity

import (
	"fmt"

	"github.com/chemaclass/agnostic-ai/internal/adapters/internal/emit"
	"github.com/chemaclass/agnostic-ai/internal/spec"
)

// emitMCP writes .agents/mcp_config.json (or the outputs.antigravity.mcp-file
// override) with one entry per MCP spec under the root `mcpServers` key.
// No file is written when mcps is empty or every entry renders empty.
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

// buildMCPDocument renders the {"mcpServers": {...}} document. Entries
// missing their transport's required field render empty and are
// skipped, so a spec with nothing to run or connect to never produces a
// dead entry.
func buildMCPDocument(mcps []spec.Entry, notes *emit.Notes) (string, error) {
	servers := buildMCPServers(mcps, notes)
	if len(servers) == 0 {
		return "", nil
	}
	raw, err := emit.MarshalJSONIndent(map[string]any{"mcpServers": servers})
	if err != nil {
		return "", fmt.Errorf("marshal antigravity mcp: %w", err)
	}
	return string(raw) + "\n", nil
}

func (Adapter) UserMCPServers(mcps []spec.Entry, notes *emit.Notes) map[string]any {
	return buildMCPServers(mcps, notes)
}

func buildMCPServers(mcps []spec.Entry, notes *emit.Notes) map[string]any {
	unsupported := 0
	servers := emit.MCPServersBy(mcps, func(e spec.Entry) map[string]any {
		if transport := mcpTransport(e); transport == "sse" || transport == "ws" {
			unsupported++
			notes.EntryOmitted(target, spec.KindMCP, e.Name)
			return nil
		}
		return buildMCPServer(e, notes)
	})
	notes.CoverageGap(target, spec.KindMCP, unsupported, "Antigravity supports stdio and Streamable HTTP; set type: http if the address also serves Streamable HTTP")
	return servers
}

// buildMCPServer renders one `mcpServers` entry with the fields
// Antigravity's own doc confirms (antigravity.google/docs/mcp?tab=ide): stdio
// carries `command` plus optional `args` / `env` / `cwd`; Streamable HTTP,
// the only remote transport, carries `serverUrl` plus optional `headers`.
// Both accept `disabled` as its own boolean, the vendor's documented name for
// the field (unlike codex and kilo, which map the spec's `disabled` onto
// their own `enabled: false`). This builder keeps emitting `serverUrl`;
// Antigravity also accepts `url` as an alias, but not `httpUrl`.
//
// The portable `timeout` (milliseconds) becomes `timeoutSeconds`, rounded
// up to whole seconds. Antigravity applies that one value to connecting,
// listing tools and each tool call, so a small value also shortens the
// connect limit. `x-antigravity.timeoutSeconds` wins and is written as
// given, which is how a negative value turns the limits off.
//
// Three more documented fields (`authProviderType`, `oauth`,
// `disabledTools`, same page) have no dedicated case here: rather than
// enumerate every field the vendor might add next, this builder ends
// with emit.MergeCustomTargetMeta, so an entry's `x-antigravity` block
// reaches the rendered object verbatim, the same escape hatch zed and
// warp already give their own unmapped fields. `description`, `roots`,
// and a `type` discriminant remain unconfirmed for Antigravity and stay
// reachable only that way too: no vendor-confirmed shape, no guess, but
// no dead end either (#588).
func buildMCPServer(e spec.Entry, notes *emit.Notes) map[string]any {
	transport := mcpTransport(e)
	if transport == "" {
		transport = "stdio"
	}
	out := map[string]any{}
	switch transport {
	case "stdio":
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
		if cwd, _ := e.Meta["cwd"].(string); cwd != "" {
			out["cwd"] = cwd
		}
	case "http":
		url, _ := e.Meta["url"].(string)
		if url == "" {
			return nil
		}
		out["serverUrl"] = url
		if h := emit.StringMap(e.Meta["headers"]); len(h) > 0 {
			out["headers"] = h
		}
	default:
		return nil
	}
	if disabled, _ := e.Meta["disabled"].(bool); disabled {
		out["disabled"] = true
	}
	if !hasNativeTimeoutSeconds(e) {
		if seconds, ok := notes.MCPTimeoutSeconds(target, e, false); ok {
			out["timeoutSeconds"] = seconds
		}
	}
	var keys []string
	emit.MergeCustomTargetMeta(out, &keys, e.Meta, target, mcpBuiltKeys...)
	return out
}

// mcpTransport is the entry's `type`, or `http` for an `sse` or `ws` server
// whose `x-antigravity.type` says it serves Streamable HTTP.
func mcpTransport(e spec.Entry) string {
	portable, _ := e.Meta["type"].(string)
	if portable != "sse" && portable != "ws" {
		return portable
	}
	custom, _ := e.Meta[emit.XPrefix+target].(map[string]any)
	switch custom["type"] {
	case "http", "streamable-http", "remote":
		return "http"
	}
	return portable
}

// hasNativeTimeoutSeconds reports an `x-antigravity.timeoutSeconds`, which
// passes through as written and wins over the portable `timeout`.
func hasNativeTimeoutSeconds(e spec.Entry) bool {
	custom, _ := e.Meta[emit.XPrefix+target].(map[string]any)
	_, set := custom["timeoutSeconds"]
	return set
}

// mcpBuiltKeys are the server keys the MCP builder writes itself, so an
// `x-antigravity` value never overrides them. `timeout` is read as seconds
// and written only as `timeoutSeconds`.
var mcpBuiltKeys = []string{
	"command", "args", "env", "cwd", "serverUrl", "headers", "disabled", "timeout",
}

// MCPLaunchView reports the `url` and `args` values the MCP builder
// copies from `x-<target>` as written.
func (Adapter) MCPLaunchView() emit.MCPLaunchView {
	return emit.MCPLaunchView{Passthrough: emit.LaunchPassthrough(mcpBuiltKeys...)}
}
