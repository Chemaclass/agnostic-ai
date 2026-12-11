package augment

import (
	"encoding/json"
	"errors"
	"regexp"
	"slices"
	"strings"

	"github.com/chemaclass/agnostic-ai/internal/adapters/internal/emit"
	"github.com/chemaclass/agnostic-ai/internal/jsonvalue"
	"github.com/chemaclass/agnostic-ai/internal/spec"
)

// toolPermissionsKey is the settings.json key holding the rule array.
const toolPermissionsKey = "toolPermissions"

// mcpToolNameLimit is the length Augment truncates an MCP tool name to:
// "Truncated to 64 characters if longer". A composed name past it would
// never match the tool it was written for.
const mcpToolNameLimit = 64

// nativePermissionType maps each portable list onto Augment's
// permission type. `ask-user` asks before the call, and denies it when
// there is no interactive UI; Auggie 0.37.1 and 1.x both read it.
var nativePermissionType = map[string]string{"deny": "deny", "ask": "ask-user", "allow": "allow"}

// rulesUnmappableReason explains, in the flushed coverage note, why
// some rules did not reach the file. Augment gates `read`, `edit`,
// `write`, and `web-fetch` as whole tools with no path or URL matcher
// of their own, so flattening `Read(src/**)` onto `read` would widen it
// into every file on disk.
const rulesUnmappableReason = "rule(s) scoping a path or URL have no Augment matcher (only terminal takes one, shellInputRegex), so flattening them would widen the rule; set x-augment.toolPermissions for those"

// effortLevels are the values Auggie 1.x lists for defaultThinkingLevel.
var effortLevels = []string{"off", "minimal", "low", "medium", "high", "xhigh"}

// SettingsEffortLevels lists the values defaultThinkingLevel accepts.
func (Adapter) SettingsEffortLevels() []string { return effortLevels }

// mergeSettingsDefaults writes the portable model and effort as Auggie
// 1.x's defaultModel and defaultThinkingLevel. Auggie 0.x drops both
// unknown keys and still loads the rest of the file.
func mergeSettingsDefaults(keys map[string]any, settings []spec.Entry, notes *emit.Notes) {
	if model := notes.SettingsModel(settings, target); model != "" {
		keys["defaultModel"] = model
	}
	if level := notes.SettingsEffortLevel(settings, target, effortLevels); level != "" {
		keys["defaultThinkingLevel"] = level
	}
}

// hasSettingsDefaults reports whether mergeSettingsDefaults writes a
// key, without raising its coverage note.
func hasSettingsDefaults(settings []spec.Entry) bool {
	level, _ := emit.DiscardNotes.SettingsEffort(settings, target).(string)
	return emit.DiscardNotes.SettingsModel(settings, target) != "" || slices.Contains(effortLevels, level)
}

// buildToolPermissions renders the portable deny, ask, and allow lists
// as Augment's ordered rule array, and reports how many settings specs
// carried at least one rule with no Augment form.
//
// Order is load-bearing: "Rules are evaluated in order from top to
// bottom" and "The first matching rule determines the permission", so
// deny rules come first, then ask rules, then allow rules, or a broad
// allow shadows a narrow deny or ask. An explicit `x-augment.toolPermissions` array comes first of
// all, ahead of anything translated, so a native rule an author wrote
// directly is never shadowed by a generated one. Specs layer in source
// order and a repeated rule emits once, matching how the same lists
// already merge for every other target with this surface.
//
// Every rule's `permission` is an object with a `type` field. The
// vendor is explicit that the bare-string form is malformed: "A rule
// with a bare-string permission is malformed and is dropped"
// (docs.augmentcode.com/cli/permissions).
func buildToolPermissions(settings []spec.Entry, notes *emit.Notes) ([]any, int) {
	rules := settingsNativeRules(settings, notes)
	retained := map[string]bool{}
	for _, rule := range rules {
		if body, err := json.Marshal(rule); err == nil {
			retained[string(body)] = true
		}
	}
	dropped := map[int]bool{}
	seen := map[string]bool{}
	for _, list := range []string{"deny", "ask", "allow"} {
		for i, entry := range settings {
			permissions, _ := entry.Meta["permissions"].(map[string]any)
			for _, rule := range emit.StringSlice(permissions[list]) {
				if seen[list+"\x00"+rule] {
					continue
				}
				seen[list+"\x00"+rule] = true
				mapped, ok := augmentRule(rule, nativePermissionType[list])
				if !ok {
					dropped[i] = true
					continue
				}
				// Imported native policies can already contain rules from other specs.
				if len(retained) > 0 {
					if body, err := json.Marshal(mapped); err == nil && retained[string(body)] {
						continue
					}
				}
				rules = append(rules, mapped)
			}
		}
	}
	return rules, len(dropped)
}

