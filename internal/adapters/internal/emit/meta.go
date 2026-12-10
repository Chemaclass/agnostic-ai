package emit

import (
	"maps"
	"slices"
	"strings"

	"github.com/chemaclass/agnostic-ai/internal/spec"
)

// XPrefix is the namespace for target-specific frontmatter extensions.
// Keys named `x-<target>` carry fields that only the named adapter
// consumes. Other adapters strip them on emit so the open contract stays
// portable.
const XPrefix = "x-"

// routingKeys are agnostic-ai-only frontmatter keys that steer which
// target receives a spec. They have no semantics inside the tool's
// consumer (Claude, Codex, etc.), so the adapter must strip them on
// emit; otherwise round-trip imports leak `target: claude` into hand-
// authored files that never declared it (#303).
var routingKeys = map[string]bool{
	"target":          true,
	"targets":         true,
	"target-exclude":  true,
	"targets-exclude": true,
	// A skill's extra workspaces decide where Cursor writes copies, not
	// what any SKILL.md says.
	"workspaces": true,
}

// collapsedKeys are the frontmatter keys that accept a per-target map
// as well as a plain scalar. ResolveMetaOrdered collapses each one to
// the value the named target should see, so every adapter downstream
// reads a scalar and needs no knowledge of the map form. Order is not
// significant: the keys resolve independently of each other.
var collapsedKeys = []string{"model", "effort"}

// TargetMapOmits reports whether meta sets key as a per-target map that
// leaves target without a value. It asks ResolveMeta, so it agrees with
// emission on `default`, on an `x-<target>` value, and on the
// `x-<target>: {<key>: null}` delete marker.
func TargetMapOmits(meta map[string]any, key, target string) bool {
	if !slices.Contains(collapsedKeys, key) {
		return false
	}
	if _, ok := meta[key].(map[string]any); !ok {
		return false
	}
	_, kept := DiscardNotes.ResolveMeta(meta, target)[key]
	return !kept
}

// StringSlice coerces a `[]any` of strings (YAML's default unmarshalled
// shape for list-of-strings) into `[]string`. Non-string elements and
// non-slice inputs return nil. Adapters use this to read `args`,
// `nickname_candidates`, etc. from spec frontmatter.
func StringSlice(v any) []string {
	raw, ok := v.([]any)
	if !ok {
		return nil
	}
	out := make([]string, 0, len(raw))
	for _, x := range raw {
		if s, ok := x.(string); ok {
			out = append(out, s)
		}
	}
	return out
}

// PathList reads a `paths` value (the Claude spelling: a scalar string
// or a list) as a list of globs. It returns nil when the value is
// absent, empty, or of another type, and drops non-string or empty list
// items.
func PathList(v any) []string {
	switch v := v.(type) {
	case string:
		if v == "" {
			return nil
		}
		return []string{v}
	case []string:
		return v
	case []any:
		out := make([]string, 0, len(v))
		for _, item := range v {
			if s, ok := item.(string); ok && s != "" {
				out = append(out, s)
			}
		}
		return out
	default:
		return nil
	}
}

// StringMap coerces a `map[string]any` of string values (YAML's default
// for a string-keyed string-valued map) into `map[string]string`.
// Non-string values are dropped; a non-map input returns nil. Adapters
// use this to read `env`, `headers`, etc. from spec frontmatter.
func StringMap(v any) map[string]string {
	raw, ok := v.(map[string]any)
	if !ok {
		return nil
	}
	out := make(map[string]string, len(raw))
	for k, x := range raw {
		if s, ok := x.(string); ok {
			out[k] = s
		}
	}
	return out
}

// IntField reads a meta key that yaml.v3 may have decoded as int, int64,
// or float64 depending on the source scalar, returning ok=false when the
// key is absent or holds a non-numeric value. Adapters use this instead
// of a bare type assertion so a plain-integer frontmatter value (e.g.
// `timeout: 5000`) is not silently dropped by an assertion to the wrong
// concrete type.
func IntField(meta map[string]any, key string) (int, bool) {
	switch v := meta[key].(type) {
	case int:
		return v, true
	case int64:
		return int(v), true
	case float64:
		return int(v), true
	}
	return 0, false
}

// TargetMetaSets reports whether `x-<target>` sets key to a non-nil
// value. A nil value is a delete marker, so it does not count.
func TargetMetaSets(meta map[string]any, target, key string) bool {
	x, _ := CustomTargetMeta(meta, target)
	_, ok := x[key]
	return ok
}

