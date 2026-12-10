package textedit

import (
	"reflect"
	"testing"
)

// Cursor writes globs without quotes, which is no valid YAML when a
// pattern starts with `*`, `{`, `[` or `!`. Losing the frontmatter
// turned a scoped rule into text that applies nowhere.
func TestSplitMdcFrontmatter_ReadsValuesYAMLRefuses(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		in   string
		want map[string]any
	}{
		"star glob":       {"globs: *.md", map[string]any{"globs": "*.md"}},
		"glob list":       {"globs: *.ts, *.tsx", map[string]any{"globs": "*.ts, *.tsx"}},
		"deep glob":       {"globs: **/*.ts", map[string]any{"globs": "**/*.ts"}},
		"brace glob":      {"globs: {a,b}/**", map[string]any{"globs": "{a,b}/**"}},
		"class glob":      {"globs: [a-z]*.ts", map[string]any{"globs": "[a-z]*.ts"}},
		"negated glob":    {"globs: !dist/**", map[string]any{"globs": "!dist/**"}},
		"colon in text":   {"description: Use when: the user says \"hi\"", map[string]any{"description": "Use when: the user says \"hi\""}},
		"at sign":         {"description: @team rule", map[string]any{"description": "@team rule"}},
		"valid stays":     {"description: plain\nglobs: src/**/*.go\nalwaysApply: false", map[string]any{"description": "plain", "globs": "src/**/*.go", "alwaysApply": false}},
		"list stays":      {"globs: [\"*.ts\", \"*.tsx\"]", map[string]any{"globs": []any{"*.ts", "*.tsx"}}},
		"block stays":     {"globs:\n  - a/**\n  - b/**", map[string]any{"globs": []any{"a/**", "b/**"}}},
		"quoted stays":    {"description: \"a: b\"", map[string]any{"description": "a: b"}},
		"folded stays":    {"description: one\n  two", map[string]any{"description": "one two"}},
		"empty stays":     {"globs:\nalwaysApply: true", map[string]any{"globs": nil, "alwaysApply": true}},
		"mixed":           {"description: plain\nglobs: *.md\nalwaysApply: false", map[string]any{"description": "plain", "globs": "*.md", "alwaysApply": false}},
		"carriage return": {"globs: *.md\r\nalwaysApply: false\r", map[string]any{"globs": "*.md", "alwaysApply": false}},
	} {
		meta, body := SplitMdcFrontmatter([]byte("---\n" + tc.in + "\n---\nbody\n"))
		if !reflect.DeepEqual(meta, tc.want) {
			t.Errorf("%s: meta = %#v, want %#v", name, meta, tc.want)
		}
		if body != "body\n" {
			t.Errorf("%s: body = %q", name, body)
		}
	}
}

func TestFrontmatterNode_PreservesNativeOpeningDelimiter(t *testing.T) {
	data := []byte("\U0000FEFF---\nname: review\n---\nBody\n")
	if _, _, ok := FrontmatterNode(data); ok {
		t.Error("the native reader accepted a header its metadata checks do not read")
	}
	mapping, _, ok := SpecFrontmatterNode(data)
	if !ok || MappingValue(mapping, "name") == nil {
		t.Error("the spec reader did not find the header")
	}
}
