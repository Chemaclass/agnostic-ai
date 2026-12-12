package openhands

import (
	"cmp"
	"encoding/json"
	"fmt"
	"slices"

	"github.com/chemaclass/agnostic-ai/internal/adapters/internal/emit"
	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/spec"
)

const defaultHooksFile = ".openhands/hooks.json"

// claudeToolNames are the Claude-style matcher values OpenHands does not
// answer to. Its own tool vocabulary is different, and the vendor names
// the trap itself: "The main differences are the file location
// (`.openhands/hooks.json` vs `.claude/settings.json`) and tool names
// (e.g., `terminal` vs `Bash`)"
// (docs.openhands.dev/openhands/usage/customization/hooks). A matcher
// carried over from a Claude spec parses fine and then matches nothing,
// so it earns a coverage note rather than a silent pass-through.
//
// No mapping is attempted. Only `terminal` is documented, with `*` and
// regex as the other two matcher forms, so there is no vendor-stated
// counterpart for the rest and guessing one would swap a visible miss
// for an invisible one.
var claudeToolNames = map[string]bool{
	"Bash": true, "Read": true, "Write": true, "Edit": true,
	"Glob": true, "Grep": true, "WebFetch": true, "WebSearch": true,
}

// hooksDoc is the `.openhands/hooks.json` shape:
// `{"hooks": {"<Event>": [{matcher, hooks: [...]}]}}`. Events are held
// in an ordered list so lifecycle order survives marshaling, since Go
// alphabetizes map keys.
type hooksDoc struct {
	order  []string
	events map[string][]HookGroup
}

// MarshalJSON renders `{"hooks": {<Event>: [...], ...}}` in order.
func (d *hooksDoc) MarshalJSON() ([]byte, error) {
	hooks, err := emit.MarshalOrderedObject(d.order, d.events, json.Marshal)
	if err != nil {
		return nil, err
	}
	return slices.Concat([]byte(`{"hooks":`), hooks, []byte("}")), nil
}

// hookLifecycle is the event order the vendor's own Hook Types table
// uses. Events outside it follow in first-seen order.
var hookLifecycle = []string{
	"PreToolUse", "PostToolUse", "UserPromptSubmit",
	"Stop", "SessionStart", "SessionEnd",
}

func (Adapter) HookEvents() []string { return slices.Clone(hookLifecycle) }

// emitHooks writes `.openhands/hooks.json`, the file OpenHands reads
// "per-repository" and honors "across Agent Canvas, OpenHands Cloud, and OpenHands Enterprise".
//
// The emitted form is the Claude-compatible one the vendor documents as
// equivalent to its own snake_case layout: "PascalCase event keys (e.g.,
// `PreToolUse`) and the `{"hooks": {...}}` wrapper are both supported, so
// you can share hook scripts between the two tools". Emitting that shape
// rather than the native `pre_tool_use` keys keeps one renderer serving
// both targets, and a hook spec stays byte-comparable across them.
//
// SDK model handlers keep their native fields in the same matcher groups.
func emitHooks(sess *emit.Session, hooks []spec.Entry, cfg *config.Config, dryRun bool) error {
	doc, err := buildHooks(hooks, sess.Notes(), func(h spec.Entry, command string) string {
		return emit.WrapPortableHook(h, target, sess.ShellHookCommand(command, target, h.Meta))
	})
	if err != nil || doc == nil {
		return err
	}
	return sess.WriteHooksJSON(cfg, target, defaultHooksFile, hooks, doc, dryRun)
}

func buildHooks(hooks []spec.Entry, notes *emit.Notes, commandFor func(spec.Entry, string) string) (*hooksDoc, error) {
	var groups emit.HookGroups[string, HookEntry]
	var claudeMatchers, windowsFolds int

	for _, h := range hooks {
		event, _ := h.Meta["event"].(string)
		if event == "" {
			continue
		}
		matcher, _ := h.Meta["matcher"].(string)
		model, isModel, err := ModelHookFromMeta(h.Meta)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", h.Path, err)
		}
		commands := emit.HookCommands(h.Meta["command"])
		if !isModel && len(commands) == 0 {
			continue
		}
		if claudeToolNames[matcher] {
			claudeMatchers++
		}
		if isModel {
			groups.Add(event, matcher, model)
			continue
		}
		if len(emit.HookArgs(target, h.Meta)) > 0 {
			windowsFolds++
		}
		native, _ := h.Meta["x-openhands"].(map[string]any)
		name, _ := native["name"].(string)
		var names []string
		if raw, ok := native["names"]; ok {
			list, _ := raw.([]any)
			names = emit.StringSlice(list)
			if len(names) != len(commands) || len(list) != len(names) || name != "" {
				return nil, fmt.Errorf("%s: set x-openhands.names to one string per command and omit x-openhands.name", h.Path)
			}
		}
		for i, command := range commands {
			if names != nil {
				name = names[i]
			}
			entry := HookEntry{Type: "command", Name: name, Command: commandFor(h, command), Async: emit.HookBoolMeta(h.Meta, "async")}
			if timeout := emit.HookIntMeta(h.Meta, "timeout"); timeout != 0 {
				entry.Timeout = &timeout
			}
			groups.Add(event, matcher, entry)
		}
	}
	notes.SurfaceGap(target, spec.KindHook, windowsFolds, "Windows",
		"OpenHands runs a hook with cmd.exe there, which does not read the POSIX quotes the args fold into")
	notes.FieldNoOp(target, spec.KindHook, "matcher", claudeMatchers,
		"OpenHands names its own tools (terminal, not Bash), so a Claude-style matcher parses but matches nothing; use the OpenHands tool name, `*`, or a regex")
	order, events := emit.OrderedHookGroups(groups, hookLifecycle, cmp.Compare[string], func(matcher string, handlers []HookEntry) HookGroup {
		return HookGroup{Matcher: matcher, Hooks: handlers}
	})
	if len(order) == 0 {
		return nil, nil
	}
	return &hooksDoc{order: order, events: events}, nil
}

// UserHookGroups returns one spec's native matcher groups for home sync.
func UserHookGroups(h spec.Entry, scriptsDir string) (map[string][]any, error) {
	doc, err := buildHooks([]spec.Entry{h}, emit.DiscardNotes, func(h spec.Entry, command string) string {
		rewrite := func(command string) string { return emit.RewriteUserHookPath(command, target, scriptsDir, h.Meta) }
		inner := emit.ExecFormCommand(rewrite(command), emit.HookArgs(target, h.Meta))
		return emit.PortableHookCommand(h, target, inner, rewrite)
	})
	if err != nil || doc == nil {
		return nil, err
	}
	for event, groups := range doc.events {
		var own []HookGroup
		for _, group := range groups {
			for _, handler := range group.Hooks {
				own = append(own, HookGroup{Matcher: group.Matcher, Hooks: []HookEntry{handler}})
			}
		}
		doc.events[event] = own
	}
	return emit.UserHookGroups(doc.events)
}
