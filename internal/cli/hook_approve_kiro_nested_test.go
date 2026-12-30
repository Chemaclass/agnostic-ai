package cli

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/approvals"
)

func TestHookApprove_KiroAskRuleInAnAgentSubfolder(t *testing.T) {
	const profile = "---\nname: planner\npermissions:\n  rules:\n    - capability: shell\n      effect: ask\n---\nBody\n"
	for name, agents := range map[string]func(project, home string) string{
		"project": func(project, _ string) string { return filepath.Join(project, ".kiro", "agents") },
		"user":    func(_, home string) string { return filepath.Join(home, ".kiro", "agents") },
	} {
		t.Run(name, func(t *testing.T) {
			source, project := approveSetup(t, yoloHome)
			home, err := os.UserHomeDir()
			if err != nil {
				t.Fatal(err)
			}
			writeFile(t, filepath.Join(agents(project, home), "team", "planner.md"), profile)
			if got := runApprove(t, "kiro", recordedPayload(t, "kiro", project, "git push")); got != "" {
				t.Errorf("reply = %q, want none", got)
			}
			if entries := approveLog(t, source); len(entries) != 1 || entries[0].Rule != approvals.RuleToolSettings {
				t.Errorf("log = %+v, want one line naming the tool settings", entries)
			}
		})
	}
}
