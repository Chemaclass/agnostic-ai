package adapters

import "github.com/chemaclass/agnostic-ai/internal/adapters/internal/emit"

func init() { emit.MCPCommandListFor = mcpCommandListFor }

func mcpCommandListFor(target string) bool {
	adapter, ok := registry[target].(interface{ AcceptsMCPCommandList() bool })
	return ok && adapter.AcceptsMCPCommandList()
}
