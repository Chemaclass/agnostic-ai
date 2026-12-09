package adapters

import "github.com/chemaclass/agnostic-ai/internal/adapters/internal/emit"

func init() { emit.MCPCommandListFor = AcceptsMCPCommandList }

// AcceptsMCPCommandList reports whether target can launch a list of command words.
func AcceptsMCPCommandList(target string) bool {
	adapter, ok := registry[target].(mcpCommandListAccepter)
	return ok && adapter.AcceptsMCPCommandList()
}