// CustomTargetMeta returns the entries under `x-<target>` that an adapter
// should emit verbatim, minus the keys it already handles itself (passed
// via exclude: fields it emits by hand or routes to another file). It
// returns the value map plus a sorted key order so emission stays
// deterministic across runs. Returns nil, nil when the `x-<target>` block
// is absent or empty.
//
// Adapters whose output surface only accepts a fixed key set (Codex
// SKILL.md, Gemini/OpenCode/Amp commands, Copilot instructions) use this
// to honor arbitrary author-declared keys without leaking shared
// top-level keys, so a plain spec stays valid while a target-scoped
// custom key still reaches its target. See #367.
func CustomTargetMeta(meta map[string]any, target string, exclude ...string) (map[string]any, []string) {
	x, ok := meta[XPrefix+target].(map[string]any)
	if !ok || len(x) == 0 {
		return nil, nil
	}
	skip := make(map[string]bool, len(exclude))
	for _, k := range exclude {
		skip[k] = true
	}
	out := make(map[string]any, len(x))
	keys := make([]string, 0, len(x))
	for k, v := range x {
		// nil mirrors the delete-marker convention (see ResolveMetaOrdered):
		// there is nothing to emit, so drop it rather than write a null.
		if skip[k] || v == nil {
			continue
		}
		out[k] = v
		keys = append(keys, k)
	}
	if len(keys) == 0 {
		return nil, nil
	}
	slices.Sort(keys)
	return out, keys
}

// MergeCustomTargetMeta appends the custom `x-<target>` keys onto an
// existing frontmatter map and its key-order slice, skipping `exclude`.
// It is the YAML-frontmatter counterpart to CustomTargetMeta for adapters
// that build a `map[string]any`; TOML adapters call CustomTargetMeta
// directly. See #367.
func MergeCustomTargetMeta(front map[string]any, keys *[]string, meta map[string]any, target string, exclude ...string) {
	cm, ck := CustomTargetMeta(meta, target, exclude...)
	for _, k := range ck {
		front[k] = cm[k]
		*keys = append(*keys, k)
	}
}

// ResolveMeta returns a copy of meta with target-specific keys flattened
// for the named target and `x-*` keys for other targets dropped.
//
// Example: meta = {name: r1, x-claude: {allowed-tools: [Read]}, x-cursor: {globs: "src/**"}}
//
//	ResolveMeta(meta, "claude") -> {name: r1, allowed-tools: [Read]}
//	ResolveMeta(meta, "cursor") -> {name: r1, globs: "src/**"}
//	ResolveMeta(meta, "gemini") -> {name: r1}
//
// Adapter-owned keys overwrite top-level keys with the same name.
func ResolveMeta(meta map[string]any, target string) map[string]any {
	return (*Notes)(nil).ResolveMeta(meta, target)
}

func (notes *Notes) ResolveMeta(meta map[string]any, target string) map[string]any {
	out, _ := resolveMetaOrdered(meta, nil, target, notes)
	return out
}

// ResolveMetaOrdered is ResolveMeta with a source key-order hint.
// Returns the resolved map and the ordered keys derived by walking
// `keys` first (skipping `x-*` entries that get flattened), then
// appending unhinted top-level keys in alphabetical order, then any
// keys nested under `x-<target>` that did not already appear.
//
// Callers that loaded the spec from disk should pass `entry.MetaKeys`
// so the emitted frontmatter preserves the author's intent. Callers
// that built `meta` programmatically pass nil and get alphabetical
// order (deterministic across runs).
func ResolveMetaOrdered(meta map[string]any, keys []string, target string) (map[string]any, []string) {
	return (*Notes)(nil).ResolveMetaOrdered(meta, keys, target)
}

func (notes *Notes) ResolveMetaOrdered(meta map[string]any, keys []string, target string) (map[string]any, []string) {
	return resolveMetaOrdered(meta, keys, target, notes)
}

func resolveMetaOrdered(meta map[string]any, keys []string, target string, n *Notes) (map[string]any, []string) {
	if len(meta) == 0 {
		return meta, keys
	}
	out := make(map[string]any, len(meta))
	outKeys := make([]string, 0, len(meta))
	appendKV := func(k string, v any) {
		if _, exists := out[k]; !exists {
			outKeys = append(outKeys, k)
		}
		out[k] = v
	}
	for _, k := range keys {
		if strings.HasPrefix(k, XPrefix) || routingKeys[k] {
			continue
		}
		if v, ok := meta[k]; ok {
			appendKV(k, v)
		}
	}
	// Sort unhinted keys so repeated syncs produce the same bytes.
	unhinted := make([]string, 0, len(meta)-len(out))
	for k := range meta {
		if _, emitted := out[k]; emitted || strings.HasPrefix(k, XPrefix) || routingKeys[k] {
			continue
		}
		unhinted = append(unhinted, k)
	}
	slices.Sort(unhinted)
	for _, k := range unhinted {
		appendKV(k, meta[k])
	}
	if nested, ok := meta[XPrefix+target].(map[string]any); ok {
		// Same reason: iterate the x-<target> keys in sorted order so the
		// keys it introduces emit deterministically.
		nestedKeys := slices.Sorted(maps.Keys(nested))
		for _, nk := range nestedKeys {
			nv := nested[nk]
			if nv == nil {
				// nil under x-<target> is a delete marker: drop the key
				// entirely so the per-target emit reproduces the source
				// of truth (e.g. a codex agent that never had `model:`
				// must not inherit claude's `model: haiku`). See #304.
				removeKey(out, &outKeys, nk)
				continue
			}
			appendKV(nk, nv)
		}
	}
	for _, k := range collapsedKeys {
		collapseTargetMap(out, &outKeys, k, target)
	}
	if !literalTargetModel(meta, target) {
		resolveModelAlias(out, target, n)
	}
	return out, outKeys
}

