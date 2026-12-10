package trae

import (
	"cmp"
	"encoding/json"
	"slices"
	"strings"

	"github.com/chemaclass/agnostic-ai/internal/adapters/claudehooks"
	"github.com/chemaclass/agnostic-ai/internal/adapters/internal/emit"
	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/spec"
)

// defaultHooksFile is Trae's project hook file: "Project Hook |
// `$PROJECT_FOLDER/.trae/hooks.json` | Applies only to the current
// project or workspace" (docs.trae.ai/ide/hook-configuration-reference).
const defaultHooksFile = ".trae/hooks.json"

// traeToolNames is the `tool_name` vocabulary a PreToolUse or
// PostToolUse matcher is tested against, from the hook reference's own
// "Tools supported by PreToolUse and PostToolUse events" table. It is
// not Trae's subagent `tools` vocabulary (see the package doc): the two
// tables share Read, Write, Edit, Glob, Grep, WebFetch, WebSearch and
// Skill, but the terminal tool is `RunCommand` here and `Bash` there,
// and `TodoWrite` exists only on the subagent side. MCP tools are
// matched as `mcp__<serverName>__<toolName>`, which no literal entry
// can enumerate, so the prefix is checked separately in isTraeMatcher.
var traeToolNames = map[string]bool{
	"Read": true, "Write": true, "Edit": true,
	"Glob": true, "Grep": true, "LS": true,
	"RunCommand":      true,
	"WebSearch":       true,
	"WebFetch":        true,
	"AskUserQuestion": true,
	"Skill":           true,
}

// hookLifecycle is the event order docs.trae.ai/ide/automate-actions-with-hooks
// uses in its own "Hook events" table. Trae documents exactly these six;
// anything else passes through verbatim (see buildHooks) and follows in
// first-seen order.
var hookLifecycle = []string{
	"SessionStart", "UserPromptSubmit",
	"PreToolUse", "PostToolUse",
	"Stop", "Notification",
}

func (Adapter) HookEvents() []string { return slices.Clone(hookLifecycle) }

// toolNameMatcherEvents names the two events whose matcher is tested
// against a tool name. Trae reads a matcher on three events, "PreToolUse,
// PostToolUse, and Notification", but Notification matches a
// notification_type (`idle_prompt`, `permission_prompt`, ...) instead,
// so a tool-vocabulary check would misreport it.
var toolNameMatcherEvents = map[string]bool{
	"PreToolUse": true, "PostToolUse": true,
}

// group mirrors one hook group inside `hooks.<EventName>`: the shared
// `{matcher, hooks: [...]}` shape claude, codex, openhands, and qoder
// already emit, plus Trae's own `loop_limit` between the two fields.
//
// loop_limit caps how many times a Stop hook may block the agent from
// stopping ("When loop_count >= loop_limit, this hook group will be
// skipped"), and Trae reads it on the Stop event only. omitempty is
// exact rather than lossy here: the vendor treats an absent key and a
// value "less than or equal to 0" identically, both falling back to its
// default of 5.
type group struct {
	Matcher   string                     `json:"matcher"`
	LoopLimit int                        `json:"loop_limit,omitempty"`
	Hooks     []claudehooks.CommandEntry `json:"hooks"`
}

// hooksDoc is the `.trae/hooks.json` shape: an integer `version` pegged
// to 1 ("The default value is 1, and currently only 1 is supported")
// wrapping a `hooks` map keyed by event name, the same envelope copilot
// emits. Events are held in an ordered list so lifecycle order survives
// marshaling, since Go alphabetizes map keys.
type hooksDoc struct {
	order  []string
	events map[string][]group
}

// MarshalJSON renders `{"version":1,"hooks":{<event>: [...], ...}}` in
// order.
func (d *hooksDoc) MarshalJSON() ([]byte, error) {
	hooks, err := emit.MarshalOrderedObject(d.order, d.events, json.Marshal)
	if err != nil {
		return nil, err
	}
	return slices.Concat([]byte(`{"version":1,"hooks":`), hooks, []byte("}")), nil
}

// emitHooks writes `.trae/hooks.json` (override via
// outputs.trae.hooks-file). No-op when no hook spec produces an entry.
func emitHooks(sess *emit.Session, hooks []spec.Entry, cfg *config.Config, dryRun bool) error {
	doc := buildHooksWithSession(sess, hooks, sess.Notes())
	if doc == nil {
		return nil
	}
	return sess.WriteHooksJSON(cfg, target, defaultHooksFile, hooks, doc, dryRun)
}

// buildHooks returns the rendered document, or nil when no spec
// produces a hook entry. `event:` passes through verbatim, matching
// every other hook emitter in this repo and docs/site/content/docs/spec-format/hooks.md's
// own stated policy.
//
// Only the three fields Trae's hook-definition table documents are
// written: `type` ("The default value is command, and currently only
// command is supported"), `command`, and `timeout` (seconds, default
// 30). The shared CommandEntry struct carries several more; none of
// them is documented here, so nothing sets them and they stay absent.
func buildHooks(hooks []spec.Entry, collectors ...*emit.Notes) *hooksDoc {
	return buildHooksWithSession(nil, hooks, collectors...)
}

