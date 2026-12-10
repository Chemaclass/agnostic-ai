package spec

import (
	"path/filepath"
	"reflect"
	"slices"
	"testing"
)

func TestIncludeRefs_WritesNativeSeparatorsWithSlashes(t *testing.T) {
	body := "intro\n@" + filepath.FromSlash("apps/web/README.md") + "\n@docs/./guide.md\n"

	got := IncludeRefs(body)

	want := []string{"apps/web/README.md", "docs/guide.md"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("IncludeRefs = %q, want %q", got, want)
	}
}

func TestIncludeRefs_SkipsOnlyRealFences(t *testing.T) {
	cases := []struct {
		name string
		body string
		want []string
	}{
		{"inline code span", "```example```\n@docs/guide.md\n", []string{"docs/guide.md"}},
		{"backtick in fence info", "```a`b\n[x](missing.md)\n@missing.md\n", []string{"missing.md"}},
		{"fenced line", "```md\n@docs/example.md\n```\n@docs/guide.md\n", []string{"docs/guide.md"}},
		{"closer with text", "```\n@docs/a.md\n``` not a closer\n@docs/b.md\n```\n@docs/guide.md\n", []string{"docs/guide.md"}},
		{"tilde info with backtick", "~~~ `sh`\n@docs/example.md\n~~~\n@docs/guide.md\n", []string{"docs/guide.md"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := IncludeRefs(tc.body)

			if !slices.Equal(got, tc.want) {
				t.Errorf("IncludeRefs = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestStripFrontmatter_UsesTheSpecBody(t *testing.T) {
	for _, tt := range []struct {
		name, input, body string
	}{
		{"valid header", "\U0000FEFF\r\n---\r\nname: review\r\n---\r\n@body.md\r\n", "@body.md\n"},
		{"Markdown opening block", "---\n# Heading\n---\n@body.md\n", "---\n# Heading\n---\n@body.md\n"},
		{"malformed YAML", "---\nname: [review\n---\n@body.md\n", "@body.md\n"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if body := StripFrontmatter(tt.input); body != tt.body {
				t.Errorf("body = %q, want %q", body, tt.body)
			}
		})
	}
}
