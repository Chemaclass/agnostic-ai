package cli

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

// Events the vendors documented in November 2026: Claude Code 2.1.332,
// Kiro CLI 3.6.0 and the Qoder hooks reference. Sync already wrote them;
// validate called each one unknown.
func TestValidate_AcceptsNewlyDocumentedHookEvents(t *testing.T) {
	cases := map[string][]string{
		"claude": {"PreSkillShellCommand"},
		"kiro":   {"SubagentStop"},
		"qoder":  {"PreModelSwitch", "PostModelSwitch"},
	}
	for target, events := range cases {
		for _, event := range events {
			t.Run(target+"/"+event, func(t *testing.T) {
				dir := testutil.TempCwd(t)
				writeFile(t, filepath.Join(dir, "agnostic-ai.yaml"), "version: 1\ntargets: ["+target+"]\n")
				writeFile(t, filepath.Join(dir, ".agnostic-ai", "hooks", "watch.yaml"), "name: watch\nevent: "+event+"\ncommand: echo ok\n")
				out, err := runRoot(t, "validate")
				if err != nil || strings.Contains(out, "unknown hook event") {
					t.Fatalf("validate must accept %s for %s: %v\n%s", event, target, err, out)
				}
			})
		}
	}
}
