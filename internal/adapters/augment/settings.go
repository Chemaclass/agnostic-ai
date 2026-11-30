package augment

import (
	"regexp"
	"slices"
	"strings"

	"github.com/chemaclass/agnostic-ai/internal/adapters/internal/emit"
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
func mergeSettingsDefaults(keys map[string]any, settings []spec.Entry, collectors ...*emit.Notes) {
	notes := emit.FirstNotes(collectors)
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
	level, _ := emit.SettingsEffort(settings, target).(string)
	return emit.SettingsModel(settings, target) != "" || slices.Contains(effortLevels, level)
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
func buildToolPermissions(settings []spec.Entry, collectors ...*emit.Notes) ([]any, int) {
	notes := emit.FirstNotes(collectors)
	var rules []any
	for _, entry := range settings {
		rules = append(rules, nativeRules(entry, notes)...)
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
				rules = append(rules, mapped)
			}
		}
	}
	return rules, len(dropped)
}

// nativeRules returns one settings spec's x-augment.toolPermissions
// entries: rules an author wrote in Augment's own shape, passed through
// untouched, the same deal x-augment.tools gets on an agent.
func nativeRules(entry spec.Entry, collectors ...*emit.Notes) []any {
	notes := emit.FirstNotes(collectors)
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
func noteSettingsGaps(droppedRules int, collectors ...*emit.Notes) {
	notes := emit.FirstNotes(collectors)
	notes.FieldNoOp(target, spec.KindSettings, "permissions", droppedRules, rulesUnmappableReason)
}
