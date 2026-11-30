package emit

import (
	"strconv"
	"strings"

	"github.com/chemaclass/agnostic-ai/internal/spec"
)

// RunnableMCPs returns the MCP servers target can start or connect to,
// and records one note naming the ones left out. A spec with neither a
// command nor a url used to reach some tools as an empty entry, such as
// a bare `[mcp_servers.<name>]` table for Codex, and others not at all.
func RunnableMCPs(n *Notes, target string, mcps []spec.Entry) []spec.Entry {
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
		n.EntryOmitted(target, spec.KindMCP, e.Name)
	}
	if len(left) == 0 {
		return mcps
	}
	n.FieldNoOp(target, spec.KindMCP, "command", len(left),
		"an MCP server needs a command or a url as text, with the arguments under args, so sync leaves out "+strings.Join(left, ", "))
	return out
}

// unusableMCP reports a server spec with nothing that says how to reach
// it: no command and no url. A url with no `type` stays, since some
// tools read it as a remote server; lint reports that spec. A spec with
// an `x-<target>` block is left to its adapter, which may read a native
// field from it. Pi takes control-only entries and reports the rest
// itself.
func unusableMCP(target string, e spec.Entry) bool {
	if target == "pi" || e.Name == "" {
		return false
	}
	// A spec may exist only to switch a server off, or to be named by an
	// agent. Adapters read those by name, so they stay.
	if HookBoolMeta(e.Meta, "disabled") || e.AgentOnly() {
		return false
	}
	if native, _ := e.Meta[XPrefix+target].(map[string]any); len(native) > 0 {
		return false
	}
	switch command := e.Meta["command"].(type) {
	case string:
		if strings.TrimSpace(command) != "" {
			return false
		}
	case []any:
		// Only Vibe reads a command written as a list of words.
		if commandListTargets[target] && len(command) > 0 {
			return false
		}
	}
	for _, key := range []string{"url", "httpUrl", "serverUrl"} {
		if url, _ := e.Meta[key].(string); strings.TrimSpace(url) != "" {
			return false
		}
	}
	return true
}

// commandListTargets names the targets whose adapter reads an MCP
// command written as a list of words.
var commandListTargets = map[string]bool{"vibe": true}
