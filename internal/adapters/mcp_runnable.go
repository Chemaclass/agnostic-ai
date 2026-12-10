package adapters

import "github.com/chemaclass/agnostic-ai/internal/adapters/internal/emit"

// AcceptsMCPCommandList reports whether target can launch a list of command words.
func AcceptsMCPCommandList(target string) bool {
	return emit.MCPCommandListFor(target)
}
