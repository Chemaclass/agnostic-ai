package codex

import (
	"encoding/json"
	"fmt"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/chemaclass/agnostic-ai/internal/adapters/internal/emit"
	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/spec"
)

func (Adapter) HookPaths() emit.HookPaths {
	return emit.HookPaths{CommandForm: emit.HookCommandForm{CommandsOnly: true, Windows: emit.HookWindowsShell}}
}

const defaultHooksFile = ".codex/hooks.json"

func HooksFilePath(cfg *config.Config) string {
	return emit.OutputHooksFile(cfg, target, defaultHooksFile)
}

// emitHooksJSON writes `.codex/hooks.json` using the same hook block
// schema Claude's `.claude/settings.json` exposes (per-event arrays of
// `{matcher, hooks: [{type, command, timeout, statusMessage}]}`).
// Matcher-aware dedupe: when two specs share an event and resolve to
// the same shell command (after `RewriteHookPath` normalization), their
// matcher pipe-segments are unioned into a single matcher string so
// Codex does not fire the same command twice on overlapping events.
//
// No-op when no hooks emit.
func emitHooksJSON(sess *emit.Session, hooks []spec.Entry, cfg *config.Config, dryRun bool) error {
	path := HooksFilePath(cfg)
	var planned any
	var body []byte
	if doc := buildHooksJSON(sess, hooks, sess.Notes()); doc != nil {
		var err error
		if body, err = emit.MarshalJSONIndent(doc); err != nil {
			return err
		}
		if planned, err = emit.ObjectAt(body, "hooks"); err != nil {
			return fmt.Errorf("%s: %w", path, err)
		}
	}
	if planned == nil {
		// Releasing the file takes out only sync's entries.
		return nil
	}
	// Hook entries sync did not write stay; sync claims only its own (#1858).
	value, ok, err := sess.OwnedEventLists(path, "hooks", planned, dryRun)
	if err != nil || !ok {
		return err
	}
	if err := sess.MergeJSONFileNested(path, map[string]any{"hooks": value}, []string{"hooks"}, dryRun); err != nil {
		return err
	}
	// Codex keys trust by position, so check the file as merged, the
	// user's hooks included; a dry run previews sync's alone.
	if sess.IsCapturing() || sess.IsUnmanaged(path) {
		return nil
	}
	if dryRun {
		noteHookTrust(sess, sess.Notes(), path, body)
	} else if merged, err := os.ReadFile(path); err == nil {
		noteHookTrust(sess, sess.Notes(), path, merged)
	}
	return nil
}

// hooksDoc is the top-level `.codex/hooks.json` shape:
// `{"hooks": {"<Event>": [matcherGroup, ...]}}`. Stored as an ordered
// list so the lifecycle order (PreToolUse before PostToolUse, etc.)
// survives JSON marshaling. Codex CLI is order-insensitive but the
// emitter writes the order codex docs and hand-authored files use so
// `sync --check` stays stable.
type hooksDoc struct {
	Order  []string
	Events map[string][]matcherGroup
}

// MarshalJSON renders the doc as `{"hooks": {<Event>: [...], ...}}`
// with events serialized in `Order`. Bypasses Go's map-key alphabetizer.
func (d *hooksDoc) MarshalJSON() ([]byte, error) {
	hooks, err := emit.MarshalOrderedObject(d.Order, d.Events, emit.MarshalJSONCompact)
	if err != nil {
		return nil, err
	}
	return slices.Concat([]byte(`{"hooks":`), hooks, []byte("}")), nil
}

type matcherGroup struct {
	Matcher string      `json:"matcher,omitempty"`
	Hooks   []hookEntry `json:"hooks"`
}

// hookEntry is either a hookCommandEntry or a hookMCPToolEntry.
// learn.chatgpt.com/docs/hooks documents both shapes in the same
// `hooks[]` array; a shared interface (rather than a single struct
// with nullable command/server/tool fields) keeps each shape's
// required fields from leaking into the other's JSON. See #693.
type hookEntry interface {
	isHookEntry()
}