// collapseTargetMap resolves a per-target map under key down to the
// single scalar the named target should use. A bare scalar value is
// left untouched, so the simple case keeps working. A map form picks
// `<key>.<target>` first, then `<key>.default`; if neither matches the
// key is removed so the target inherits nothing (mirrors the #304
// delete-marker behavior). A non-scalar under the target's own key
// (a nested map, a list, a null) falls through to `default` the same
// way an absent key does. Values overwritten by `x-<target>.<key>`
// arrive here already collapsed and pass through unchanged.
//
//	model: gpt-4o                             -> gpt-4o (every target)
//	model: {claude: opus, default: gpt-4o}    -> opus for claude, gpt-4o for codex
//	model: {claude: opus}                     -> opus for claude, dropped for codex
//	effort: 8000                              -> 8000 (every target)
//	effort: {claude: xhigh, qoder: 8000}      -> xhigh for claude, the int 8000 for qoder
//
// The scalar set is the four shapes yaml.v3 decodes a plain frontmatter
// scalar into, so Qoder's integer effort budget survives the pick as an
// int rather than being dropped as "not a string". See IntField.
func collapseTargetMap(out map[string]any, keys *[]string, key, target string) {
	m, ok := out[key].(map[string]any)
	if !ok {
		return
	}
	pick := func(k string) (any, bool) {
		switch v := m[k].(type) {
		case string, int, int64, float64:
			return v, true
		}
		return nil, false
	}
	if v, ok := pick(target); ok {
		out[key] = v
		return
	}
	if v, ok := pick("default"); ok {
		out[key] = v
		return
	}
	removeKey(out, keys, key)
}

// removeKey strips key from both the resolved map and the ordered keys
// slice so a downstream renderer emits neither a value nor a position
// for it. Used by ResolveMetaOrdered to honor nil delete markers under
// `x-<target>`.
func removeKey(out map[string]any, keys *[]string, key string) {
	delete(out, key)
	for i, k := range *keys {
		if k == key {
			*keys = append((*keys)[:i], (*keys)[i+1:]...)
			return
		}
	}
}

// RuleAlwaysApplies resolves a rule's alwaysApply from its resolved meta:
// the value the spec sets, or, when unset, true only for a rule whose
// globs match every file or are absent. A rule that names narrower globs
// loads on matching files, as Claude Code scopes it, so every tool with
// an activation field agrees (#1597). A catch-all stays always-on, as
// import reads it, so the rule round-trips.
func RuleAlwaysApplies(m map[string]any) bool {
	if v, ok := m["alwaysApply"].(bool); ok {
		return v
	}
	return spec.IsCatchAllGlobs(spec.JoinGlobs(m["globs"]))
}

// PickKeys returns the entries of meta whose keys are in allowed. An empty
// string value is left out, so an unset field stays absent.
func PickKeys(meta map[string]any, allowed []string) map[string]any {
	out := make(map[string]any, len(allowed))
	for _, k := range allowed {
		v, ok := meta[k]
		if !ok {
			continue
		}
		if s, isStr := v.(string); isStr && s == "" {
			continue
		}
		out[k] = v
	}
	return out
}

// ToolNames reads an agent's `tools` or `disallowedTools`: a list of
// names, or the comma-separated text Claude Code writes, such as
// `tools: Read, Grep`. Reading that text as a list only dropped the
// restriction for every tool that translates the names, so the agent
// got every tool. The single word `all` or `*` names no tool: it asks
// for all of them.
func ToolNames(v any) []string {
	if text, ok := v.(string); ok {
		// One word that asks for every tool is not a restriction.
		if word := strings.TrimSpace(text); word == "all" || word == "*" {
			return nil
		}
		return slices.DeleteFunc(spec.SplitToolList(text), func(name string) bool { return strings.TrimSpace(name) == "" })
	}
	return StringSlice(v)
}
