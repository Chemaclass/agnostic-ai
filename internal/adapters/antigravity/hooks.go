package antigravity

import (
	"encoding/json"
	"maps"
	"slices"
	"strings"

	"github.com/chemaclass/agnostic-ai/internal/adapters/internal/emit"
	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/spec"
)

const defaultHooksFile = ".agents/hooks.json"

// hookEvents is the closed set listed under Hook Event Names on
// antigravity.google/docs/hooks?tab=ide. A spec naming anything else
// earns a coverage note rather than a key the vendor documents no
// handler for.
var hookEvents = map[string]bool{
	"PreToolUse": true, "PostToolUse": true,
	"SessionStart": true, "PreInvocation": true, "PostInvocation": true, "Stop": true,
}

func (Adapter) HookEvents() []string { return slices.Sorted(maps.Keys(hookEvents)) }

// matcherEvents are the two events whose array holds `{matcher, hooks}`
// groups. For the other four "the structure is simpler (a list of
// handlers directly under the event key) and the matcher is ignored"
// (same page), so this adapter writes each shape where the vendor
// documents it rather than one shape everywhere.
var matcherEvents = map[string]bool{"PreToolUse": true, "PostToolUse": true}

// claudeToolNames are the Claude-style matcher values Antigravity does
// not answer to. Its matchers compare the active tool name verbatim
// (`read_file`, `write_file`, `edit_file`, `run_command`, ...) and do
// not rewrite the retired names, so a matcher carried over from a
// Claude spec, or one written for a retired name, parses as a valid
// regex and then matches nothing, the same trap openhands, crush, and
// windsurf hit with their own vocabularies. No rename is attempted:
// the vendor gives no mapping, and its subagent page warns that an
// unmapped tool name can hang the process.
var claudeToolNames = map[string]bool{
	"Bash": true, "Read": true, "Write": true, "Edit": true,
	"Glob": true, "Grep": true, "WebFetch": true, "WebSearch": true,
}

// retiredToolNames are the legacy names the hooks page says matchers no
// longer rewrite to the active ones.
var retiredToolNames = map[string]bool{"view_file": true, "write_to_file": true, "replace_file_content": true}

// staleMatcher reports a matcher that is a Claude tool name or lists a
// retired Antigravity one among its alternatives.
func staleMatcher(matcher string) bool {
	if claudeToolNames[matcher] {
		return true
	}
	for _, name := range strings.Split(matcher, "|") {
		if retiredToolNames[strings.TrimSpace(name)] {
			return true
		}
	}
	return false
}

// hookHandler mirrors one object in a Hook Handler Fields table row set:
// `type` optional and defaulting to `"command"`, `command` required,
// `timeout` an integer in seconds defaulting to 30. `type` is written
// explicitly even though it is optional, the same as every other
// hook-emitting adapter here, so the emitted file states the shape it
// relies on instead of leaning on a default the vendor may re-point.
type hookHandler struct {
	Type    string `json:"type"`
	Command string `json:"command"`
	Timeout int    `json:"timeout,omitempty"`
}

// hookGroup mirrors one `{matcher, hooks}` object under PreToolUse or
// PostToolUse. Matcher stays non-omitempty: the vendor states an empty
// string is itself meaningful ("empty string or `\"*\"` matches all
// tools").
type hookGroup struct {
	Matcher string        `json:"matcher"`
	Hooks   []hookHandler `json:"hooks"`
}

// hookDefinition is one named top-level object in `.agents/hooks.json`.
// Antigravity keys the file by hook definition name rather than by
// event, so each spec becomes its own definition holding the one event
// it names. `enabled` is the definition's own field, a sibling of the
// event keys rather than a member of the handler array: "Set to `false`
// to disable the hook without removing it."
type hookDefinition struct {
	name string
	// disabled renders as `"enabled": false`. Antigravity spells the
	// portable `disabled: true` as its inverse here, the way codex and
	// kilo do for MCP servers, unlike this adapter's own MCP file which
	// takes `disabled` literally.
	disabled bool
	event    string
	// payload is the event's array: `[]hookGroup` for the two events
	// that read a matcher, `[]hookHandler` for the four that do not.
	payload any
}

// MarshalJSON writes `enabled` ahead of the event key so a disabled
// definition reads as disabled before the reader reaches its handlers,
// matching the vendor's own `safety-gate` example.
func (d *hookDefinition) MarshalJSON() ([]byte, error) {
	body, err := json.Marshal(d.payload)
	if err != nil {
		return nil, err
	}
	key, err := json.Marshal(d.event)
	if err != nil {
		return nil, err
	}
	var buf strings.Builder
	buf.WriteByte('{')
	if d.disabled {
		buf.WriteString(`"enabled":false,`)
	}
	buf.Write(key)
	buf.WriteByte(':')
	buf.Write(body)
	buf.WriteByte('}')
	return []byte(buf.String()), nil
}

