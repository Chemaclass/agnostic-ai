package emit

import "testing"

// A script name ends where the shell ends the word, so a quote or an
// operator after the path is no part of it.
func TestHookBasename_EndsAtShellPunctuation(t *testing.T) {
	t.Parallel()
	for _, cmd := range []string{
		"sh '.claude/hooks/foo.sh'",
		".claude/hooks/foo.sh; echo done",
		"(.claude/hooks/foo.sh) || true",
		".claude/hooks/foo.sh&& echo ok",
		".claude/hooks/foo.sh|tee log",
		".claude/hooks/foo.sh>out.txt",
		`sh ".claude/hooks/foo.sh" --flag`,
		".claude/hooks/foo.sh",
	} {
		if got, ok := hookBasename(cmd, "claude"); !ok || got != "foo.sh" {
			t.Errorf("hookBasename(%q) = %q, %v, want foo.sh", cmd, got, ok)
		}
	}
}

// Inside double quotes a backslash before `$` or a backtick is the
// shell's to remove, so the command is left to a shell.
func TestCommandArgv_LeavesAnEscapedDollarToTheShell(t *testing.T) {
	t.Parallel()
	for _, command := range []string{`echo "cost \$5"`, "echo \"a \\`b\\`\""} {
		got := stringArgv(command)
		if len(got) != 3 || got[0] != "sh" || got[1] != "-c" || got[2] != command {
			t.Errorf("stringArgv(%q) = %q, want sh -c", command, got)
		}
	}
}
