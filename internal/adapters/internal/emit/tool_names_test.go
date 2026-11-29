package emit

import (
	"slices"
	"testing"
)

func TestToolNames_ReadsAListOrCommaSeparatedText(t *testing.T) {
	for _, c := range []struct {
		in   any
		want []string
	}{
		{"Read, Grep", []string{"Read", "Grep"}},
		{"Read", []string{"Read"}},
		{[]any{"Read", "Edit"}, []string{"Read", "Edit"}},
		{"", nil},
		{"all", nil},
		{" * ", nil},
		{nil, nil},
		{7, nil},
	} {
		if got := ToolNames(c.in); len(got) != len(c.want) || len(got) > 0 && !slices.Equal(got, c.want) {
			t.Errorf("ToolNames(%#v) = %v, want %v", c.in, got, c.want)
		}
	}
}
