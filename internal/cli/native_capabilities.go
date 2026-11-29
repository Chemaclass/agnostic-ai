package cli

import (
	"maps"
	"slices"

	"github.com/chemaclass/agnostic-ai/internal/adapters"
	"github.com/chemaclass/agnostic-ai/internal/adapters/augment"
	"github.com/chemaclass/agnostic-ai/internal/adapters/codebuddy"
	"github.com/chemaclass/agnostic-ai/internal/adapters/codex"
	"github.com/chemaclass/agnostic-ai/internal/adapters/crush"
	"github.com/chemaclass/agnostic-ai/internal/adapters/grok"
	"github.com/chemaclass/agnostic-ai/internal/adapters/kilo"
	"github.com/chemaclass/agnostic-ai/internal/adapters/kimi"
	"github.com/chemaclass/agnostic-ai/internal/adapters/opencode"
	"github.com/chemaclass/agnostic-ai/internal/adapters/qwen"
	"github.com/chemaclass/agnostic-ai/internal/adapters/vibe"
	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/spec"
)

// hookEventsByTarget enumerates the hook events each target's
// underlying CLI consumes. Specs whose `event:` falls outside the
// union of every configured target's set are reported by `validate`.
//
// Sources of truth (kept out of source comments because they rot):
// the per-adapter docs under `docs/site/content/docs/targets/`. When a
// target adds a new event, append it here so validation stays useful.
var hookEventsByTarget = map[string]map[string]struct{}{
	"codebuddy": setOf(codebuddy.HookEvents()...),
	"qwen":      setOf(qwen.HookEvents()...),
	"claude": setOf(
		"Setup",
		"PreToolUse", "PostToolUse", "PostToolUseFailure", "PostToolBatch",
		"PermissionRequest", "PermissionDenied",
		"UserPromptSubmit", "UserPromptExpansion", "InstructionsLoaded",
		// Claude Code 2.1.332: "Runs before an injected command, a shell
		// command that runs while a skill or a command ... loads".
		"PreSkillShellCommand",
		"Elicitation", "ElicitationResult", "MessageDisplay",
		"SessionStart", "SessionEnd", "Stop", "StopFailure",
		"SubagentStart", "SubagentStop",
		"TaskCreated", "TaskCompleted", "TeammateIdle",
		"PreCompact", "PostCompact",
		"ConfigChange", "CwdChanged", "DirectoryAdded", "FileChanged",
		"WorktreeCreate", "WorktreeRemove",
		"Notification",
		"PreModelSwitch", "PostModelSwitch",
	),
	"codex": setOf(codex.HookEvents()...),
	"kimi":  setOf(kimi.HookEvents()...),
	"vibe":  setOf(vibe.HookEvents()...),
	"gemini": setOf(
		"BeforeTool", "AfterTool",
		"BeforeAgent", "AfterAgent",
		"Notification",
		"SessionStart", "SessionEnd",
		"PreCompress",
		"BeforeModel", "AfterModel",
		"BeforeToolSelection",
	),
	"cursor": setOf(
		"beforeShellExecution", "afterShellExecution",
		"beforeMCPExecution", "afterMCPExecution",
		"beforeReadFile", "afterFileEdit",
		"beforeSubmitPrompt",
		"preToolUse", "postToolUse", "postToolUseFailure",
		"sessionStart", "sessionEnd",
		"subagentStart", "subagentStop",
		"preCompact", "stop",
		"afterAgentResponse", "afterAgentThought",
		"beforeTabFileRead", "afterTabFileEdit",
		"workspaceOpen",
	),
	"zed": setOf(
		"WorktreeCreate",
	),
	// The eleven triggers in Kiro CLI 3.0's own table
	// (kiro.dev/docs/cli/v3/hooks/), plus `SessionEnd`, which CLI 2.25
	// added for V3 sessions (kiro.dev/docs/hooks/types/). `AgentSpawn`
	// stays out: V3 accepts it only as a compatibility alias of
	// `SessionStart` (hookEventAliases). `Manual` is documented and was
	// missing. `PreCompact` and `PostCompact` need Kiro CLI 3.1.0.
	// `PermissionRequest` needs CLI 3.4.0 and a V3 session.
	"kiro": setOf(
		"SessionStart", "SessionEnd", "Stop",
		"PreCompact", "PostCompact",
		"PreToolUse", "PostToolUse",
		"PreTaskExec", "PostTaskExec",
		"UserPromptSubmit", "PermissionRequest",
		// Kiro CLI 3.6.0, V3 sessions: "`SubagentStop` runs when a
		// subagent dispatched with `invoke_sub_agent` finishes a turn".
		"SubagentStop",
		"PostFileCreate", "PostFileSave", "PostFileDelete",
		"Manual",
	),
	// The six in the vendor's own Hook Types table. OpenHands names
	// them in snake_case natively and documents these PascalCase keys as
	// equally supported, for sharing hook scripts with Claude Code, so
	// the set is spelled the way this repo emits it
	// (docs.openhands.dev/openhands/usage/customization/hooks).
	"openhands": setOf(
		"PreToolUse", "PostToolUse",
		"UserPromptSubmit", "Stop",
		"SessionStart", "SessionEnd",
	),
	// The eight events docs.devin.ai/cli/extensibility/hooks/overview's
	// own Hook Events table lists for Devin CLI's `.devin/hooks.v1.json`,
	// plus PreCompact and PostCompact (manual|auto matchers), which only
	// the v3000.11.92 changelog documents so far
	// (docs.devin.ai/cli/changelog/stable.md, #2237).
	"windsurf": setOf(
		"PreToolUse", "PostToolUse",
		"PermissionRequest", "UserPromptSubmit",
		"Stop", "PostCompaction",
		"PreCompact", "PostCompact",
		"SessionStart", "SessionEnd",
	),
	// The six under Hook Event Names on
	// antigravity.google/docs/hooks?tab=ide. PreToolUse and PostToolUse
	// take a matcher; the other four take a handler list directly and
	// ignore it (#629, #2124).
	"antigravity": setOf(
		"PreToolUse", "PostToolUse",
		"SessionStart", "PreInvocation", "PostInvocation",
		"Stop",
	),
	// The 27 events in docs.qoder.com/cli/hooks-reference's own Event
	// Types table (re-counted 2026-09-12, up from 6 at an earlier
	// audit). PascalCase, and a strict superset match against Claude
	// Code's own vocabulary above (#629). The grouped Event Reference
	// table on the older `/cli/hooks` page still shows only the first
	// 23, which is why the last four read as unknown until #744; count
	// rows on the reference page, 29 as of 2026-11.
	"qoder": setOf(
		"SessionStart", "SessionEnd",
		"UserPromptSubmit",
		"PreToolUse", "PostToolUse", "PostToolUseFailure",
		"PermissionRequest", "PermissionDenied",
		"Stop", "StopFailure",
		"SubagentStart", "SubagentStop",
		"PreCompact", "PostCompact",
		"Notification",
		"InstructionsLoaded", "ConfigChange",
		"CwdChanged", "FileChanged",
		"WorktreeCreate", "WorktreeRemove",
		"Elicitation", "ElicitationResult",
		"TaskCreated", "TaskCompleted", "TeammateIdle", "Setup",
		// Rows 28 and 29 of the reference table: "Before an explicit
		// session model change" and after it.
		"PreModelSwitch", "PostModelSwitch",
	),
	// The seven events docs.augmentcode.com/cli/hooks lists for Auggie
	// 1.x: the five 0.x documents plus PromptSubmit and Notification
	// (#3308).
	"augment": setOf(augment.HookEvents()...),
	// The six events docs.trae.ai/ide/automate-actions-with-hooks' own
	// "Hook events" table lists for TraeCode's `.trae/hooks.json`
	// (target-audit 2026-09-11, #729).
	"trae": setOf(
		"SessionStart", "UserPromptSubmit",
		"PreToolUse", "PostToolUse",
		"Stop", "Notification",
	),
	"crush": setOf(crush.HookEvents()...),
	"grok":  setOf(grok.HookEvents()...),
	// The nine events docs.factory.com/harness/hooks' own Event
	// reference table lists for Droid CLI's `.factory/hooks.json`
	// (verified 2026-09-11; #629).
	"factory": setOf(
		"PreToolUse", "PostToolUse",
		"UserPromptSubmit", "Notification",
		"Stop", "SubagentStop",
		"PreCompact", "SessionStart", "SessionEnd",
	),
	// docs.github.com/en/copilot/reference/hooks-reference's own "Hook
	// events" table lists 14 events today (verified 2026-09-10, up from
	// 13 recorded when #629 was filed). Each is a literal, independently
	// valid JSON key in both the PascalCase "VS Code compatible" form
	// this repo's other hook emitters already share (Claude Code,
	// Codex, OpenHands, Windsurf, Qoder) and Copilot's own camelCase
	// form; this adapter passes `event:` through verbatim (#629), so
	// both spellings are listed. Two of the 14 rows have no PascalCase
	// pairing documented on that page, `userPromptTransformed` and
	// `subagentStart`, so only their camelCase spellings are valid.
	// `SubagentStart` was listed here until #888: the adapter already
	// knew better (see copilot/hooks.go), but this table is a second,
	// separate list and only the other one carried the caveat, so
	// `validate` vouched for a key Copilot parses and never fires.
	"copilot": setOf(
		"SessionStart", "sessionStart",
		"SessionEnd", "sessionEnd",
		"UserPromptSubmit", "userPromptSubmitted",
		"userPromptTransformed",
		"PreToolUse", "preToolUse",
		"PostToolUse", "postToolUse",
		"PostToolUseFailure", "postToolUseFailure",
		"Stop", "agentStop",
		"subagentStart",
		"SubagentStop", "subagentStop",
		"ErrorOccurred", "errorOccurred",
		"PreCompact", "preCompact",
		"Notification", "notification",
		"PermissionRequest", "permissionRequest",
	),
	"goose": setOf(
		"SessionStart", "SessionEnd", "Stop", "UserPromptSubmit",
		"PreToolUse", "PreToolUseResult", "PostToolUse", "PostToolUseFailure",
		"BeforeReadFile", "AfterFileEdit", "BeforeShellExecution", "AfterShellExecution",
	),
	// OpenCode and Kilo share one plugin hook renderer, which owns their
	// event lists: tool hooks, bus events, and the shell events sync notes.
	"opencode": setOf(opencode.HookEvents()...),
	// cline discovers a hook by file name, so the event vocabulary is
	// the HookConfigFileName enum and nothing else.
	"cline": setOf(
		"TaskStart", "TaskResume", "TaskCancel", "TaskComplete", "TaskError",
		"PreToolUse", "PostToolUse",
		"UserPromptSubmit",
		"PreCompact",
		"SessionShutdown",
	),
	"kilo": setOf(kilo.HookEvents()...),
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

// targetsSupportingKind lists the targets whose adapter actually
// emits non-empty output for the given kind. Used by the orphan-kind
// validator: if a project has hook specs but no enabled target maps
// to a hook surface, the specs are dead weight.
var targetsSupportingKind = kindSupport{
	spec.KindAgent:       setOf("codebuddy", "kimi", "grok", "qwen", "vibe", "claude", "codex", "gemini", "cursor", "copilot", "aider", "cline", "windsurf", "continue", "amp", "zed", "warp", "opencode", "antigravity", "junie", "kiro", "trae", "augment", "factory", "kilo", "qoder", "goose", "openhands"),
	spec.KindSkill:       setOf("codebuddy", "kimi", "grok", "qwen", "pi", "vibe", "claude", "codex", "gemini", "cursor", "copilot", "aider", "cline", "windsurf", "continue", "amp", "zed", "warp", "opencode", "antigravity", "junie", "kiro", "crush", "trae", "augment", "openhands", "kilo", "qoder", "factory", "goose"),
	spec.KindRule:        setOf("codebuddy", "kimi", "grok", "qwen", "pi", "vibe", "claude", "codex", "gemini", "cursor", "copilot", "aider", "cline", "windsurf", "continue", "amp", "zed", "warp", "opencode", "antigravity", "junie", "kiro", "crush", "trae", "jules", "goose", "augment", "qoder", "openhands", "factory", "kilo"),
	spec.KindHook:        setOf("codebuddy", "kimi", "grok", "qwen", "vibe", "claude", "codex", "gemini", "cursor", "zed", "kiro", "openhands", "windsurf", "qoder", "augment", "crush", "copilot", "factory", "trae", "antigravity", "goose", "opencode", "cline", "kilo"),
	spec.KindMCP:         setOf("codebuddy", "kimi", "grok", "qwen", "pi", "vibe", "claude", "codex", "gemini", "cursor", "copilot", "continue", "amp", "zed", "warp", "opencode", "antigravity", "junie", "kiro", "crush", "kilo", "factory", "qoder", "openhands", "trae", "windsurf", "augment", "ellipsis"),
	spec.KindCommand:     setOf("codebuddy", "grok", "qwen", "pi", "claude", "codex", "gemini", "opencode", "cursor", "trae", "junie", "kiro", "kilo", "qoder", "augment", "factory"),
	spec.KindSettings:    setOf("codebuddy", "kimi", "grok", "qwen", "pi", "vibe", "claude", "codex", "gemini", "copilot", "opencode", "junie", "qoder", "kilo", "windsurf", "augment", "factory", "amp", "cursor", "kiro", "ellipsis"),
	spec.KindReview:      setOf("cursor", "codex", "ellipsis"),
	spec.KindEnvironment: setOf("cursor", "openhands", "amp", "claude", "codex", "ellipsis", "copilot"),
	spec.KindIgnore:      setOf("qwen", "cursor", "gemini", "aider", "windsurf", "kiro", "trae", "junie", "crush", "kilo", "augment"),
}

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
