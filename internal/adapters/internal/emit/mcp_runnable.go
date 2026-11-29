package emit

import (
	"strconv"
	"strings"

	"github.com/chemaclass/agnostic-ai/internal/spec"
)

// RunnableMCPs returns the MCP servers target can start or connect to,
// and records one note naming the ones left out. A spec with no command,
// or a url and no `type`, used to reach some tools as an empty entry,
// such as a bare `[mcp_servers.<name>]` table for Codex, and others not
// at all.
func RunnableMCPs(target string, mcps []spec.Entry) []spec.Entry {
	var out []spec.Entry
	var left []string
	for i, e := range mcps {
		if !unusableMCP(target, e) {
			if out != nil {
				out = append(out, e)
			}
			continue
		}
		if out == nil {
			out = append(make([]spec.Entry, 0, len(mcps)), mcps[:i]...)
		}
		left = append(left, strconv.Quote(e.Name))
	}
	if len(left) == 0 {
		return mcps
	}
	NoteFieldNoOp(target, spec.KindMCP, "command", len(left),
		"an MCP server needs a command, or a url with type: http, sse or ws, so sync leaves out "+strings.Join(left, ", "))
	return out
}

// unusableMCP reports a server spec with nothing that says how to reach
// it over its transport: no command for a stdio server, no url for a
// remote one. A url with no `type` counts, since every adapter reads
// that spec as stdio. A spec with an `x-<target>` block is left to its
// adapter, which may read a native field from it; Pi takes control-only
// entries; and an unknown `type` is left for lint to report.
func unusableMCP(target string, e spec.Entry) bool {
	if target == "pi" || e.Name == "" {
		return false
	}
	if native, _ := e.Meta[XPrefix+target].(map[string]any); len(native) > 0 {
		return false
	}
	keys := []string{"command"}
	switch transport, _ := e.Meta["type"].(string); transport {
	case "", "stdio", "local":
	case "http", "streamable-http", "remote", "sse", "ws":
		keys = []string{"url", "httpUrl", "serverUrl"}
	default:
		return false
	}
	for _, key := range keys {
		switch v := e.Meta[key].(type) {
		case string:
			if strings.TrimSpace(v) != "" {
				return false
			}
		case []any:
			if len(v) > 0 {
				return false
			}
		}
	}
	return true
}
