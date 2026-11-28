package cli

import (
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/spec"
)

// Sync stops on a rule whose `scope` is no folder, so lint and validate
// name that rule. The only sign was a budget warning on another file.
func TestGlobsIssues_ReportsAScopeSyncRefuses(t *testing.T) {
	t.Parallel()
	rule := func(scope any) spec.Entry {
		return spec.Entry{Kind: spec.KindRule, Name: "d", Path: ".agnostic-ai/rules/d.md", Meta: map[string]any{"scope": scope}}
	}
	for _, bad := range []any{[]any{"web"}, 3, "../up", "."} {
		findings := lintMalformedGlobs([]spec.Entry{rule(bad)})
		if len(findings) != 1 || findings[0].Path != ".agnostic-ai/rules/d.md" || strings.HasPrefix(findings[0].Message, ".agnostic-ai") {
			t.Errorf("scope %#v: findings = %+v, want one on the rule", bad, findings)
		}
		if issues := lintEntries([]spec.Entry{rule(bad)}); len(issues) != 1 || issues[0].Field != "scope" {
			t.Errorf("scope %#v: validate issues = %+v", bad, issues)
		}
	}
	if findings := lintMalformedGlobs([]spec.Entry{rule("backend/api")}); len(findings) != 0 {
		t.Errorf("a valid scope was reported: %+v", findings)
	}
}
