package junie

import (
	"fmt"

	"github.com/chemaclass/agnostic-ai/internal/adapters/internal/emit"
	"github.com/chemaclass/agnostic-ai/internal/spec"
)

// maxMCPTimeoutMs is the longest per-server MCP timeout Junie accepts.
// junie.jetbrains.com/docs/junie-cli-mcp-configuration.html: "The value
// must be between 1000 (1 second) and 3600000 (1 hour). Values outside
// this range are ignored, a warning is logged, and the 60-second default
// is used."
const maxMCPTimeoutMs = 3600000

// noteMCPTimeoutsAboveLimit writes each value as given, since Junie logs its
// own warning, and tells the user Junie will use 60 seconds instead.
func noteMCPTimeoutsAboveLimit(mcps []spec.Entry, collectors ...*emit.Notes) {
	notes := emit.FirstNotes(collectors)
	for _, m := range mcps {
		ms, ok := emit.IntField(emit.ResolveMeta(m.Meta, target), "timeout")
		if !ok || ms <= maxMCPTimeoutMs {
			continue
		}
		notes.Project(fmt.Sprintf("%s: MCP %s timeout %d ms is above Junie's limit of %d ms, so Junie ignores it and uses 60 seconds", target, m.Name, ms, maxMCPTimeoutMs))
	}
}

// checkMCPOAuth stops sync on a callbackPort Junie would ignore, and notes an
// oauth object on a stdio server, where Junie documents none.
func checkMCPOAuth(mcps []spec.Entry, collectors ...*emit.Notes) error {
	notes := emit.FirstNotes(collectors)
	for _, m := range mcps {
		meta := emit.ResolveMeta(m.Meta, target)
		oauth, ok := meta["oauth"].(map[string]any)
		if !ok {
			continue
		}
		if port, set := oauth["callbackPort"]; set {
			n, whole := emit.WholeNumber(port)
			if !whole || n < 1 || n > 65535 {
				return fmt.Errorf("%s: MCP %s: oauth.callbackPort must be a whole number from 1 to 65535, got %v", target, m.Name, port)
			}
		}
		if kind, _ := meta["type"].(string); kind == "" || kind == "stdio" || kind == "local" {
			notes.Project(fmt.Sprintf("%s: MCP %s sets oauth, which has no effect on a stdio server, so sync leaves it out", target, m.Name))
		}
	}
	return nil
}
