package cli

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestMailboxCommandsThatSendNothing_DoNotSayNotSent(t *testing.T) {
	f := newMailboxAgentFixture(t)
	isolateGit(t)
	gitInit(t, f.project)
	git(t, f.project, "config", "user.name", "Mailbox Test")
	git(t, f.project, "config", "user.email", "mailbox@example.test")
	writeFile(t, filepath.Join(f.project, "a.txt"), "a\n")
	git(t, f.project, "add", ".")
	git(t, f.project, "commit", "-qm", "base")
	f.as(agentClaude)
	missing := filepath.Join(f.project, "nonexistent")
	for _, test := range []struct {
		want string
		args []string
	}{
		{"No thread th_20261129_00000000.", []string{"mailbox", "show", "th_20261129_00000000"}},
		{"--base", []string{"mailbox", "refs"}},
		{missing, []string{"mailbox", "claim", "--worktree", missing, "x"}},
		{"Not claimed (guard: format). Each path must stay inside the Git worktree.", []string{"mailbox", "claim", "../outside"}},
		{"Not resolved (guard: refs). The commit or base could not be resolved", []string{"mailbox", "refs", "--base", "nonesuch"}},
	} {
		out, err := runRoot(t, test.args...)
		if err == nil || out != "" {
			t.Fatalf("%v = %q, %v; want an error", test.args, out, err)
		}
		text := err.Error()
		if !strings.Contains(text, test.want) || !strings.Contains(text, "(guard: ") {
			t.Errorf("%v = %q, want %q and its guard", test.args, text, test.want)
		}
		rest := strings.ReplaceAll(text, "(guard: format)", "")
		for _, word := range []string{"Not sent", "form", "Refresh"} {
			if strings.Contains(rest, word) {
				t.Errorf("%v = %q, holds %q", test.args, text, word)
			}
		}
	}
}
