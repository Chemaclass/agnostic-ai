package cli

import (
	"maps"
	"slices"

	"github.com/chemaclass/agnostic-ai/internal/adapters"
	"github.com/chemaclass/agnostic-ai/internal/adapters/crush"
	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/spec"
)

var hookEventsByTarget = registeredHookEventSets()

func registeredHookEventSets() map[string]map[string]struct{} {
	out := map[string]map[string]struct{}{}
	for _, target := range adapters.Names() {
		adapter, _ := adapters.Get(target)
		if source, ok := adapter.(interface{ HookEvents() []string }); ok {
			out[target] = setOf(source.HookEvents()...)
		}
	}
	return out
}

// matcherAcceptingEvents lists the hook events whose native CLI consumes a
// matcher field. Events outside this set ignore matchers entirely; setting
// one is a no-op the user likely did not intend.
//
// One union keyed by event name, with no target dimension: an event one
// target filters on silences the warning for every target spelling it the
// same way. That direction is deliberate. A missed warning costs nothing,
// while a wrong one tells the user to delete config that works.
var matcherAcceptingEvents = setOf(
	"PreToolUse", "PostToolUse", // claude, codex
	// claude: tool-name matcher on permission and failure events,
	// subagent-name matcher on Subagent*, trigger matcher on
	// PreCompact (manual|auto) and SessionStart (startup|resume|clear).
	"PermissionRequest", "PostToolUseFailure",
	// crush: PermissionResult carries a tool-name matcher (hooks README
	// v0.101.0).
	"PermissionResult",
	"SubagentStart", "SubagentStop",
	"PreCompact", "PostCompact", "SessionStart",
	// SessionEnd: claude filters on why the session ended (clear, resume,
	// logout, prompt_input_exit, other); codex on the end reason (other).
	"SessionEnd",
	"FileChanged",             // claude, qwen: literal filenames to watch, separated by |
	"BeforeTool", "AfterTool", // gemini
	// cursor: tool/shell/MCP/file events filter on a regex matcher.
	"beforeShellExecution", "afterShellExecution",
	"beforeMCPExecution", "afterMCPExecution",
	"beforeReadFile", "afterFileEdit",
	"preToolUse", "postToolUse", "postToolUseFailure",
	// The rest of cursor.com/docs/hooks' own "Available matchers by
	// hook" table, verified 2026-09-11 (#734): subagentStop filters by
	// subagent type, and the last four match one fixed value each
	// (UserPromptSubmit, Stop, AgentResponse, AgentThought).
	// subagentStart is already listed above, added for copilot.
	"subagentStop", "beforeSubmitPrompt",
	"stop", "afterAgentResponse", "afterAgentThought",
	// The same table's two Tab hooks, verified 2026-09-18 (#860):
	// beforeTabFileRead matches TabRead, afterTabFileEdit matches
	// TabWrite.
	"beforeTabFileRead", "afterTabFileEdit",
	// kiro: file events take a regex against the file path (kiro.dev/docs/hooks.md).
	"PostFileCreate", "PostFileSave", "PostFileDelete",
	// copilot: matcher-accepting events per
	// docs.github.com/en/copilot/reference/hooks-reference's own
	// matcher-filtering table (notification, permissionRequest,
	// postToolUse, preCompact, preToolUse, subagentStart), added in
	// both the PascalCase and camelCase spellings this adapter's
	// verbatim pass-through accepts (#629).
	"Notification", "notification",
	"permissionRequest", "preCompact", "subagentStart",
	// goose: prompt, tool, file, and shell events expose a regex matcher
	// target. SessionStart, SessionEnd, and Stop do not.
	"UserPromptSubmit", "PreToolUseResult",
	"BeforeReadFile", "AfterFileEdit",
	"BeforeShellExecution", "AfterShellExecution",
	// opencode: the two tool hooks receive `input.tool`, which the
	// generated plugin tests against the matcher. The event-bus hook
	// payload carries no tool name, so nothing else here matches.
	"tool.execute.before", "tool.execute.after",
	// Vibe matches tools, agents, notifications, session sources, and end reasons.
	"pre_tool", "post_tool", "pre_agent", "post_agent",
	"session_start", "session_end",
)

