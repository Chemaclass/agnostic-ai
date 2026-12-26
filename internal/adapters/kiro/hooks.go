package kiro

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/chemaclass/agnostic-ai/internal/adapters/internal/emit"
	"github.com/chemaclass/agnostic-ai/internal/spec"
)

var hookPaths = emit.HookPaths{
	ScriptsDir:  ".kiro/scripts",
	CommandForm: emit.HookCommandForm{ActionKey: "action"},
}

func (Adapter) HookPaths() emit.HookPaths { return hookPaths }

func (Adapter) HookEvents() []string {
	return []string{
		"SessionStart", "SessionEnd", "Stop", "PreCompact", "PostCompact", "PreToolUse", "PostToolUse",
		"PreTaskExec", "PostTaskExec", "UserPromptSubmit", "PermissionRequest", "SubagentStop",
		"PostFileCreate", "PostFileSave", "PostFileDelete", "Manual",
	}
}

// hooksFile is the `.kiro/hooks/<name>.json` shape
// (kiro.dev/docs/hooks/): a `version` plus a `hooks` array. Kiro's own
// examples wrap a single hook in the array; the array shape is what the
// vendor schema documents regardless of how many entries one file
// carries, so a spec with several `command:` entries shares one file
// (see buildHookEntries) instead of spawning one file per command.
//
// Hooks marshal as `map[string]any` rather than a fixed struct: a Go
// struct has no route for a key it does not declare, at any layer,
// including x-kiro, which is how `description` and `confirm` stayed
// unreachable across three audit passes (#642). `map[string]any` keys
// alpha-sort under `encoding/json`, so key order below is illustrative,
// not the emitted order.
type hooksFile struct {
	// Version is a string, not a number: the vendor field reference
	// documents `version` as `Schema version - currently "v1"`.
	Version string           `json:"version"`
	Hooks   []map[string]any `json:"hooks"`
}

// commandHookAction renders portable commands. Native x-kiro.action
// objects use maps after validating the action type and required field.
type commandHookAction struct {
	Type    string `json:"type"`
	Command string `json:"command"`
}

// emitHooks writes one `<dir>/<name>.json` per hook spec. A spec's
// `command:` field (string or list) becomes one `hooks[]` entry per
// command in that same file, `name` suffixed `-2`, `-3`, ... past the
// first so entries sharing a file stay unique. A native x-kiro.action
// replaces the command list with one action. Hooks without an event or
// action produce no output; invalid native actions return an error.
// No file materializes for a hook scoped away from kiro by `target:` /
// `targets:` (b.HooksFor filters those out before this function sees them).
func emitHooks(sess *emit.Session, hooks []spec.Entry, dir string, dryRun bool) error {
	for _, h := range hooks {
		raw, err := hookFileWithSession(sess, h)
		if err != nil {
			return err
		}
		if len(raw) == 0 {
			continue
		}
		path := filepath.Join(dir, h.Name+".json")
		if err := sess.WriteFile(path, string(raw), dryRun); err != nil {
			return err
		}
	}
	return sess.MaterializeNeutralHookScripts(hooks, target, emit.HookScriptsDir(target), dryRun)
}

// HookFile renders the native hook definition shared by project and user-level sync.
func HookFile(h spec.Entry) ([]byte, error) {
	return hookFileWithSession(nil, h)
}

func hookFileWithSession(sess *emit.Session, h spec.Entry) ([]byte, error) {
	entries, err := buildHookEntriesWithSession(sess, h)
	if err != nil {
		return nil, fmt.Errorf("kiro hook %s: %w", h.Name, err)
	}
	if len(entries) == 0 {
		return nil, nil
	}
	raw, err := emit.MarshalJSONIndent(hooksFile{Version: "v1", Hooks: entries})
	if err != nil {
		return nil, fmt.Errorf("kiro hook %s: %w", h.Name, err)
	}
	return append(raw, '\n'), nil
}

// buildHookEntries renders one hooks[] entry per action on h as a
// map[string]any: `name`, `trigger`, `action`, and the optional
// `matcher`/`timeout`/`enabled`/`description` fields agnostic-ai's spec
// already carries, plus additional native keys under `x-kiro` (e.g. `confirm`, the
// vendor's Stop-hook confirmation block, which has no agnostic-ai spec
// equivalent and so is only reachable this way). Every entry sharing
// this hook spec's command list also shares its `description` and
// `x-kiro` passthrough, since both live on the spec, not per-command.
// A native action needs no generic command and replaces the command
// list. Returns no entries when h has no event or no usable action.
func buildHookEntries(h spec.Entry) ([]map[string]any, error) {
	return buildHookEntriesWithSession(nil, h)
}