// hookBase holds the two fields learn.chatgpt.com/docs/hooks documents
// as shared between a command hook and an mcp_tool hook.
type hookBase struct {
	Timeout       int    `json:"timeout,omitempty"`
	StatusMessage string `json:"statusMessage,omitempty"`
	// OnFailure is "block" for a portable `failClosed: true`: a failed
	// synchronous hook then blocks the action (HookFailurePolicy in
	// developers.openai.com/codex/config-schema.json, Codex CLI 0.173.0).
	OnFailure string `json:"onFailure,omitempty"`
}

type hookCommandEntry struct {
	Type    string `json:"type"`
	Command string `json:"command"`
	hookBase
	// The Windows command omits the POSIX target export.
	CommandWindows string `json:"commandWindows,omitempty"`
	// AdditionalContextLimit caps how many tokens of this hook's output
	// reach the model, propagated from the spec's `additionalContextLimit`
	// Meta key. See learn.chatgpt.com/docs/hooks.
	AdditionalContextLimit *int `json:"additionalContextLimit,omitempty"`
	// Async runs the command hook in the background instead of blocking
	// the session on it, propagated from the spec's `async` Meta key.
	// See learn.chatgpt.com/docs/hooks.
	Async bool `json:"async,omitempty"`
}

func (hookCommandEntry) isHookEntry() {}

// hookMCPToolEntry calls a tool on an already-connected MCP server
// instead of running a shell command: "It sends structured arguments
// directly to the tool and uses the same trust review and output
// contract as a command hook." learn.chatgpt.com/docs/hooks. See #693.
type hookMCPToolEntry struct {
	Type   string         `json:"type"`
	Server string         `json:"server"`
	Tool   string         `json:"tool"`
	Input  map[string]any `json:"input,omitempty"`
	hookBase
}

func (hookMCPToolEntry) isHookEntry() {}

// handler tells a blocking command hook from an async one.
type hookKey struct{ event, kind, identity, handler string }
type accumulatedHook struct {
	kind                   string
	matchers               map[string]bool
	matcherOrder           []string
	everyTool              bool
	timeout                int
	onFailure              string
	statusMessage          string
	commandWindows         string
	additionalContextLimit *int
	async                  bool
	server, tool           string
	input                  map[string]any
}

// buildHooksJSON returns the rendered document or nil when no hooks
// produce output. Walks the bundle, normalizes commands via
// RewriteHookPath, then collapses (event, kind, identity) duplicates by
// unioning their matcher segments. identity is the rewritten command
// for a command hook, or "server\x00tool" for an mcp_tool hook, so the
// two shapes never collide even when both fields happen to be empty
// (both are filtered out before a key is ever created).
func buildHooksJSON(sess *emit.Session, hooks []spec.Entry, notes *emit.Notes) *hooksDoc {
	byKey, keyOrder, asyncFailClosed, sessionEndMCP := collectHookEntries(sess, hooks)
	for _, name := range sessionEndMCP {
		notes.EntryOmitted(target, spec.KindHook, name)
	}
	notes.CoverageGap(target, spec.KindHook, len(sessionEndMCP), sessionEndMCPReason)
	notes.FieldNoOp(target, spec.KindHook, "failClosed", asyncFailClosed,
		"Codex applies onFailure block to synchronous command and MCP tool hooks, and skips the hook on SessionEnd, PreModelRequest and PostModelRequest; use a synchronous hook on another event for a failure gate")
	if len(byKey) == 0 {
		return nil
	}

	return renderHookGroups(byKey, keyOrder)
}