var errImportedPermissionOrder = errors.New("stored toolPermissions conflict with rules in another settings spec")

// ImportToolPermissions preserves the stored order with the current settings
// layers. It keeps reproducible portable rules and adds the shortest native
// fragment needed to carry the rest.
func ImportToolPermissions(stored []any, before, after []spec.Entry) (map[string][]string, []any, error) {
	if stored == nil {
		return nil, nil, nil
	}
	settings := make([]spec.Entry, len(before)+1+len(after))
	for i, entry := range before {
		settings[i] = entry.NativePermissionsFor(target)
	}
	for i, entry := range after {
		settings[len(before)+1+i] = entry.NativePermissionsFor(target)
	}
	otherRules, _ := buildToolPermissions(settings, emit.DiscardNotes)
	render := func(meta map[string]any) []any {
		settings[len(before)] = spec.Entry{Kind: spec.KindSettings, Meta: meta}
		rules, _ := buildToolPermissions(settings, emit.DiscardNotes)
		return rules
	}
	portable, mixed := portableProjection(stored)
	remaining := unownedPortableRules(portable, otherRules)
	projected := otherRules
	if len(remaining) > 0 {
		projected = render(map[string]any{"permissions": remaining})
	}
	if portable != nil && slices.EqualFunc(stored, projected, jsonvalue.SameSetting) {
		if len(remaining) == 0 {
			return nil, stored[:0], nil
		}
		return permissionLists(remaining), nil, nil
	}

	first := settingsNativeRules(before, emit.DiscardNotes)
	last := settingsNativeRules(after, emit.DiscardNotes)
	existing := len(first) + len(last)
	if len(stored) < existing || !slices.EqualFunc(stored[:len(first)], first, jsonvalue.SameSetting) {
		return nil, nil, errImportedPermissionOrder
	}
	findFragment := func(permissions map[string]any, ruleCount int) ([]any, bool) {
		end := len(stored) - len(last)
		start := max(len(first), end-(ruleCount-existing))
		for boundary := start; boundary <= end; boundary++ {
			if !slices.EqualFunc(stored[boundary:boundary+len(last)], last, jsonvalue.SameSetting) {
				continue
			}
			fragment := stored[len(first):boundary]
			meta := map[string]any{
				"permissions": permissions,
				"x-augment":   map[string]any{toolPermissionsKey: fragment},
			}
			if slices.EqualFunc(stored, render(meta), jsonvalue.SameSetting) {
				return fragment, true
			}
		}
		return nil, false
	}
	if mixed && len(remaining) > 0 {
		if fragment, ok := findFragment(remaining, len(projected)); ok {
			return permissionLists(remaining), fragment, nil
		}
	}
	if fragment, ok := findFragment(nil, len(otherRules)); ok {
		return nil, fragment, nil
	}
	return nil, nil, errImportedPermissionOrder
}

var portableTools = map[string]string{
	"read": "Read", "edit": "Edit", "write": "Write",
	"terminal": "Bash", "web-fetch": "WebFetch", "web-search": "WebSearch",
}

func portableProjection(entries []any) (map[string][]string, bool) {
	actions := []string{"deny", "ask-user", "allow"}
	lists := []string{"deny", "ask", "allow"}
	projected := map[string][]string{}
	seen := map[string]bool{}
	last := 0
	var scopedShell bool
	for _, raw := range entries {
		entry, _ := raw.(map[string]any)
		tool, _ := entry["toolName"].(string)
		portable := portableTools[tool]
		permission, _ := entry["permission"].(map[string]any)
		action, _ := permission["type"].(string)
		index := slices.Index(actions, action)
		if len(permission) != 1 || portable == "" || index < last {
			return nil, false
		}
		last = index
		if matcher, _ := entry["shellInputRegex"].(string); len(entry) == 3 && tool == "terminal" && matcher != "" {
			scopedShell = true
			continue
		}
		if len(entry) != 2 || seen[tool] {
			return nil, false
		}
		list := lists[index]
		projected[list] = append(projected[list], portable)
		seen[tool] = true
	}
	if scopedShell {
		// A whole-shell rule can depend on an earlier native matcher.
		for list, rules := range projected {
			projected[list] = slices.DeleteFunc(rules, func(rule string) bool { return rule == "Bash" })
		}
	}
	return projected, scopedShell
}

