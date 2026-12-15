package importer

import (
	"strings"
	"testing"
)

func TestImportGrok_SkillMarkdownBodyDoesNotBecomeMetadata(t *testing.T) {
	for _, tc := range []struct{ name, header, body string }{
		{"no header", "", "# Review\n\nExample: api_key: synthetic-private-value\n"},
		{"valid header", "---\nname: review\ndescription: Review changes\n---\n", "Example: api_key: synthetic-private-value\n"},
		{"body divider", "", "# Review\n\n---\n\nExample: extra: [\n"},
		{"indented header", " \n---\nname: review\ndescription: Review changes\n---\n", "Review changes.\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := importGrokSkillName([]byte(tc.header + tc.body))
			if err != nil {
				t.Errorf("ordinary skill body rejected: %v", err)
			}
			if !strings.HasSuffix(string(got), tc.body) {
				t.Error("skill body changed")
			}
		})
	}
}
