package gemini

import (
	"fmt"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/chemaclass/agnostic-ai/internal/adapters/internal/emit"
	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/spec"
)

// resolvedAgentKeys names the fields agentMarkdown reads off the
// resolved meta, excluded from the x-gemini passthrough merge only so
// no key emits twice. Excluding them is not a ban on overriding them:
// ResolveMeta has already flattened `x-gemini.model` and friends onto
// the values read below. `tools` is deliberately absent from this list,
// since it is read from the raw meta instead and reaches the
// frontmatter through the merge when set there (see portableAgentTools).
// `mcpServers` is listed so the name Gemini's docs show never reaches
// the file: agentMCPServers writes it as `mcp_servers` instead.
var resolvedAgentKeys = []string{"name", "description", "kind", "model", "temperature", "max_turns", "maxTurns", "timeout_mins", "mcp_servers", "mcpServers"}

// agentNamePattern is the loader's slug rule, and Gemini skips a file
// named with a leading `_`:
// https://github.com/google-gemini/gemini-cli/blob/main/packages/core/src/agents/agentLoader.ts
var agentNamePattern = regexp.MustCompile(`^[a-z0-9_-]+$`)

// AgentNameLoads reports whether Gemini CLI loads an agent with this name.
func AgentNameLoads(name string) bool {
	return agentNamePattern.MatchString(name) && !strings.HasPrefix(name, "_")
}

// RefuseSpecs reports agent restrictions that Gemini would otherwise drop.
func (Adapter) RefuseSpecs(b spec.Bundle, _ *config.Config) error {
	return validateAgentTools(b.Agents)
}

func validateAgentTools(agents []spec.Entry) error {
	for _, agent := range agents {
		tools, restricted := portableAgentTools(agent)
		if !restricted {
			continue
		}
		if len(tools) == 0 {
			return &emit.Refusal{Path: agent.Path, Err: fmt.Errorf("agent %q: tools contains no tool names; list the intended tools or set x-gemini.tools", agent.Name)}
		}
		if mapped, _ := translateTools(tools); len(mapped) == 0 {
			return &emit.Refusal{Path: agent.Path, Err: fmt.Errorf("agent %q: none of the tools %q map to Gemini; set x-gemini.tools to the intended Gemini tool names", agent.Name, tools)}
		}
	}
	return nil
}

// EmitAgents writes one native subagent per agent at
// `<dir>/<name>.md`: "Custom agents are defined as Markdown files
// (`.md`) with YAML frontmatter ... Project-level: `.gemini/agents/*.md`"
// (geminicli.com/docs/core/subagents). The body is the agent's system
// prompt.
//
// When only some tools translate, keep those tools and report the omission.
func (Adapter) EmitAgents(sess *emit.Session, agents []spec.Entry, dir string, dryRun bool) error {
	if err := validateAgentTools(agents); err != nil {
		return err
	}
	var unmappedTools []spec.Entry
	var renamedMCP []spec.Entry
	var unloadable []spec.Entry
	for _, a := range agents {
		if !AgentNameLoads(a.Name) {
			unloadable = append(unloadable, a)
		}
		path := filepath.Join(dir, a.Name+".md")
		md, hasUnmapped, renamed := agentMarkdown(a, sess.NotesForPath(path))
		if hasUnmapped {
			unmappedTools = append(unmappedTools, a)
		}
		if renamed {
			renamedMCP = append(renamedMCP, a)
		}
		if err := sess.WriteEntryFile(path, emit.WithHeader(md, emit.FormatMarkdown), dryRun, a); err != nil {
			return err
		}
	}
	sess.ReportEntryNotes(unmappedTools, func(agents []spec.Entry) {
		sess.Notes().NoteAgentToolsNoOp(target, agents, "value(s) outside agnostic-ai's Read/Write/Edit/Bash/Grep/Glob/WebFetch/WebSearch set have no confirmed Gemini tool name; set x-gemini.tools directly for those, or drop the field to inherit every tool from the parent session")
	})
	sess.ReportEntryNotes(renamedMCP, func(agents []spec.Entry) {
		if len(agents) > 0 {
			sess.Notes().Project(fmt.Sprintf("gemini: x-gemini.mcpServers on %d agent spec(s) is written as mcp_servers, the only per-agent MCP key Gemini's agent loader accepts; rename it in the spec", len(agents)))
		}
	})
	sess.ReportEntryNotes(unloadable, func(agents []spec.Entry) {
		if len(agents) == 0 {
			return
		}
		names := make([]string, len(agents))
		for i, a := range agents {
			names[i] = a.Name
		}
		sess.Notes().Project(fmt.Sprintf("gemini: %d agent(s) will not load in Gemini CLI, which accepts only lowercase letters, numbers, hyphens and underscores in an agent name and skips a name that starts with `_`: %s; rename them", len(agents), strings.Join(names, ", ")))
	})
	return nil
}

