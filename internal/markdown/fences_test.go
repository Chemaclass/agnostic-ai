package markdown

import (
	"strings"
	"testing"
)

func TestFences_ClassifiesLines(t *testing.T) {
	for _, tc := range []struct {
		name, text string
		want       []FenceLineKind
	}{
		{"backtick in info", "```a`b\ntext", []FenceLineKind{FenceOutside, FenceOutside}},
		{"tilde fence holds backticks", "~~~ `lang`\n```\ntext\n~~~\ntext", []FenceLineKind{FenceOpen, FenceContent, FenceContent, FenceClose, FenceOutside}},
		{"shorter closer", "````\n```\ntext\n`````\ntext", []FenceLineKind{FenceOpen, FenceContent, FenceContent, FenceClose, FenceOutside}},
		{"indented lines", "    ```\n\t```\n   ```\n    ```\n  \t```\n   ``` \t\ntext", []FenceLineKind{FenceOutside, FenceOutside, FenceOpen, FenceContent, FenceContent, FenceClose, FenceOutside}},
		{"closer with text", "```\n``` text\n```\ntext", []FenceLineKind{FenceOpen, FenceContent, FenceClose, FenceOutside}},
		{"unclosed", "~~~\ntext\n```\ntext", []FenceLineKind{FenceOpen, FenceContent, FenceContent, FenceContent}},
		{"CRLF", "~~~lang\r\ntext\r\n~~~ \r\ntext", []FenceLineKind{FenceOpen, FenceContent, FenceClose, FenceOutside}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var fences Fences
			for i, line := range strings.Split(tc.text, "\n") {
				if got := fences.Scan(line).Kind; got != tc.want[i] {
					t.Errorf("line %d (%q) = %v, want %v", i+1, line, got, tc.want[i])
				}
			}
		})
	}
}

func TestFences_ReportsOpeningIndentAndInfo(t *testing.T) {
	var fences Fences
	want := FenceLine{Kind: FenceOpen, Indent: 2, Info: "!"}
	if got := fences.Scan("  ``` \t! \t\r"); got != want {
		t.Errorf("opening line = %+v, want %+v", got, want)
	}
}
