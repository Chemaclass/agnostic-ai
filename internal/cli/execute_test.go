package cli

import (
	"bytes"
	"strings"
	"testing"
)

// executeArgs runs one command line the way the binary does.
func executeArgs(t *testing.T, args ...string) (string, error) {
	t.Helper()
	var buf bytes.Buffer
	root := NewRootCmd("test")
	root.SetOut(&buf)
	root.SetErr(&buf)
	_, err := Execute(t.Context(), root, args)
	return buf.String(), err
}

// Cobra answers --help before it checks arguments, so a probe such as
// `hook memori --help` passed for a subcommand that does not exist.
func TestExecute_UnknownSubcommandFailsWithTheHelpFlag(t *testing.T) {
	cases := []struct {
		args    []string
		suggest string
	}{
		{[]string{"hook", "memori", "--help"}, "memory"},
		{[]string{"hook", "memori", "-h"}, "memory"},
		{[]string{"hook", "--help", "memori"}, "memory"},
		{[]string{"--profile", "cpu.pprof", "hook", "-q", "memori", "--help"}, "memory"},
		{[]string{"memory", "lnt", "--help"}, "lint"},
		{[]string{"memory", "lnt", "-h"}, "lint"},
	}
	for _, c := range cases {
		t.Run(strings.Join(c.args, " "), func(t *testing.T) {
			out, err := executeArgs(t, c.args...)

			if err == nil || !strings.Contains(err.Error(), "unknown command") || !strings.Contains(err.Error(), "Did you mean this?\n\t"+c.suggest) {
				t.Errorf("err = %v, want an unknown command error that suggests %s", err, c.suggest)
			}
			if strings.Contains(out, "Available Commands:") {
				t.Errorf("printed the help for an unknown subcommand:\n%s", out)
			}
		})
	}
}

func TestExecute_HelpFlagStillPrintsHelp(t *testing.T) {
	cases := []struct {
		args []string
		want string
	}{
		{[]string{"hook", "--help"}, "agnostic-ai hook [command]"},
		{[]string{"hook", "-h"}, "agnostic-ai hook [command]"},
		{[]string{"hook", "memory", "--help"}, "agnostic-ai hook memory [flags]"},
		{[]string{"--profile", "cpu.pprof", "hook", "--help"}, "agnostic-ai hook [command]"},
		{[]string{"memory", "--help"}, "agnostic-ai memory [command]"},
		// A flag before the subcommand stops cobra at the group, as on
		// main: the group help, and no "unknown command".
		{[]string{"hook", "--help", "memory"}, "agnostic-ai hook [command]"},
		{[]string{"hook", "-h", "memory"}, "agnostic-ai hook [command]"},
		{[]string{"memory", "lint", "--help"}, "agnostic-ai memory lint [flags]"},
		{[]string{"help", "hook"}, "agnostic-ai hook [command]"},
	}
	for _, c := range cases {
		t.Run(strings.Join(c.args, " "), func(t *testing.T) {
			out, err := executeArgs(t, c.args...)

			if err != nil {
				t.Errorf("err = %v, want none", err)
			}
			if !strings.Contains(out, c.want) {
				t.Errorf("output lacks %q:\n%s", c.want, out)
			}
		})
	}
}
