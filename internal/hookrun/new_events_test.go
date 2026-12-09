package hookrun

import (
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/permrule"
)

// Claude Code evaluates `if` on PreSkillShellCommand, so a matching
// rule must run the handler in a diagnostic run too.
func TestClaudeIfRuns_PreSkillShellCommand(t *testing.T) {
	body := []byte(`{"tool_name":"Bash","tool_input":{"command":"git status"}}`)
	for rule, want := range map[string]bool{"Bash(git *)": true, "Bash(rm *)": false} {
		got, err := permrule.ClaudeIfRuns(rule, "PreSkillShellCommand", body, t.TempDir())
		if err != nil || got != want {
			t.Errorf("ClaudeIfRuns(%q) = %t, %v; want %t", rule, got, err, want)
		}
	}
}

// Qoder's model switch events report a change the hook cannot stop.
func TestDecideQoder_ModelSwitchNeverBlocks(t *testing.T) {
	for _, event := range []string{"PreModelSwitch", "PostModelSwitch"} {
		for _, r := range []Result{{Exit: 2}, {Stdout: `{"continue":false}`}} {
			if got := decideQoder(event, r); got != Allow {
				t.Errorf("decideQoder(%s, %+v) = %v, want Allow", event, r, got)
			}
		}
	}
}
