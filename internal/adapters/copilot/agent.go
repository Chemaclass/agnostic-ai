package copilot

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/chemaclass/agnostic-ai/internal/adapters/internal/emit"
	"github.com/chemaclass/agnostic-ai/internal/spec"
)

// EmitAgents writes one native Copilot custom-agent profile per agent
// spec at `<agentsDir>/<name>.agent.md`. Copilot (cloud agent and VS
// Code) discovers agent profiles under `.github/agents/`; the
// frontmatter carries `name`, `description` (required), and the
// optional `tools` and `model` keys, with the prompt as the body.
// Arbitrary `x-copilot` keys (target, user-invocable, mcp-servers, ...)
// pass through, including CLI-only `reasoningEffort`. Portable agent
// `effort` is not mapped to that field. Project sync raises a coverage
// note; a user-tier session writes supported levels through
// AgentEffortLevels and notes only the rest.
func (Adapter) EmitAgents(sess *emit.Session, agents []spec.Entry, dir string, dryRun bool) error {
	var droppedEffort []spec.Entry
	for _, a := range agents {
		body, dropped := agentMarkdown(a)
		if dropped && (!sess.UserTier() || !supportedEffort(a)) {
			droppedEffort = append(droppedEffort, a)
		}
		path := agentPath(dir, a.Name)
		sess.RecordEntryDestination(path, a)
		if err := sess.WriteFile(path, emit.WithHeader(body, emit.FormatMarkdown), dryRun); err != nil {
			return err
		}
	}
	sess.ReportEntryNotes(droppedEffort, func(agents []spec.Entry) {
		emit.NoteFieldNoOp(target, spec.KindAgent, "effort", len(agents), "portable agent effort is not mapped to a profile field; for Copilot CLI use x-copilot.reasoningEffort, or set a per-agent effortLevel of low, medium, high, or xhigh under subagents.agents in ~/.copilot/settings.json")
	})
	return nil
}

// agentPath is `<dir>/<name>.agent.md`, unless the agent already lives at
// `<dir>/<name>.md`: VS Code reads "any .md files in the .github/agents
// folder" (code.visualstudio.com/docs/copilot/customization/custom-agents),
// so writing the .agent.md form next to it would load the agent twice.
func agentPath(dir, name string) string {
	plain := filepath.Join(dir, name+".md")
	suffixed := filepath.Join(dir, name+agentFileSuffix)
	if _, err := os.Stat(suffixed); err != nil {
		if _, err := os.Stat(plain); err == nil {
			return plain
		}
	}
	return suffixed
}

// effortLevels are the values written to a per-agent effortLevel. The
// vendor documents that key as a plain string without a value list, so
// it keeps the four values it has always carried.
var effortLevels = []string{"low", "medium", "high", "xhigh"}

// settingsEffortLevels are the values the settings reference lists for
// the top-level effortLevel; which ones work depends on the model.
var settingsEffortLevels = []string{"none", "minimal", "low", "medium", "high", "xhigh", "max"}

// SettingsEffortLevels returns the values the repository effortLevel accepts.
func (Adapter) SettingsEffortLevels() []string { return settingsEffortLevels }

// AgentEffortLevels maps each agent name to the portable effort that
// belongs in `subagents.agents.<name>.effortLevel`, skipping agents with
// an explicit x-copilot.effort and values Copilot does not accept.
func (Adapter) AgentEffortLevels(agents []spec.Entry) map[string]string {
	levels := map[string]string{}
	for _, a := range agents {
		if supportedEffort(a) {
			levels[a.Name], _ = droppedEffort(a)
		}
	}
	return levels
}

func supportedEffort(e spec.Entry) bool {
	level, dropped := droppedEffort(e)
	return dropped && slices.Contains(effortLevels, level)
}

// droppedEffort returns the portable effort a profile cannot carry. An
// explicit x-copilot.effort passes through like any other x-copilot key,
// so it is written, not dropped.
func droppedEffort(e spec.Entry) (string, bool) {
	custom, _ := e.Meta[emit.XPrefix+target].(map[string]any)
	if _, explicit := custom["effort"]; explicit {
		return "", false
	}
	effort := emit.ResolveMeta(e.Meta, target)["effort"]
	if effort == nil || effort == "" {
		return "", false
	}
	return fmt.Sprint(effort), true
}

// agentMarkdown renders one profile and reports whether a portable
// `effort` was dropped.
func agentMarkdown(e spec.Entry) (string, bool) {
	resolved := emit.ResolveMeta(e.Meta, target)
	_, dropped := droppedEffort(e)
	desc, _ := resolved["description"].(string)
	if desc == "" {
		desc = e.Name
	}
	// `name` is the display name VS Code shows, and x-copilot.name sets
	// one apart from the identifier the file is named after.
	name, _ := resolved["name"].(string)
	if name == "" {
		name = e.Name
	}
	meta := map[string]any{
		"name":        name,
		"description": desc,
	}
	keys := []string{"name", "description"}
	// An empty list disables every tool; a missing key enables them all.
	if tools, ok := profileTools(resolved["tools"]); ok {
		meta["tools"] = tools
		keys = append(keys, "tools")
	}
	if model, _ := resolved["model"].(string); model != "" {
		meta["model"] = model
		keys = append(keys, "model")
	}
	emit.MergeCustomTargetMeta(meta, &keys, e.Meta, target, "name", "description", "tools", "model")
	front := emit.FrontmatterOrdered(meta, keys)
	body := strings.TrimSpace(e.Body)
	if body == "" {
		return front + "\n", dropped
	}
	return front + "\n" + body + "\n", dropped
}

// profileTools reads a `tools` value written as a list or, as Copilot
// documents, one comma-separated string. ok is false when nothing is
// set, so the key stays out and every tool stays enabled.
func profileTools(v any) (tools []string, ok bool) {
	if text, isText := v.(string); isText {
		for _, name := range spec.SplitToolList(text) {
			if name != "" {
				tools = append(tools, name)
			}
		}
		return tools, len(tools) > 0
	}
	list, isList := v.([]any)
	tools = emit.StringSlice(v)
	return tools, len(tools) > 0 || (isList && len(list) == 0)
}