var targetsSupportingKind = func() kindSupport {
	byKind := make(kindSupport)
	for _, target := range adapters.CapabilityMatrix() {
		for _, kind := range target.Supports {
			if byKind[kind] == nil {
				byKind[kind] = make(map[string]struct{})
			}
			byKind[kind][target.Name] = struct{}{}
		}
	}
	return byKind
}()

// kindSupport maps each spec kind to the targets that write it.
type kindSupport map[spec.Kind]map[string]struct{}

func setOf(items ...string) map[string]struct{} {
	out := make(map[string]struct{}, len(items))
	for _, s := range items {
		out[s] = struct{}{}
	}
	return out
}

// hookEventAliases maps, per target, an event name the tool still
// accepts for compatibility to its canonical name. validate flags the
// alias and names the canonical event, so specs stay on it (#1580).
var hookEventAliases = map[string]map[string]string{
	// kiro.dev/docs/hooks/types/: "CLI V3 uses `SessionStart` as the
	// canonical trigger but accepts `AgentSpawn` and `agentSpawn` for
	// compatibility."
	"kiro": {"AgentSpawn": "SessionStart", "agentSpawn": "SessionStart", "permissionRequest": "PermissionRequest"},
}

// commandSkillKind keys the targets in a kindSupport that get commands
// as skills, which read a command body the way they read a skill's.
const commandSkillKind spec.Kind = "command-as-skill"

// projectKindSupport is targetsSupportingKind plus the targets cfg has
// write agents or commands as skills, which then consume those specs.
func projectKindSupport(cfg *config.Config) kindSupport {
	out, cloned := targetsSupportingKind, false
	for _, kind := range []spec.Kind{spec.KindAgent, spec.KindCommand} {
		var extra []string
		for _, t := range cfg.Targets {
			if writtenAsSkill(cfg, t, kind) {
				extra = append(extra, t)
			}
		}
		if len(extra) == 0 {
			continue
		}
		if !cloned {
			out, cloned = maps.Clone(targetsSupportingKind), true
		}
		support := maps.Clone(out[kind])
		for _, t := range extra {
			support[t] = struct{}{}
		}
		out[kind] = support
		if kind == spec.KindCommand {
			out[commandSkillKind] = setOf(extra...)
		}
	}
	return out
}

// hookTargetsFor narrows targets to the hook-writing ones the hook
// emits to, or returns them all when it emits to none of them.
func hookTargetsFor(e spec.Entry, targets []string) []string {
	var out []string
	for _, target := range targets {
		if _, writes := hookEventsByTarget[target]; writes && e.EmitsTo(target) {
			out = append(out, target)
		}
	}
	if len(out) == 0 {
		return targets
	}
	return out
}

// overriddenHookEvent returns the first `x-<target>` event among
// targets that differs from event, so a message quotes the value that
// decided; event when no override sets one.
func overriddenHookEvent(e spec.Entry, targets []string, event string) string {
	for _, target := range targets {
		if resolved, _ := adapters.ResolveMeta(e.Meta, target)["event"].(string); resolved != "" && resolved != event {
			return resolved
		}
	}
	return event
}

// knownHookEventFor reports whether one of targets knows the event the
// hook writes there, after its `x-<target>` override, as sync reads it.
func knownHookEventFor(e spec.Entry, targets []string) bool {
	return slices.ContainsFunc(targets, func(target string) bool {
		event, _ := adapters.ResolveMeta(e.Meta, target)["event"].(string)
		return knownHookEvent([]string{target}, event)
	})
}

func knownHookEvent(targets []string, event string) bool {
	for _, target := range targets {
		if target == "crush" && crush.CanonicalHookEvent(event) != "" {
			return true
		}
		if _, ok := hookEventsByTarget[target][event]; ok {
			return true
		}
	}
	return false
}