// hooksDoc is `.agents/hooks.json`'s top-level shape: an object keyed by
// hook definition name. Order is stored on the side so spec order
// survives Go's map-key alphabetizer.
type hooksDoc struct {
	order []string
	defs  map[string]*hookDefinition
}

// MarshalJSON renders `{<name>: {...}, ...}` in `order`.
func (d *hooksDoc) MarshalJSON() ([]byte, error) {
	return emit.MarshalOrderedObject(d.order, d.defs, json.Marshal)
}

// emitHooks writes `.agents/hooks.json` (override via
// outputs.antigravity.hooks-file), the file Antigravity reads at
// workspace scope: "Hooks are configured in a `hooks.json` file located
// in your customization directory (e.g., `.agents/` in your workspace)"
// (antigravity.google/docs/hooks?tab=ide, #629). No-op when no hooks emit.
func emitHooks(sess *emit.Session, hooks []spec.Entry, cfg *config.Config, dryRun bool) error {
	doc := buildHooksWithSession(sess, hooks, sess.Notes())
	if doc == nil {
		return nil
	}
	return sess.WriteHooksJSON(cfg, target, defaultHooksFile, hooks, doc, dryRun)
}

func UserHookDefinitions(hooks []spec.Entry, scriptsDir string, collectors ...*emit.Notes) map[string]any {
	doc := buildHooksWith(emit.FirstNotes(collectors), hooks, func(command string, meta map[string]any) string {
		return emit.ExecFormCommand(emit.RewriteUserHookPath(command, target, scriptsDir, meta), emit.HookArgs(target, meta))
	})
	if doc == nil {
		return nil
	}
	definitions := make(map[string]any, len(doc.defs))
	for name, definition := range doc.defs {
		definitions[name] = definition
	}
	return definitions
}

// buildHooks returns the rendered document, or nil when no spec produces
// a hook definition. Each spec becomes one named definition, since the
// file's top level is keyed by definition name and a definition carries
// the events it handles rather than the other way round.
func buildHooks(hooks []spec.Entry, collectors ...*emit.Notes) *hooksDoc {
	return buildHooksWithSession(nil, hooks, collectors...)
}

func buildHooksWithSession(sess *emit.Session, hooks []spec.Entry, collectors ...*emit.Notes) *hooksDoc {
	return buildHooksWith(emit.FirstNotes(collectors), hooks, func(command string, meta map[string]any) string {
		return sess.ShellHookCommand(command, target, meta)
	})
}

func buildHooksWith(notes *emit.Notes, hooks []spec.Entry, rewrite func(string, map[string]any) string) *hooksDoc {
	doc := &hooksDoc{defs: map[string]*hookDefinition{}}
	var otherEvents, claudeMatchers, ignoredMatchers int

	for _, h := range hooks {
		event, _ := h.Meta["event"].(string)
		if !hookEvents[event] {
			if event != "" {
				otherEvents++
			}
			continue
		}
		commands := emit.HookCommands(h.Meta["command"])
		if len(commands) == 0 {
			continue
		}
		timeout := emit.HookIntMeta(h.Meta, "timeout")
		handlers := make([]hookHandler, 0, len(commands))
		for _, command := range commands {
			handlers = append(handlers, hookHandler{
				Type:    "command",
				Command: rewrite(command, h.Meta),
				Timeout: timeout,
			})
		}

		matcher, _ := h.Meta["matcher"].(string)
		def := &hookDefinition{
			name:     h.Name,
			disabled: emit.HookBoolMeta(h.Meta, "disabled"),
			event:    event,
		}
		if matcherEvents[event] {
			if staleMatcher(matcher) {
				claudeMatchers++
			}
			def.payload = []hookGroup{{Matcher: matcher, Hooks: handlers}}
		} else {
			if matcher != "" {
				ignoredMatchers++
			}
			def.payload = handlers
		}

		if _, seen := doc.defs[def.name]; !seen {
			doc.order = append(doc.order, def.name)
		}
		doc.defs[def.name] = def
	}

	notes.FieldNoOp(target, spec.KindHook, "event", otherEvents,
		"Antigravity documents six events (PreToolUse, PostToolUse, SessionStart, PreInvocation, PostInvocation, Stop); any other name has no handler in hooks.json")
	notes.FieldNoOp(target, spec.KindHook, "matcher", claudeMatchers,
		"Antigravity matches the active tool names verbatim (read_file, write_file, edit_file, run_command, ...) and does not rewrite the retired view_file, write_to_file or replace_file_content, so a Claude-style or retired name parses but matches nothing")
	notes.FieldNoOp(target, spec.KindHook, "matcher", ignoredMatchers,
		"SessionStart, PreInvocation, PostInvocation and Stop take a handler list directly and Antigravity ignores the matcher there")

	if len(doc.order) == 0 {
		return nil
	}
	return doc
}