func collectHookEntries(sess *emit.Session, hooks []spec.Entry) (map[hookKey]*accumulatedHook, []hookKey, int, []string) {
	asyncFailClosed := 0
	var sessionEndMCP []string
	byKey := map[hookKey]*accumulatedHook{}
	keyOrder := []hookKey{}

	for _, h := range hooks {
		event, _ := h.Meta["event"].(string)
		if event == "" {
			continue
		}
		matcher, _ := h.Meta["matcher"].(string)
		timeout := hookIntMeta(h.Meta, "timeout")
		statusMessage, _ := h.Meta["statusMessage"].(string)
		failClosed := emit.HookBoolMeta(h.Meta, "failClosed")
		onFailure := ""
		hookType, _ := h.Meta["type"].(string)
		if hookType == "mcp_tool" && event == "SessionEnd" {
			sessionEndMCP = append(sessionEndMCP, h.Name)
			continue
		}
		async := hookType != "mcp_tool" && emit.HookBoolMeta(h.Meta, "async")
		if failClosed {
			if SupportsHookFailureBlock(event, async) {
				onFailure = "block"
			} else {
				asyncFailClosed++
			}
		}

		// An mcp_tool hook calls a tool on an already-connected MCP
		// server instead of running a shell command, so it carries no
		// `command` at all. Routing it through the command path below
		// would make emit.HookCommands return nothing and drop the entry
		// silently. See #693.
		if hookType == "mcp_tool" {
			server, _ := h.Meta["server"].(string)
			tool, _ := h.Meta["tool"].(string)
			if server == "" || tool == "" {
				continue
			}
			input, _ := h.Meta["input"].(map[string]any)
			k := hookKey{event: event, kind: "mcp_tool", identity: server + "\x00" + tool, handler: onFailure}
			a, ok := byKey[k]
			if !ok {
				a = &accumulatedHook{kind: "mcp_tool", matchers: map[string]bool{}, server: server, tool: tool, onFailure: onFailure}
				byKey[k] = a
				keyOrder = append(keyOrder, k)
			}
			for _, seg := range matcherSegments(matcher) {
				if !a.matchers[seg] {
					a.matchers[seg] = true
					a.matcherOrder = append(a.matcherOrder, seg)
				}
			}
			if a.timeout == 0 && timeout != 0 {
				a.timeout = timeout
			}
			if a.statusMessage == "" && statusMessage != "" {
				a.statusMessage = statusMessage
			}
			if a.input == nil && len(input) > 0 {
				a.input = input
			}
			continue
		}

		commandWindows := specCommandWindowsWithSession(sess, h)
		additionalContextLimit := hookIntMetaPtr(h.Meta, "additionalContextLimit")
		for _, raw := range emit.HookCommands(h.Meta["command"]) {
			cmd := specCommandWithSession(sess, h, raw)
			// A blocking spec and an async one never share a handler:
			// merged, a guard took the `async` of a logging hook and
			// stopped blocking.
			k := hookKey{event: event, kind: "command", identity: cmd, handler: strconv.FormatBool(async) + onFailure}
			a, ok := byKey[k]
			if !ok {
				a = &accumulatedHook{kind: "command", matchers: map[string]bool{}, onFailure: onFailure}
				byKey[k] = a
				keyOrder = append(keyOrder, k)
			}
			segments := matcherSegments(matcher)
			// No matcher means every tool, which no list of tools covers.
			a.everyTool = a.everyTool || len(segments) == 0
			for _, seg := range segments {
				if !a.matchers[seg] {
					a.matchers[seg] = true
					a.matcherOrder = append(a.matcherOrder, seg)
				}
			}
			if a.timeout == 0 && timeout != 0 {
				a.timeout = timeout
			}
			if a.statusMessage == "" && statusMessage != "" {
				a.statusMessage = statusMessage
			}
			if a.commandWindows == "" && commandWindows != "" {
				a.commandWindows = commandWindows
			}
			if a.additionalContextLimit == nil && additionalContextLimit != nil {
				a.additionalContextLimit = additionalContextLimit
			}
			if async {
				a.async = true
			}
		}
	}

	return byKey, keyOrder, asyncFailClosed, sessionEndMCP
}

