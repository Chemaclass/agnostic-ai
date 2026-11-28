package spec

import "testing"

// A blank line above the opening `---` turned the frontmatter into body
// text: a scoped rule then applied everywhere, with no finding.
func TestParseMarkdownBytes_ReadsFrontmatterBelowBlankLines(t *testing.T) {
	t.Parallel()
	for _, lead := range []string{"\n", "\n\n", "\r\n"} {
		entry, err := ParseMarkdownBytes(KindRule, []byte(lead+"---\ndescription: Go style\nglobs: \"*.go\"\n---\nUse gofmt.\n"))
		if err != nil {
			t.Fatal(err)
		}
		if entry.Meta["globs"] != "*.go" || entry.Body != "Use gofmt.\n" {
			t.Errorf("lead %q: meta = %#v, body = %q", lead, entry.Meta, entry.Body)
		}
	}
	plain, err := ParseMarkdownBytes(KindRule, []byte("\nJust text.\n"))
	if err != nil || plain.Body != "\nJust text.\n" {
		t.Errorf("a body without frontmatter changed: %q, %v", plain.Body, err)
	}
}
