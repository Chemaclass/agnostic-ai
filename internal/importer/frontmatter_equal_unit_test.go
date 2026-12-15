package importer

import (
	"testing"
)

func TestSameSpecMarkdown_KeepsMarkdownBetweenDividersInTheBody(t *testing.T) {
	existing := []byte("\U0000FEFF---\n# Heading\n---\nBody\n")
	imported := []byte("---\n---\nBody\n")
	if sameSpecMarkdown(existing, imported) {
		t.Error("a Markdown heading changed the body")
	}
}

func TestRewriteSpecFrontmatter_PreservesOpener(t *testing.T) {
	for _, tc := range []struct{ name, input, want string }{
		{"spaced opener", "---  \r\nname: build\r\n---\r\nBody\r\n", "---  \r\nname: test\r\n---\r\nBody\r\n"},
		{"empty header", "---\n---\nBody\n", "---\nname: test\n---\nBody\n"},
		{"inline opener", "---name: build\n---\nBody\n", "---name: test\n---\nBody\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := rewriteSpecFrontmatter([]byte(tc.input), func(string) string { return "name: test" })
			if string(got) != tc.want {
				t.Errorf("edited file = %q, want %q", got, tc.want)
			}
		})
	}
}
