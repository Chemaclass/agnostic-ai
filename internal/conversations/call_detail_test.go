package conversations

import (
	"strings"
	"testing"
)

func TestAnswerDetail(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, question, option, want string
	}{
		{"short", "Should I merge them?", "Merge all twelve (Recommended)", "Should I merge them? -> Merge all twelve (Recommended)"},
		{"long text is cut", strings.Repeat("why ", 30), strings.Repeat("y", 100), strings.TrimSpace(strings.Repeat("why ", 10)[:39]) + "… -> " + strings.Repeat("y", 29) + "…"},
		{"control characters go", "Go?\x1b[2J\nnow", "Yes\u202e\x07", "Go? [2J now -> Yes"},
		{"a credential withholds it", "Use token ghp_abcdefghijklmnopqrstuvwxyz0123456789?", "Yes", ""},
		{"a credential in the option withholds it", "Which key?", "AKIAABCDEFGHIJKLMNOP", ""},
		{"blank option", "Go?", "\x00", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if got := AnswerDetail(tc.question, tc.option); got != tc.want {
				t.Fatalf("AnswerDetail = %q, want %q", got, tc.want)
			}
		})
	}
}
