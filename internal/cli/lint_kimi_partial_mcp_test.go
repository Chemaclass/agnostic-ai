package cli

import (
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/spec"
)

func TestLintMCP_KimiPartialOverrideStaysWithinKimi(t *testing.T) {
	cases := []struct {
		name    string
		meta    map[string]any
		targets []string
		want    int
		mention string
	}{
		{"kimi-only-disabled", map[string]any{"disabled": true}, []string{"kimi"}, 0, ""},
		{"kimi-only-native-keys", map[string]any{"enabled": true, "disabledTools": []any{"search"}}, []string{"kimi"}, 0, ""},
		{"kimi-pinned", map[string]any{"disabled": true, "targets": []any{"kimi"}}, []string{"kimi", "claude"}, 0, ""},
		{"shared", map[string]any{"disabled": true}, []string{"kimi", "claude"}, 1, "claude"},
		{"with-env", map[string]any{"disabled": true, "env": map[string]any{"A": "b"}}, []string{"kimi"}, 1, ""},
		{"with-headers", map[string]any{"enabled": false, "headers": map[string]any{"A": "b"}}, []string{"kimi"}, 1, ""},
		{"empty", map[string]any{}, []string{"kimi"}, 1, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			entry := spec.Entry{Kind: spec.KindMCP, Name: "docs", Meta: tc.meta}
			got := collectLintFindings(tc.targets, targetsSupportingKind, spec.NewBundle([]spec.Entry{entry}))
			count := 0
			for _, finding := range got {
				if finding.Code == "LINT008" {
					count++
					if !strings.Contains(finding.Message, tc.mention) {
						t.Errorf("message %q does not name %q", finding.Message, tc.mention)
					}
				}
				if finding.Code == "LINT001" && tc.want != 1 || finding.Code == "LINT001" && tc.name == "shared" {
					t.Errorf("unexpected LINT001: %v", finding)
				}
			}
			if count != tc.want {
				t.Errorf("LINT008 count=%d, want %d; findings=%v", count, tc.want, got)
			}
		})
	}
}