func renderHookGroups(byKey map[hookKey]*accumulatedHook, keyOrder []hookKey) *hooksDoc {
	type matcherCmdKey struct{ event, matcher string }
	groups := map[matcherCmdKey]*matcherGroup{}
	groupOrder := []matcherCmdKey{}
	for _, k := range keyOrder {
		a := byKey[k]
		// Dedupe groups by the canonical (sorted) matcher key so two
		// specs with `Edit|Write` and `Write|Edit` collapse together,
		// but emit the segments in author-supplied order so a hand-
		// authored matcher round-trips byte-stable.
		dedupeKey := matcherSetKey(a.matcherOrder)
		display := unionMatcher(a.matcherOrder)
		if a.everyTool {
			dedupeKey, display = "", ""
		}
		gk := matcherCmdKey{event: k.event, matcher: dedupeKey}
		g, ok := groups[gk]
		if !ok {
			g = &matcherGroup{Matcher: display}
			groups[gk] = g
			groupOrder = append(groupOrder, gk)
		}
		if a.kind == "mcp_tool" {
			g.Hooks = append(g.Hooks, hookMCPToolEntry{
				Type:     "mcp_tool",
				Server:   a.server,
				Tool:     a.tool,
				Input:    a.input,
				hookBase: hookBase{Timeout: a.timeout, StatusMessage: a.statusMessage, OnFailure: a.onFailure},
			})
			continue
		}
		// PowerShell and cmd have no POSIX export command.
		commandWindows := a.commandWindows
		if commandWindows == "" {
			commandWindows = k.identity
		}
		g.Hooks = append(g.Hooks, hookCommandEntry{
			Type:                   "command",
			Command:                emit.ExportHookTarget(k.identity, target),
			hookBase:               hookBase{Timeout: a.timeout, StatusMessage: a.statusMessage, OnFailure: a.onFailure},
			CommandWindows:         commandWindows,
			AdditionalContextLimit: a.additionalContextLimit,
			Async:                  a.async,
		})
	}

	byEvent := map[string][]matcherGroup{}
	eventOrder := []string{}
	for _, gk := range groupOrder {
		if _, seen := byEvent[gk.event]; !seen {
			eventOrder = append(eventOrder, gk.event)
		}
		byEvent[gk.event] = append(byEvent[gk.event], *groups[gk])
	}

	doc := &hooksDoc{Events: map[string][]matcherGroup{}}
	for _, event := range emit.OrderByLifecycle(eventOrder, hookLifecycle) {
		doc.Order = append(doc.Order, event)
		doc.Events[event] = byEvent[event]
	}
	return doc
}

// plainName matches an exact name in the grammar hookrun reads as exact:
// letters, digits, _ and -. Anything else, `*` included, is a regex.
var plainName = regexp.MustCompile(`^[\w-]+$`)

// matcherSegments splits a Codex/Claude `matcher` string into its
// alternatives. Plain names separated by | or , are exact names (the rule
// Codex shares with Claude Code), so both separators split. A matcher that is not a plain Name|Name
// list (anchors, groups, other regex syntax) is one expression: splitting
// it on | would cut a group in half. Empty matcher returns an empty slice
// so the unioner skips it cleanly.
func matcherSegments(matcher string) []string {
	matcher = strings.TrimSpace(matcher)
	if matcher == "" {
		return nil
	}
	pieces := strings.FieldsFunc(matcher, func(r rune) bool { return r == '|' || r == ',' })
	out := make([]string, 0, len(pieces))
	for _, seg := range pieces {
		seg = strings.TrimSpace(seg)
		if seg != "" && !plainName.MatchString(seg) {
			return []string{matcher}
		}
		if seg != "" {
			out = append(out, seg)
		}
	}
	return out
}

// unionMatcher joins segments with |. A union of plain names stays a
// plain list. Once one segment is a regex, the target reads the whole
// matcher as an unanchored regex, so each name is anchored and each
// regex wrapped, which keeps their | and substring rules apart.
func unionMatcher(segments []string) string {
	if len(segments) < 2 || !slices.ContainsFunc(segments, func(seg string) bool { return !plainName.MatchString(seg) }) {
		return strings.Join(segments, "|")
	}
	parts := make([]string, len(segments))
	for i, seg := range segments {
		switch {
		case seg == "*":
			parts[i] = ".*"
		case plainName.MatchString(seg):
			parts[i] = "^" + regexp.QuoteMeta(seg) + "$"
		default:
			parts[i] = "(?:" + seg + ")"
		}
	}
	return strings.Join(parts, "|")
}

