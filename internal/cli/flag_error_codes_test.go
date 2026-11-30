package cli

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/errs"
)

// Every flag misuse carries the flag error code, so the message gets a
// fix line, `explain AAI-302` applies, and scripts can key on the code.
func TestFlagMisuse_CarriesTheFlagErrorCode(t *testing.T) {
	for _, args := range [][]string{
		{"status", "-q", "-v"},
		{"lint", "--scope", "local"},
		{"graph", "--scope", "user"},
		{"graph", "--scope", "local"},
		{"hook", "run", "g", "--runtime", "x"},
		{"hook", "run", "g", "--runtime", "vscode"},
		{"hook", "run", "g", "--expect", "x"},
		{"hook", "run", "g", "--format", "x"},
		{"hook", "run", "g", "--payload", "p.json", "--edit", "a"},
		{"hook", "run", "g", "--edit", "a", "--bash", "b"},
		{"hook", "paths", "--action", "--json"},
		{"explain", "--scope", "user", "--file", "x", "--target", "claude"},
		{"explain", "deploy", "--file", "x", "--target", "claude"},
		{"explain", "--file", "x"},
		{"verify", "--evaluation", "v1"},
		{"verify", "--record", "run.json"},
		{"verify", "--record", "run.json", "--evaluation", "token=ghp_0123456789abcdefghijklmnopqrstuvwxyzAB"},
		{"memory", "import"},
		{"memory", "import", "--path", "facts", "--only", "a", "--skip", "a"},
		{"memory", "import", "--from", "bogus"},
		{"serve", "--cloud-sessions"},
		{"serve", "--switch-back", "127.0.0.1:0"},
		{"serve", "--allow-origin", "not an origin"},
		{"mailbox", "done", "t1", "--thread", "t2"},
		{"new", "review", "x", "--scope", "user"},
		{"why", "CLAUDE.md", "--format", "x"},
		{"graph", "--format", "x"},
		{"graph", "--kind", "skil"},
		{"graph", "--kind", "zzz"},
		{"graph", "--spec", "zzz"},
		{"approvals", "log", "--since", "-1h"},
		{"mailbox", "stats", "--since", "yesterday"},
		{"new", "skill", "x", "--dir", "sub"},
		{"new", "rule", "x", "--dir", "../out"},
		{"project", "--check", "--", "sync"},
		{"project", "--against", "main"},
		{"migrate", "--only", "zzz"},
		{"hook", "worktree-remove", "--repo", "", "--allowed-root", ""},
		{"hook", "worktree-refresh", "--repo", "", "--worktree", ""},
		{"hook", "worktree-refresh", "--repo", "."},
		{"project", "--check", "--bootstrap"},
		{"revert", "--only", "claude", "--except", "codex"},
		{"lint", "a.md"},
		{"lint", "--files"},
		{"doctor", "--checks", "bogus"},
		{"doctor", "--scope", "bogus"},
		{"doctor", "rtk", "--command", " "},
		{"init", "--gitignore", "off"},
		{"explain", "--file", "x", "--target", "cline"},
		{"explain", "--file", ".agnostic-ai", "--target", "claude"},
		{"approvals", "log", "--since", "yesterday"},
		{"status", "--no-such-flag"},
		{"graph", "--format"},
		{"serve", "--switch-back", "127.0.0.1"},
		{"serve", "--addr", "127.0.0.1"},
		{"serve", "--addr", "0.0.0.0:4310"},
		{"serve", "--ui", "agnostic-ai.yaml"},
		{"packs", "add", ".git"},
	} {
		t.Run(strings.Join(args, " "), func(t *testing.T) {
			dir := newProject(t)
			t.Setenv("HOME", filepath.Join(dir, "home"))
			writeFile(t, filepath.Join(dir, "agnostic-ai.yaml"), "version: 1\ntargets: [claude]\n")
			writeFile(t, filepath.Join(dir, ".agnostic-ai", "rules", "style.md"), "Be brief.\n")

			_, _, err := runSplit(t, args...)

			if err == nil {
				t.Fatal("want a flag error, got none")
			}
			if got := errs.CodeOf(err); got != errs.CodeFlagConflict {
				t.Errorf("code = %q, want %s; error: %v", got, errs.CodeFlagConflict, err)
			}
			if text := ErrorText(err); !strings.Contains(text, "\n  fix: ") {
				t.Errorf("ErrorText has no fix line:\n%s", text)
			}
		})
	}
}

// Only flag errors get the flag code: an unknown command and a wrong
// number of arguments keep the error they had.
func TestFlagErrorCode_LeavesCommandAndArgumentErrorsAlone(t *testing.T) {
	for _, args := range [][]string{
		{"no-such-command"},
		{"why"},
		{"why", "a", "b"},
	} {
		t.Run(strings.Join(args, " "), func(t *testing.T) {
			dir := newProject(t)
			t.Setenv("HOME", filepath.Join(dir, "home"))

			_, _, err := runSplit(t, args...)

			if err == nil {
				t.Fatal("want an error, got none")
			}
			if got := errs.CodeOf(err); got != "" {
				t.Errorf("code = %q, want none; error: %v", got, err)
			}
		})
	}
}

// hook run, why and graph word a bad --format the way sync does.
func TestFormatFlag_BadValueWordingMatchesSync(t *testing.T) {
	for _, tc := range []struct {
		args []string
		want string
	}{
		{[]string{"hook", "run", "g", "--format", "x"}, `--format: expected "text" or "json", got "x"`},
		{[]string{"why", "CLAUDE.md", "--format", "x"}, `--format: expected "text" or "json", got "x"`},
		{[]string{"graph", "--format", "x"}, `--format: expected "text", "mermaid", "dot", or "json", got "x"`},
		{[]string{"sync", "--check", "--format", "x"}, `--format: expected "human" or "github", got "x"`},
	} {
		t.Run(strings.Join(tc.args, " "), func(t *testing.T) {
			dir := newProject(t)
			t.Setenv("HOME", filepath.Join(dir, "home"))

			_, _, err := runSplit(t, tc.args...)

			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Errorf("error = %v, want it to contain %q", err, tc.want)
			}
		})
	}
}
