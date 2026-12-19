package kiro

import (
	"fmt"

	"github.com/chemaclass/agnostic-ai/internal/adapters/internal/emit"
	"github.com/chemaclass/agnostic-ai/internal/spec"
)

// AgentMCPForm reports that an agent's `mcpServers` is a map of inline
// server definitions only (kiro.dev/docs/custom-agents/configuration-reference/).
func (Adapter) AgentMCPForm() emit.AgentMCPForm {
	return emit.AgentMCPForm{Key: "mcpServers"}
}

// agentMCPTimeoutKeys are the per-server timeouts, in milliseconds, that
// Kiro documents on agent `mcpServers` entries: `timeout` for the
// connection handshake and `requestTimeout` per call. Its
// `.kiro/settings/mcp.json` lists only `requestTimeout`.
var agentMCPTimeoutKeys = []string{"timeout", "requestTimeout"}

// AgentMCPServers renders mcps in the .kiro/settings/mcp.json server
// shape, plus the agent-only timeouts set under `x-kiro`. The portable
// `timeout` is not written: Kiro splits it into two limits, and the spec
// does not say which one it means.
func (Adapter) AgentMCPServers(mcps []spec.Entry, notes *emit.Notes) map[string]any {
	mcps = notes.DropMCPDisabled(target, mcps, "a disabled server is left out of the agent file")
	servers := notes.BuildMCPServersMap(mcps, emit.MCPSchemaServersMap, emit.WithKiroMCPExtras())
	for _, e := range mcps {
		server, ok := servers[e.Name].(map[string]any)
		if !ok {
			continue
		}
		custom, _ := e.Meta[emit.XPrefix+target].(map[string]any)
		for _, key := range agentMCPTimeoutKeys {
			raw, set := custom[key]
			if !set || raw == nil {
				continue
			}
			if ms, ok := wholeMilliseconds(notes, e.Name, key, raw, "agent files"); ok {
				server[key] = ms
			}
		}
		_, native := custom["timeout"]
		_, perCall := custom["requestTimeout"]
		// One line per server: notes repeat per agent, and identical
		// lines print once.
		if _, set := e.Meta["timeout"]; set && !native && !perCall {
			notes.Project(fmt.Sprintf("%s: MCP %s timeout is not written to agent files, since Kiro splits it into a handshake and a per-call limit; set x-kiro.timeout or x-kiro.requestTimeout in milliseconds", target, e.Name))
		}
	}
	return servers
}

func wholeMilliseconds(notes *emit.Notes, name, key string, raw any, file string) (int, bool) {
	ms, whole := emit.WholeNumber(raw)
	if !whole || ms <= 0 {
		notes.Project(fmt.Sprintf("%s: MCP %s x-%s.%s %v is not a positive whole number of milliseconds, so it is not written to %s", target, name, target, key, raw, file))
		return 0, false
	}
	return ms, true
}

// projectMCPServers renders mcps for .kiro/settings/mcp.json, plus the
// per-call `x-kiro.requestTimeout` Kiro lists on its project servers.
func projectMCPServers(mcps []spec.Entry, notes *emit.Notes) map[string]any {
	servers := notes.BuildMCPServersMap(mcps, emit.MCPSchemaServersMap, emit.WithKiroMCPExtras())
	for _, e := range mcps {
		server, ok := servers[e.Name].(map[string]any)
		if !ok {
			continue
		}
		custom, _ := e.Meta[emit.XPrefix+target].(map[string]any)
		raw, set := custom["requestTimeout"]
		if !set || raw == nil {
			continue
		}
		if ms, ok := wholeMilliseconds(notes, e.Name, "requestTimeout", raw, ".kiro/settings/mcp.json"); ok {
			server["requestTimeout"] = ms
		}
	}
	return servers
}