// agentMarkdown renders one `.gemini/agents/<name>.md` file. `name` and
// `description` are the two required frontmatter fields, so both always
// emit (`description` falls back to the spec name). `kind`, `model`,
// `temperature`, `max_turns`, and `timeout_mins` pass through verbatim
// when declared, the portable `maxTurns` written as `max_turns` when
// the spec sets no `max_turns`, and `tools` translates onto Gemini's own vocabulary
// (see toolCapabilities). `mcp_servers` (inline per-agent MCP servers)
// passes through too; see agentMCPServers. Arbitrary `x-gemini` keys
// merge on top.
//
// `tools` is read from the raw meta rather than the resolved map for
// the same reason kiro's agent renderer does: ResolveMeta would already
// have flattened an `x-gemini.tools` override onto it, and running that
// value back through the Claude-style table would misread Gemini's own
// vocabulary as unmapped. portableAgentTools guards that case explicitly,
// so an explicit override always wins outright instead of merging
// alongside a translated value.
func agentMarkdown(a spec.Entry, notes *emit.Notes) (body string, hasUnmappedTools, renamedMCP bool) {
	resolved := emit.ResolveMeta(a.Meta, target)
	desc, _ := resolved["description"].(string)
	if desc == "" {
		desc = a.Name
	}
	meta := map[string]any{"name": a.Name, "description": desc}
	keys := []string{"name", "description"}
	for _, k := range []string{"kind", "model"} {
		if v, _ := resolved[k].(string); v != "" {
			meta[k] = v
			keys = append(keys, k)
		}
	}
	tools, _ := portableAgentTools(a)
	mapped, hasUnmappedTools := translateTools(tools)
	if len(mapped) > 0 {
		meta["tools"] = mapped
		keys = append(keys, "tools")
	}
	if v, ok := resolved["temperature"]; ok && isNumber(v) {
		meta["temperature"] = v
		keys = append(keys, "temperature")
	}
	delete(resolved, "max_turns")
	if turns, ok := (emit.AgentLimit{Portable: emit.AgentMaxTurns, Native: "max_turns", TopLevelNative: true}).ValueInto(notes, a, target); ok {
		resolved["max_turns"] = turns
	}
	for _, k := range []string{"max_turns", "timeout_mins"} {
		if v, ok := emit.IntField(resolved, k); ok {
			meta[k] = v
			keys = append(keys, k)
		}
	}
	servers, renamedMCP := agentMCPServers(a.Meta, resolved)
	if servers != nil {
		meta["mcp_servers"] = servers
		keys = append(keys, "mcp_servers")
	}
	emit.MergeCustomTargetMeta(meta, &keys, a.Meta, target, resolvedAgentKeys...)
	front := emit.FrontmatterOrdered(meta, keys)
	trimmed := strings.TrimSpace(a.Body)
	if trimmed == "" {
		return front + "\n", hasUnmappedTools, renamedMCP
	}
	return front + "\n" + trimmed + "\n", hasUnmappedTools, renamedMCP
}

// agentMCPServers returns the agent's inline MCP servers. Gemini's
// agent loader validates frontmatter with a strict schema whose key is
// `mcp_servers` (packages/core/src/agents/agentLoader.ts), so any other
// key makes it reject the whole agent. Its subagents docs still show
// `mcpServers`, so an `x-gemini.mcpServers` written from them is
// renamed and reported through renamed. A top-level `mcpServers` is
// left alone: it is Claude's per-agent field, with a different shape.
func agentMCPServers(meta, resolved map[string]any) (servers any, renamed bool) {
	x, _ := emit.CustomTargetMeta(meta, target)
	if _, ok := x["mcp_servers"]; !ok {
		if v, ok := x["mcpServers"]; ok {
			return v, true
		}
	}
	return resolved["mcp_servers"], false
}

// translateTools maps a spec's generic Claude-style tools list onto
// Gemini's own tool names, deduplicated in first-seen order. A name with
// no table entry is left out and reported through hasUnmapped rather
// than written verbatim, since an unknown name in this list restricts
// the subagent to a tool that does not exist.
func translateTools(names []string) (mapped []string, hasUnmapped bool) {
	return emit.TranslateCapabilityTools(toolCapabilities, names)
}

// portableAgentTools keeps a malformed restriction distinct from an absent one.
func portableAgentTools(a spec.Entry) (names []string, restricted bool) {
	if emit.TargetMetaSets(a.Meta, target, "tools") {
		return nil, false
	}
	raw := a.Meta["tools"]
	names = emit.ToolNames(raw)
	switch value := raw.(type) {
	case nil:
		return nil, false
	case []any:
		return names, len(value) != 0
	case string:
		// ToolNames leaves bare wildcards and blank text unrestricted.
		// A comma-separated list with no names is still a declaration.
		return names, len(names) != 0 || strings.Contains(value, ",")
	default:
		return nil, true
	}
}

// isNumber reports whether v is a YAML-decoded number. `temperature` is
// the one fractional field in Gemini's agent schema (0.0 to 2.0), so it
// cannot route through IntField like max_turns and timeout_mins.
func isNumber(v any) bool {
	switch v.(type) {
	case int, int64, float64:
		return true
	}
	return false
}