// anchoredName matches a name unionMatcher anchored.
var anchoredName = regexp.MustCompile(`^\^([\w-]+)\$$`)

// unwrapSegment undoes unionMatcher on one segment: ^name$ is name and .*
// is *. A regex a user wrote as ^name$ reads the same, which is fine
// because the two match alike.
func unwrapSegment(seg string) string {
	if m := anchoredName.FindStringSubmatch(seg); m != nil {
		return m[1]
	}
	if seg == ".*" {
		return "*"
	}
	return seg
}

// unionSegments reads a native matcher back into the segments unionMatcher
// joined: it splits on top-level pipes only and unwraps each (?:...).
func unionSegments(matcher string) []string {
	var out []string
	start := 0
	flush := func(end int) {
		seg := strings.TrimSpace(matcher[start:end])
		if body, ok := outerGroup(seg); ok && strings.HasPrefix(seg, "(?:") {
			seg = body
		}
		out = append(out, matcherSegments(unwrapSegment(seg))...)
	}
	scanRegex(matcher, func(i int, c byte, depth int) {
		if c == '|' && depth == 0 {
			flush(i)
			start = i + 1
		}
	})
	flush(len(matcher))
	return out
}

// matcherSetKey identifies a set of matcher segments, sorted so two specs
// that list the same segments in another order share a group. It encodes
// the list as JSON because a | join cannot tell the segments Bash and
// ^apply_patch$ from the one regex Bash|^apply_patch$.
func matcherSetKey(segments []string) string {
	if len(segments) == 0 {
		return ""
	}
	cp := append([]string(nil), segments...)
	slices.Sort(cp)
	key, _ := json.Marshal(cp)
	return string(key)
}

// HookMatcherCovers reports whether every segment of spec is a segment
// of native. buildHooksJSON joins the segments of every spec that runs
// one command, and writes the group under the order it saw first.
func (Adapter) HookMatcherCovers(native, spec string) bool {
	segments := map[string]bool{}
	for _, seg := range unionSegments(native) {
		segments[seg] = true
	}
	for _, seg := range matcherSegments(unwrapSegment(strings.TrimSpace(spec))) {
		if !segments[seg] && strings.TrimSpace(native) != seg {
			return false
		}
	}
	return true
}

// hookIntMeta reads an int-typed meta key, accepting int / int64 /
// float64 (yaml.v3 decodes numerics as int). Returns 0 when missing or
// the wrong type.
func hookIntMeta(meta map[string]any, key string) int {
	switch v := meta[key].(type) {
	case int:
		return v
	case int64:
		return int(v)
	case float64:
		return int(v)
	}
	return 0
}

// hookIntMetaPtr distinguishes an explicit zero from an absent field. Codex
// assigns special meaning to additionalContextLimit = 0.
func hookIntMetaPtr(meta map[string]any, key string) *int {
	var value int
	switch raw := meta[key].(type) {
	case int:
		value = raw
	case int64:
		value = int(raw)
	case float64:
		value = int(raw)
	default:
		return nil
	}
	return &value
}

// SupportsHookFailureBlock reports whether Codex accepts onFailure: block for the handler.
func SupportsHookFailureBlock(event string, async bool) bool {
	return !async && !slices.Contains(noFailureBlockEvents, event)
}

// noFailureBlockEvents are the events where Codex refuses `onFailure: "block"`
// and skips the hook: "onFailure:block requires a synchronous hook that
// supports blocking" (codex-rs/hooks/src/engine/discovery.rs).
var noFailureBlockEvents = []string{"SessionEnd", "PreModelRequest", "PostModelRequest"}

// hookLifecycle is the canonical Codex/Claude lifecycle (Pre before Post,
// etc.). Events not in it fall through to the tail in first-seen order.
var hookLifecycle = []string{
	"SessionStart",
	"SubagentStart",
	"UserPromptSubmit",
	"PreToolUse",
	"PermissionRequest",
	"PostToolUse",
	"Notification",
	"PreCompact",
	"PostCompact",
	"Stop",
	"SubagentStop",
	"SessionEnd",
}
