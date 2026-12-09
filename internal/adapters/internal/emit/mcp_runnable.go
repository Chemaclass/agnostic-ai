package emit

import (
	"strconv"
	"strings"

	"github.com/chemaclass/agnostic-ai/internal/spec"
)

// MCPCommandListFor looks up whether the adapter accepts a list of command words.
func MCPCommandListFor(target string) bool {
	return declarationsFor(target).MCPCommandList
}

// untypedURLReaders write the url of a spec that has a url and no `type`:
// each reads it as a remote server. Every other target treats the spec as
// a stdio server with no command, so it gets a bare or empty entry, or none.
var untypedURLReaders = map[string]bool{"grok": true, "kimi": true, "pi": true, "vibe": true}

type mcpGap int

const (
	mcpUsable mcpGap = iota
	mcpNoCommandOrURL
	mcpURLWithoutType
)

// RunnableMCPs returns the MCP servers target can start or connect to,
// and records one note naming the ones left out. A spec with neither a
// command nor a url used to reach some tools as an empty entry, such as
// a bare `[mcp_servers.<name>]` table for Codex, and others not at all.
// A spec with a url and no `type` is a stdio server with no command for
// most targets, so it is left out with a note that names the missing type.
func RunnableMCPs(n *Notes, target string, mcps []spec.Entry) []spec.Entry {
	var out []spec.Entry
	var left, noType []string
	for i, e := range mcps {
		gap := mcpGapOf(target, e)
		if gap == mcpUsable {
			if out != nil {
				out = append(out, e)
			}
			continue
		}
		if out == nil {
			out = append(make([]spec.Entry, 0, len(mcps)), mcps[:i]...)
		}
		if gap == mcpURLWithoutType {
			noType = append(noType, strconv.Quote(e.Name))
		} else {
			left = append(left, strconv.Quote(e.Name))
		}
		n.EntryOmitted(target, spec.KindMCP, e.Name)
	}
	if len(left) == 0 && len(noType) == 0 {
		return mcps
	}
	if len(left) > 0 {
		n.FieldNoOp(target, spec.KindMCP, "command", len(left),
			"an MCP server needs a command or a url as text, with the arguments under args, so sync leaves out "+strings.Join(left, ", "))
	}
	if len(noType) > 0 {
		n.FieldNoOp(target, spec.KindMCP, "type", len(noType),
			"an MCP server with a url needs `type: http`, `sse` or `ws`, since type defaults to stdio and a stdio server needs a command, so sync leaves out "+strings.Join(noType, ", "))
	}
	return out
}

// mcpGapOf reports what a server spec lacks to be reached: no command and
// no url, or a url with no `type`. A spec with an `x-<target>` block is left to
// its adapter, which may read a native field from it. Pi takes control-only
// entries and reports the rest itself.
func mcpGapOf(target string, e spec.Entry) mcpGap {
	if target == "pi" || e.Name == "" {
		return mcpUsable
	}
	// A spec may exist only to switch a server off, or to be named by an
	// agent. Adapters read those by name, so they stay.
	if HookBoolMeta(e.Meta, "disabled") || e.AgentOnly() {
		return mcpUsable
	}
	if native, _ := e.Meta[XPrefix+target].(map[string]any); len(native) > 0 {
		return mcpUsable
	}
	switch command := e.Meta["command"].(type) {
	case string:
		if strings.TrimSpace(command) != "" {
			return mcpUsable
		}
	case []any:
		if len(command) > 0 && MCPCommandListFor(target) {
			return mcpUsable
		}
	}
	has := func(key string) bool {
		url, _ := e.Meta[key].(string)
		return strings.TrimSpace(url) != ""
	}
	if has("httpUrl") || has("serverUrl") {
		return mcpUsable
	}
	if has("url") {
		if !untypedURLReaders[target] && untyped(e.Meta) {
			return mcpURLWithoutType
		}
		return mcpUsable
	}
	return mcpNoCommandOrURL
}

func untyped(meta map[string]any) bool {
	kind, set := meta["type"]
	if !set || kind == nil {
		return true
	}
	text, isText := kind.(string)
	return isText && strings.TrimSpace(text) == ""
}
