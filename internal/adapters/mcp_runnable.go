package adapters

import (
	"github.com/chemaclass/agnostic-ai/internal/adapters/internal/emit"
	"github.com/chemaclass/agnostic-ai/internal/spec"
)

// AcceptsMCPCommandList reports whether target can launch a list of command words.
func AcceptsMCPCommandList(target string) bool {
	return emit.MCPCommandListFor(target)
}

// targetMCPs returns the servers a can write, with the portable `type`
// names resolved. An external adapter gets each `type` as the spec has it.
func targetMCPs(a Adapter, mcps []spec.Entry, notes *Notes) []spec.Entry {
	if _, inTree := registry[a.Name()]; inTree {
		mcps = emit.WritableMCPs(notes, a.Name(), mcps)
	}
	return emit.RunnableMCPs(notes, a.Name(), mcps)
}

// PortableMCPTransport is the transport a spec's `type` names.
func PortableMCPTransport(kind string) string { return emit.PortableMCPTransport(kind) }

// ResolveMCPTransports returns mcps with that transport as each `type`.
func ResolveMCPTransports(mcps []spec.Entry) []spec.Entry { return emit.ResolveMCPTransports(mcps) }
