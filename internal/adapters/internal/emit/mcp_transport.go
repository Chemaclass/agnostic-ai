package emit

import (
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/chemaclass/agnostic-ai/internal/spec"
)

// MCPTransports says how an adapter treats a spec's `type`, so sync can
// leave a server out with a note where the adapter would write nothing.
// The zero value writes stdio, http, sse and ws, by the portable `type`.
type MCPTransports struct {
	// NoWebSocket: writes no `ws` server and does not say so itself.
	NoWebSocket bool `json:"noWebSocket,omitempty"`
	// NativeType: `x-<target>.type` wins over the portable `type`.
	NativeType bool `json:"nativeType,omitempty"`
	// CommandWins: a server with a command runs it under an unknown `type`.
	CommandWins bool `json:"commandWins,omitempty"`
	// ReportsType: notes or refuses a `type` it cannot write itself.
	ReportsType bool `json:"reportsType,omitempty"`
	// OffSwitchOnly: writes a disabled server as its off switch alone, so
	// the `type` does not matter.
	OffSwitchOnly bool `json:"offSwitchOnly,omitempty"`
}

// PortableMCPTransport resolves the other names a spec's `type` takes:
// `local` is stdio, and `streamable-http` and `remote` are http.
func PortableMCPTransport(kind string) string {
	switch kind {
	case "local":
		return "stdio"
	case "streamable-http", "remote":
		return "http"
	}
	return kind
}

// ResolveMCPTransports returns mcps with the portable transport name as each
// `type`. Native names in an `x-<target>` block stay as written.
func ResolveMCPTransports(mcps []spec.Entry) []spec.Entry {
	out := slices.Clone(mcps)
	for i, e := range out {
		kind, _ := e.Meta["type"].(string)
		if transport := PortableMCPTransport(kind); transport != kind {
			out[i].Meta = maps.Clone(e.Meta)
			out[i].Meta["type"] = transport
		}
	}
	return out
}

// WritableMCPs returns mcps with each portable `type` resolved, and leaves
// out, with a note, a server whose type target cannot write. Agent-only
// servers stay: WritableAgentMCPs checks the ones an agent file takes.
func WritableMCPs(n *Notes, target string, mcps []spec.Entry) []spec.Entry {
	return withoutUnwritableMCPs(n, target, ResolveMCPTransports(mcps), spec.Entry.AgentOnly)
}

// WritableAgentMCPs is WritableMCPs for the agent-only servers target
// writes into agent files.
func WritableAgentMCPs(n *Notes, target string, mcps []spec.Entry) []spec.Entry {
	return withoutUnwritableMCPs(n, target, mcps, func(spec.Entry) bool { return false })
}

func withoutUnwritableMCPs(n *Notes, target string, mcps []spec.Entry, keep func(spec.Entry) bool) []spec.Entry {
	support := declarationsFor(target).MCPTransports
	if support.ReportsType {
		return mcps
	}
	var unknown, webSocket []string
	out := slices.DeleteFunc(slices.Clone(mcps), func(e spec.Entry) bool {
		if keep(e) || support.OffSwitchOnly && HookBoolMeta(e.Meta, "disabled") {
			return false
		}
		meta := e.Meta
		if support.NativeType {
			meta = ResolveMeta(meta, target)
		}
		kind, _ := meta["type"].(string)
		command, _ := meta["command"].(string)
		switch PortableMCPTransport(kind) {
		case "", "stdio", "http", "sse":
			return false
		case "ws":
			if !support.NoWebSocket {
				return false
			}
			webSocket = append(webSocket, strconv.Quote(e.Name))
		default:
			if support.CommandWins && command != "" {
				return false
			}
			unknown = append(unknown, strconv.Quote(e.Name))
		}
		n.EntryOmitted(target, spec.KindMCP, e.Name)
		return true
	})
	n.FieldNoOp(target, spec.KindMCP, "type", len(unknown),
		"an MCP server type is `stdio`, `http`, `sse` or `ws`, so sync leaves out "+strings.Join(unknown, ", "))
	n.FieldNoOp(target, spec.KindMCP, "type", len(webSocket),
		"sync writes no `ws` server here, so it leaves out "+strings.Join(webSocket, ", "))
	return out
}
