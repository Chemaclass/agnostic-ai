package spec

import "testing"

// A byte order mark in front of the frontmatter does not turn the whole
// file into body text.
func TestParseMarkdownBytes_ReadsFrontmatterBehindAByteOrderMark(t *testing.T) {
	t.Parallel()
	entry, err := ParseMarkdownBytes(KindAgent, []byte("\U0000FEFF---\r\nname: reviewer\r\n---\r\nReview the diff.\r\n"))
	if err != nil {
		t.Fatal(err)
	}
	if entry.Name != "reviewer" || entry.Body != "Review the diff.\n" {
		t.Errorf("name = %q, body = %q", entry.Name, entry.Body)
	}
	plain, err := ParseMarkdownBytes(KindRule, []byte("\U0000FEFFKeep tests fast.\n"))
	if err != nil {
		t.Fatal(err)
	}
	if plain.Body != "Keep tests fast.\n" {
		t.Errorf("body = %q", plain.Body)
	}
}
