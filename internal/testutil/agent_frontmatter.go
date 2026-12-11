package testutil

import (
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"
)

func ParseAgentFrontmatter(t *testing.T, doc string) map[string]any {
	t.Helper()
	rest, ok := strings.CutPrefix(doc, "---\n")
	if !ok {
		t.Fatalf("no frontmatter:\n%s", doc)
	}
	front, _, ok := strings.Cut(rest, "\n---")
	if !ok {
		t.Fatalf("unterminated frontmatter:\n%s", doc)
	}
	fm := map[string]any{}
	if err := yaml.Unmarshal([]byte(front), &fm); err != nil {
		t.Fatal(err)
	}
	return fm
}
