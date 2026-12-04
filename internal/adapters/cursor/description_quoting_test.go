package cursor

import (
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"

	"github.com/chemaclass/agnostic-ai/internal/spec"
)

// A description is free text, so one that reads as YAML syntax is
// quoted. Written bare it made the frontmatter invalid or changed its
// meaning, and Cursor then ignored the file's fields.
func TestCommand_QuotesADescriptionYAMLWouldMisread(t *testing.T) {
	t.Parallel()
	for _, description := range []string{
		"Run: it's the release step",
		"- starts like a list item",
		"# starts like a comment",
		"yes",
		"[draft] review notes",
		"Review the diff",
	} {
		out := command(spec.Entry{Name: "x", Meta: map[string]any{"description": description}, Body: "Body.\n"})
		front, _, _ := strings.Cut(strings.TrimPrefix(out, "---\n"), "\n---\n")
		var meta map[string]any
		if err := yaml.Unmarshal([]byte(front), &meta); err != nil {
			t.Errorf("description %q: frontmatter does not parse: %v\n%s", description, err, front)
			continue
		}
		if got := meta["description"]; got != description {
			t.Errorf("description %q reads back as %#v\n%s", description, got, front)
		}
	}
	plain := command(spec.Entry{Name: "x", Meta: map[string]any{"description": "Review the diff"}, Body: "Body.\n"})
	if !strings.Contains(plain, "description: Review the diff\n") {
		t.Errorf("a plain description gained quotes:\n%s", plain)
	}
}
