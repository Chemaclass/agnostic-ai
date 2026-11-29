package cli

import (
	"fmt"
	"maps"
	"slices"

	"github.com/chemaclass/agnostic-ai/internal/spec"
)

// textFields are the frontmatter fields every tool reads as one line of
// text, per spec kind.
var textFields = map[spec.Kind][]string{
	spec.KindAgent:   {"description", "model"},
	spec.KindSkill:   {"description"},
	spec.KindCommand: {"description"},
	spec.KindRule:    {"description"},
}

// toolListFields are the agent fields that hold tool names: one name as
// text, or a list of them.
var toolListFields = []string{"tools", "disallowedTools"}

// lintWrongKindFields flags a field that holds the wrong kind of value
// (LINT069, warning): a description that is not text, a model that is
// neither text nor a per-tool map, or a tool list with an entry that is
// not a name. Sync copies the value into each
// tool's file as written, where the tool ignores it or skips the file.
func lintWrongKindFields(entries []spec.Entry) []lintFinding {
	var out []lintFinding
	add := func(e spec.Entry, message string) {
		out = append(out, lintFinding{Code: "LINT069", Severity: lintWarn, Path: e.Path, Message: message})
	}
	for _, e := range entries {
		for _, field := range textFields[e.Kind] {
			kind := wrongValueKind(e.Meta[field])
			if byTool, ok := e.Meta[field].(map[string]any); ok && field == "model" {
				// A model may be a map with one entry per tool. Each
				// entry is then read as text.
				for _, tool := range slices.Sorted(maps.Keys(byTool)) {
					if inner := wrongValueKind(byTool[tool]); inner != "" && inner != "empty" {
						add(e, fmt.Sprintf("`model.%s:` is %s, but tools read it as text; write it as one line of text", tool, inner))
					}
				}
				continue
			}
			if kind != "" && kind != "empty" {
				add(e, fmt.Sprintf("`%s:` is %s, but tools read it as text; write it as one line of text", field, kind))
			}
		}
		if e.Kind != spec.KindAgent {
			continue
		}
		for _, field := range toolListFields {
			switch value := e.Meta[field].(type) {
			case nil, string:
			case []any:
				for _, item := range value {
					if _, text := item.(string); !text {
						add(e, fmt.Sprintf("`%s:` holds an entry that is %s, but each entry is a tool name; write a list of names", field, entryKind(item)))
						break
					}
				}
			default:
				add(e, fmt.Sprintf("`%s:` is %s, but it takes a list of tool names", field, wrongValueKind(value)))
			}
		}
	}
	return out
}

// entryKind is wrongValueKind for a list entry, where nothing is "not
// set": a null entry is named as such.
func entryKind(item any) string {
	if item == nil {
		return "empty"
	}
	return wrongValueKind(item)
}
