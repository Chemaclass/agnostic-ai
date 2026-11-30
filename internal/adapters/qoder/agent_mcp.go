package qoder

import (
	"github.com/chemaclass/agnostic-ai/internal/adapters/internal/emit"
	"github.com/chemaclass/agnostic-ai/internal/spec"
)

// AgentMCPForm reports that a subagent's `mcpServers` takes a
// "Server-name array, inline server object, or a mix"
// (docs.qoder.com/cli/subagent).
func (Adapter) AgentMCPForm() emit.AgentMCPForm {
	return emit.AgentMCPForm{Key: "mcpServers", Names: true}
}

// AgentMCPServers renders mcps in the settings.json server shape, whose
// fields the subagent page lists for inline servers.
func (Adapter) AgentMCPServers(mcps []spec.Entry, collectors ...*emit.Notes) map[string]any {
	mcps = emit.FirstNotes(collectors).DropMCPDisabled(target, mcps, "a disabled server is left out of the agent file")
	return buildMCPMap(emit.FirstNotes(collectors).DropMCPWebSocket(target, mcps, mcpWebSocketGapReason))
}