func buildHooksWithSession(sess *emit.Session, hooks []spec.Entry, collectors ...*emit.Notes) *hooksDoc {
	return buildHooksWithWithSession(sess, emit.FirstNotes(collectors), hooks, func(command string, meta map[string]any) string {
		return sess.ShellHookCommand(command, target, meta)
	})
}

// NoteUserHookGaps reports once what Trae's hooks file cannot carry from
// hooks, as the project file does.
func NoteUserHookGaps(hooks []spec.Entry, notes *emit.Notes) {
	buildHooks(hooks, notes)
}

// UserHookGroups renders h as the groups `~/.trae/hooks.json` holds under
// `hooks`, keyed by event, with each script path pointing into scriptsDir.
// It returns nil when h produces no handler, and reports no notes: see
// NoteUserHookGaps.
func UserHookGroups(h spec.Entry, scriptsDir string) (map[string][]any, error) {
	doc := buildHooksWith(emit.DiscardNotes, []spec.Entry{h}, func(command string, meta map[string]any) string {
		return emit.ExecFormCommand(emit.RewriteUserHookPath(command, target, scriptsDir, meta), emit.HookArgs(target, meta))
	})
	if doc == nil {
		return nil, nil
	}
	return emit.UserHookGroups(doc.events)
}

func buildHooksWith(notes *emit.Notes, hooks []spec.Entry, rewrite func(string, map[string]any) string) *hooksDoc {
	return buildHooksWithWithSession(nil, notes, hooks, rewrite)
}

func buildHooksWithWithSession(sess *emit.Session, notes *emit.Notes, hooks []spec.Entry, rewrite func(string, map[string]any) string) *hooksDoc {
	type matcherKey struct{ event, matcher string }
	var groups emit.HookGroups[matcherKey, claudehooks.CommandEntry]
	loopLimits := map[matcherKey]int{}
	var foreignMatchers, windowsFolds int

	for _, h := range hooks {
		event, _ := h.Meta["event"].(string)
		if event == "" {
			continue
		}
		commands := emit.HookCommands(h.Meta["command"])
		if len(commands) == 0 {
			continue
		}
		matcher, _ := h.Meta["matcher"].(string)
		if toolNameMatcherEvents[event] && !isTraeMatcher(matcher) {
			foreignMatchers++
		}
		key := matcherKey{event: event, matcher: matcher}
		if limit := emit.HookIntMeta(h.Meta, "loop_limit"); limit > 0 {
			loopLimits[key] = limit
		}
		args := emit.HookArgs(target, h.Meta)
		if slices.ContainsFunc(commands, func(c string) bool { return !emit.PowerShellReadsFold(sess.RewriteHookPath(c, target, h.Meta), args) }) {
			windowsFolds++
		}
		for _, command := range commands {
			groups.Add(event, key, claudehooks.CommandEntry{
				Type:    "command",
				Command: rewrite(command, h.Meta),
				Timeout: emit.HookIntMeta(h.Meta, "timeout"),
			})
		}
	}
	notes.SurfaceGap(target, spec.KindHook, windowsFolds, "Windows",
		"Trae runs a hook in PowerShell there, which does not read POSIX-quoted args the same way when the command needs quotes or an arg is empty or holds a quote")
	notes.FieldNoOp(target, spec.KindHook, "matcher", foreignMatchers,
		"Trae's hook tool names are not its subagent tool names: the terminal tool is RunCommand, not Bash, and there is no TodoWrite, so a Claude-style matcher parses as a valid regex and then matches nothing; use Read/Write/Edit/Glob/Grep/LS/RunCommand/WebSearch/WebFetch/AskUserQuestion/Skill, an mcp__<server>__<tool> name, `*`, or a regex")
	order, events := emit.OrderedHookGroups(groups, hookLifecycle, func(a, b matcherKey) int {
		return cmp.Compare(a.matcher, b.matcher)
	}, func(key matcherKey, handlers []claudehooks.CommandEntry) group {
		return group{Matcher: key.matcher, LoopLimit: loopLimits[key], Hooks: handlers}
	})
	if len(order) == 0 {
		return nil
	}
	return &hooksDoc{order: order, events: events}
}

// isTraeMatcher reports whether matcher can still reach a Trae tool. An
// empty matcher, `*`, and anything that is not a bare tool name (a
// regex, an alternation, an mcp__ name) are all left alone: only a
// single identifier that Trae's own table does not list is worth
// flagging, since that is the case a Claude-authored spec produces and
// the one that silently matches nothing.
func isTraeMatcher(matcher string) bool {
	if matcher == "" || matcher == "*" {
		return true
	}
	if strings.HasPrefix(matcher, "mcp__") {
		return true
	}
	if strings.ContainsAny(matcher, `|.*+?()[]{}^$\ `) {
		return true
	}
	return traeToolNames[matcher]
}