func permissionLists(permissions map[string]any) map[string][]string {
	lists := make(map[string][]string, len(permissions))
	for list, rules := range permissions {
		lists[list] = emit.StringSlice(rules)
	}
	return lists
}

func unownedPortableRules(portable map[string][]string, existing []any) map[string]any {
	remaining := map[string]any{}
	for list, rules := range portable {
		var needed []any
		for _, rule := range rules {
			mapped, ok := augmentRule(rule, nativePermissionType[list])
			if !ok || slices.ContainsFunc(existing, func(entry any) bool { return jsonvalue.SameSetting(entry, mapped) }) {
				continue
			}
			needed = append(needed, rule)
		}
		if len(needed) > 0 {
			remaining[list] = needed
		}
	}
	return remaining
}

func settingsNativeRules(settings []spec.Entry, notes *emit.Notes) []any {
	var rules []any
	for _, entry := range settings {
		rules = append(rules, nativeRules(entry, notes)...)
	}
	return rules
}

// nativeRules returns one settings spec's x-augment.toolPermissions
// entries: rules an author wrote in Augment's own shape, passed through
// untouched, the same deal x-augment.tools gets on an agent.
func nativeRules(entry spec.Entry, notes *emit.Notes) []any {
	return notes.SettingsCustomList(entry, target, toolPermissionsKey)
}

// augmentRule translates one agnostic-ai permission rule into an
// Augment rule object, reporting false for anything with no form there
// rather than guessing one:
//
//	Read/Edit/Write/Bash/... -> {toolName: read|edit|write|terminal|...}
//	Bash(prefix:*)           -> terminal, shellInputRegex ^prefix
//	Bash(command)            -> terminal, shellInputRegex ^command$
//	mcp__server__tool        -> {toolName: tool_server}
//
// `terminal` is the 0.x shell name. Auggie 1.2.x still matches it
// against `bash` (its alias table groups the two), so one rule serves
// both versions.
//
// A path- or URL-scoped rule has no entry. Augment gates `read`,
// `edit`, `write`, and `web-fetch` as whole tools, so `Read(src/**)`
// would have to become an unrestricted `read` to fit, which grants far
// more than the author asked for.
func augmentRule(rule, permissionType string) (map[string]any, bool) {
	permission := map[string]any{"type": permissionType}
	if name, ok := mcpToolName(rule); ok {
		return map[string]any{"toolName": name, "permission": permission}, true
	}
	if scope, arg, ok := spec.SplitPermissionRule(rule); ok {
		if scope != "Bash" {
			return nil, false
		}
		regex := "^" + regexp.QuoteMeta(arg) + "$"
		if prefix, isPrefixRule := strings.CutSuffix(arg, ":*"); isPrefixRule {
			if prefix == "" {
				return nil, false
			}
			regex = "^" + regexp.QuoteMeta(prefix)
		}
		return map[string]any{
			"toolName":        "terminal",
			"shellInputRegex": regex,
			"permission":      permission,
		}, true
	}
	name, ok := emit.CapabilityTool(toolCapabilities, rule, true)
	if !ok {
		return nil, false
	}
	return map[string]any{"toolName": name, "permission": permission}, true
}

// mcpToolName rewrites `mcp__<server>__<tool>` into the
// `{tool-name}_{server-name}` spelling Augment matches MCP tools by,
// example `query_database-mcp`. A wildcard rule (`mcp__github__*`,
// `mcp__*`) names no single tool and Augment documents no wildcard, so
// it is not one.
func mcpToolName(rule string) (string, bool) {
	server, tool, ok := spec.SplitMCPPermissionRule(rule)
	if !ok || strings.Contains(rule, "*") {
		return "", false
	}
	name := tool + "_" + server
	if len(name) > mcpToolNameLimit {
		name = name[:mcpToolNameLimit]
	}
	return name, true
}

// noteSettingsGaps records the settings specs whose rules have no
// Augment matcher.
func noteSettingsGaps(droppedRules int, notes *emit.Notes) {
	notes.FieldNoOp(target, spec.KindSettings, "permissions", droppedRules, rulesUnmappableReason)
}