func buildHookEntriesWithSession(sess *emit.Session, h spec.Entry) ([]map[string]any, error) {
	trigger, _ := h.Meta["event"].(string)
	if trigger == "" {
		return nil, nil
	}
	actions, err := hookActions(sess, h)
	if err != nil {
		return nil, err
	}
	if len(actions) == 0 {
		return nil, nil
	}
	matcher := hookMatcher(sess.Notes(), h, trigger)
	timeout, hasTimeout := hookTimeout(h.Meta)
	description, _ := h.Meta["description"].(string)
	disabled, _ := h.Meta["disabled"].(bool)

	entries := make([]map[string]any, 0, len(actions))
	for i, action := range actions {
		name := h.Name
		if i > 0 {
			name = fmt.Sprintf("%s-%d", h.Name, i+1)
		}
		entry := map[string]any{
			"name":    name,
			"trigger": trigger,
			"action":  action,
		}
		var keys []string
		if matcher != nil {
			entry["matcher"] = matcher
		}
		if hasTimeout {
			entry["timeout"] = timeout
		}
		if disabled {
			// The vendor default (enabled) needs no explicit key,
			// mirroring the disabled/enabled convention this adapter
			// already uses for MCP entries.
			entry["enabled"] = false
		}
		if description != "" {
			entry["description"] = description
		}
		emit.MergeCustomTargetMeta(entry, &keys, h.Meta, target,
			"name", "trigger", "matcher", "action", "timeout", "enabled", "description")
		entries = append(entries, entry)
	}
	return entries, nil
}

// Zero disables Kiro's timeout, so invalid or absent values must stay
// distinguishable from a successfully parsed numeric or quoted zero.
func hookTimeout(meta map[string]any) (int, bool) {
	if value, ok := meta["timeout"].(string); ok {
		timeout, err := strconv.Atoi(strings.TrimSpace(value))
		return timeout, err == nil
	}
	return emit.IntField(meta, "timeout")
}

func hookActions(sess *emit.Session, h spec.Entry) ([]any, error) {
	if native, ok := h.Meta["x-kiro"].(map[string]any); ok {
		if raw, exists := native["action"]; exists {
			action, ok := raw.(map[string]any)
			if !ok {
				return nil, errors.New("x-kiro.action must be an object")
			}
			actionType, _ := action["type"].(string)
			var field string
			switch actionType {
			case "command":
				field = "command"
			case "agent":
				if event, _ := h.Meta["event"].(string); event == "PermissionRequest" || event == "permissionRequest" {
					return nil, fmt.Errorf("%s supports only command actions", event)
				}
				field = "prompt"
			default:
				return nil, fmt.Errorf("x-kiro.action.type %q must be command or agent", actionType)
			}
			value, ok := action[field].(string)
			if !ok || strings.TrimSpace(value) == "" {
				return nil, fmt.Errorf("x-kiro.action.%s must be a non-empty string for type %q", field, actionType)
			}
			if actionType == "command" {
				copy := make(map[string]any, len(action))
				maps.Copy(copy, action)
				copy["command"] = emit.RewriteNeutralHookPath(value, emit.HookScriptsDir(target))
				return []any{copy}, nil
			}
			return []any{action}, nil
		}
	}
	commands := emit.HookCommands(h.Meta["command"])
	actions := make([]any, 0, len(commands))
	for _, command := range commands {
		actions = append(actions, commandHookAction{Type: "command", Command: sess.ShellHookCommand(command, target, h.Meta)})
	}
	return actions, nil
}

var sessionTypes = map[string]bool{"main": true, "subagent": true, "workflow_step": true}

// hookMatcher returns the string matcher, or on SessionStart and
// SessionEnd the `{session_type: [...]}` object Kiro CLI 3.12.0 reads,
// and IDE 1.7.76 on SessionStart only, from the spec or from
// `x-kiro.matcher`. It returns nil for none.
func hookMatcher(notes *emit.Notes, h spec.Entry, trigger string) any {
	if s, ok := h.Meta["matcher"].(string); ok {
		if s == "" {
			return nil
		}
		return s
	}
	raw, ok := h.Meta["matcher"]
	if !ok {
		native, _ := h.Meta[emit.XPrefix+target].(map[string]any)
		raw, ok = native["matcher"]
	}
	if !ok || raw == nil {
		return nil
	}
	if s, isString := raw.(string); isString {
		if s == "" {
			return nil
		}
		return s
	}
	if !strings.EqualFold(trigger, "SessionStart") && !strings.EqualFold(trigger, "SessionEnd") {
		notes.Project(fmt.Sprintf("%s: hook %s matcher object is only written on SessionStart and SessionEnd, so no matcher is written", target, h.Name))
		return nil
	}
	obj, _ := raw.(map[string]any)
	list, _ := obj["session_type"].([]any)
	if len(obj) != 1 || len(list) == 0 {
		notes.Project(fmt.Sprintf("%s: hook %s matcher must be {session_type: [main, subagent, workflow_step]}, so no matcher is written", target, h.Name))
		return nil
	}
	types := make([]any, 0, len(list))
	for _, v := range list {
		name, _ := v.(string)
		if !sessionTypes[name] {
			notes.Project(fmt.Sprintf("%s: hook %s matcher session_type %v is not main, subagent or workflow_step, so no matcher is written", target, h.Name, v))
			return nil
		}
		types = append(types, name)
	}
	return map[string]any{"session_type": types}
}

// SessionMatcherJSON is the object matcher h writes, as JSON, or "" when
// h writes none.
func SessionMatcherJSON(h spec.Entry) string {
	trigger, _ := h.Meta["event"].(string)
	obj, ok := hookMatcher(emit.DiscardNotes, h, trigger).(map[string]any)
	if !ok {
		return ""
	}
	raw, err := json.Marshal(obj)
	if err != nil {
		return ""
	}
	return string(raw)
}
