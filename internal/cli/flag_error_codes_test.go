package cli

import (
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/errs"
	"github.com/chemaclass/agnostic-ai/internal/hookpaths"
	"github.com/chemaclass/agnostic-ai/internal/testutil"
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
		{"serve", "--ui", "missing-ui"},
		{"serve", "--ui", "agnostic-ai.yaml/child"},
		{"serve", "--dir", "agnostic-ai.yaml"},
		{"serve", "--dir", "agnostic-ai.yaml/child"},
		{"view", "--json", "--dir", "agnostic-ai.yaml"},
		{"view", "--json", "--dir", "agnostic-ai.yaml/child"},
		{"mcp", "tools", "--dir", "agnostic-ai.yaml"},
		{"mcp", "tools", "--dir", "missing-dir"},
		{"packs", "add", "./pack", "--name", "a/b"},
		{"init", "--preset", "zzz"},
		{"project", "--", "hook", "memory", "--target"},
		{"sync", "--only", ""},
		{"sync", "--except", ""},
		{"sync", "--target", ""},
		{"revert", "--only", ""},
		{"revert", "--except", ""},
		{"revert", "--target", ""},
		{"render", ".agnostic-ai/rules/style.md", "--target", ""},
		{"verify", "--target", ""},
		{"doctor", "--target", ""},
		{"doctor", "environment", "--target", ""},
		{"hook", "run", "g", "--target", ""},
		{"migrate", "--only", ""},
		{"verify", "--record", ""},
		{"explain", "--file", "", "--target", "claude"},
		{"hook", "run", "g", "--payload", ""},
		{"hook", "run", "g", "--edit", ""},
		{"hook", "run", "g", "--bash", " "},
		{"serve", "--ui", ""},
		{"new", "rule", "x", "--dir", ""},
		{"conversations", "start", "--brief-file", ""},
		{"companion", "install", "--source", ""},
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
		{"project", "--", "project"},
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

// hook paths reads a payload from stdin. A --target it cannot read is a
// bad flag value, even before any payload arrives.
func TestHookPaths_UnreadableTargetFlagCarriesTheFlagErrorCode(t *testing.T) {
	root := NewRootCmd("test")
	root.SetIn(failingReader{t})
	root.SetOut(&strings.Builder{})
	root.SetErr(&strings.Builder{})
	root.SetArgs([]string{"hook", "paths", "--target", "bogus"})

	err := root.Execute()

	if err == nil || !errors.Is(err, hookpaths.ErrUnsupportedTarget) {
		t.Fatalf("err = %v, want it to wrap ErrUnsupportedTarget", err)
	}
	if errs.CodeOf(err) != errs.CodeFlagConflict || !strings.Contains(ErrorText(err), "\n  fix: ") {
		t.Errorf("want the flag error code and a fix line: %q", ErrorText(err))
	}
}

// failingReader fails the test when read: an open pipe or terminal
// would block there.
type failingReader struct{ t *testing.T }

func (r failingReader) Read([]byte) (int, error) {
	r.t.Error("read stdin before checking the flags")
	return 0, io.EOF
}

// A --ui folder serve cannot look at, because a parent folder denies
// access, is no flag mistake: the error keeps its cause and no code.
func TestServe_UIFolderBehindADeniedParentIsNoFlagError(t *testing.T) {
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("needs a folder permission a non-root user cannot pass")
	}
	dir := newProject(t)
	t.Setenv("HOME", filepath.Join(dir, "home"))
	locked := filepath.Join(dir, "locked")
	if err := os.MkdirAll(filepath.Join(locked, "ui"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(locked, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(locked, 0o755) })

	_, _, err := runSplit(t, "serve", "--ui", filepath.Join("locked", "ui"))

	if err == nil || !errors.Is(err, fs.ErrPermission) {
		t.Fatalf("err = %v, want a permission error", err)
	}
	if got := errs.CodeOf(err); got != "" {
		t.Errorf("code = %q, want none: %v", got, err)
	}
}

// A --dir or --ui path that names a file or runs through one keeps the
// not-a-folder cause under the flag error code.
func TestPathFlags_KeepTheNotADirectoryCause(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows reports a path through a file as missing")
	}
	for _, args := range [][]string{
		{"serve", "--ui", "agnostic-ai.yaml/child"},
		{"serve", "--dir", "agnostic-ai.yaml/child"},
		{"serve", "--ui", "agnostic-ai.yaml"},
		{"serve", "--dir", "agnostic-ai.yaml"},
	} {
		t.Run(strings.Join(args, " "), func(t *testing.T) {
			dir := newProject(t)
			t.Setenv("HOME", filepath.Join(dir, "home"))

			_, _, err := runSplit(t, args...)

			if !errors.Is(err, syscall.ENOTDIR) || errs.CodeOf(err) != errs.CodeFlagConflict {
				t.Errorf("err = %v, want the flag error code over ENOTDIR", err)
			}
		})
	}
}

// --n 0 on mailbox accept and decline is a flag mistake, refused before
// the session lookup, so it shows even outside a mailbox session.
func TestMailboxAnswer_ZeroNIsAFlagErrorWithoutASession(t *testing.T) {
	for _, action := range []string{"accept", "decline"} {
		t.Run(action, func(t *testing.T) {
			dir := newProject(t)
			t.Setenv("HOME", filepath.Join(dir, "home"))

			_, _, err := runSplit(t, "mailbox", action, "th_20261121_7f3a9c10", "--n", "0")

			if errs.CodeOf(err) != errs.CodeFlagConflict || !strings.Contains(err.Error(), "--n starts at 1") {
				t.Errorf("err = %v, want %s with the --n guidance", err, errs.CodeFlagConflict)
			}
		})
	}
}

// conversations start reads the brief from stdin. A --tool it cannot
// start is a bad flag value, reported before any brief is read.
func TestConversationsStart_UnknownToolFailsBeforeReadingTheBrief(t *testing.T) {
	root := NewRootCmd("test")
	root.SetIn(failingReader{t})
	root.SetOut(&strings.Builder{})
	root.SetErr(&strings.Builder{})
	root.SetArgs([]string{"conversations", "start", "--tool", "typo"})

	err := root.Execute()

	if errs.CodeOf(err) != errs.CodeFlagConflict || !strings.Contains(err.Error(), `unknown tool "typo"`) {
		t.Fatalf("err = %v, want %s naming the tool", err, errs.CodeFlagConflict)
	}
	if !strings.Contains(ErrorText(err), "\n  fix: ") {
		t.Errorf("ErrorText has no fix line: %q", ErrorText(err))
	}
}

// A command checks its own flags and arguments before it reads stdin,
// a file or Git, so each mistake below names the flag and carries the
// code wherever the command runs, even where a later check would fail.
func TestFlagMistakesFailBeforeAnyIO(t *testing.T) {
	cases := []struct {
		name  string
		setup func(t *testing.T)
		args  []string
		want  string
	}{
		{
			name: "use --dry-run --quiet with an unknown tool",
			setup: func(t *testing.T) {
				t.Helper()
				testutil.TempCwd(t)
			},
			args: []string{"use", "no-such-tool", "--dry-run", "--quiet"},
			want: "--dry-run cannot be combined with --quiet",
		},
		{
			name: "import --diff in the user source",
			setup: func(t *testing.T) {
				t.Helper()
				t.Setenv(envUserRoot, testutil.TempCwd(t))
			},
			args: []string{"import", "claude", "--diff"},
			want: "--diff requires --dry-run",
		},
		{
			name: "init --preset inside another project",
			setup: func(t *testing.T) {
				t.Helper()
				dir := newProject(t)
				nested := filepath.Join(dir, "sub")
				if err := os.MkdirAll(nested, 0o755); err != nil {
					t.Fatal(err)
				}
				t.Chdir(nested)
			},
			args: []string{"init", "--preset", "typo"},
			want: `unknown preset "typo"`,
		},
		{
			name: "import reconcile --map outside a project",
			setup: func(t *testing.T) {
				t.Helper()
				testutil.TempCwd(t)
			},
			args: []string{"import", "reconcile", "--base", "HEAD", "--migrated", "HEAD", "--upstream", "HEAD", "--map", "no-equals-sign"},
			want: `invalid skill mapping "no-equals-sign"`,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			tc.setup(t)
			root := NewRootCmd("test")
			root.SetIn(failingReader{t})
			root.SetOut(&strings.Builder{})
			root.SetErr(&strings.Builder{})
			root.SetArgs(tc.args)

			err := root.Execute()

			if errs.CodeOf(err) != errs.CodeFlagConflict || !strings.Contains(err.Error(), tc.want) {
				t.Errorf("err = %v, want %s containing %q", err, errs.CodeFlagConflict, tc.want)
			}
		})
	}
}

// A wrong positional argument is no flag mistake, so it carries no
// flag error code. hook guard still names it before reading stdin.
func TestPositionalMistakesCarryNoFlagErrorCode(t *testing.T) {
	for _, tc := range []struct {
		args []string
		want string
	}{
		{[]string{"hook", "guard", "typo"}, `unknown guard "typo"`},
		{[]string{"packs", "add", ".git"}, "cannot derive a pack name"},
	} {
		t.Run(strings.Join(tc.args, " "), func(t *testing.T) {
			newProject(t)
			root := NewRootCmd("test")
			root.SetIn(failingReader{t})
			root.SetOut(&strings.Builder{})
			root.SetErr(&strings.Builder{})
			root.SetArgs(tc.args)

			err := root.Execute()

			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("err = %v, want it to contain %q", err, tc.want)
			}
			if code := errs.CodeOf(err); code != "" {
				t.Errorf("code = %q, want none for a positional mistake: %v", code, err)
			}
		})
	}
}

// memory import --from names a store; a typo is a flag mistake whether
// or not the folder holds a project.
func TestMemoryImport_UnknownFromIsAFlagErrorOutsideAProject(t *testing.T) {
	testutil.TempCwd(t)

	_, _, err := runSplit(t, "memory", "import", "--from", "typo")

	if errs.CodeOf(err) != errs.CodeFlagConflict || !strings.Contains(err.Error(), `--from "typo" is not one of`) {
		t.Errorf("err = %v, want %s naming --from", err, errs.CodeFlagConflict)
	}
}

// companion install --source names a checkout; one with no go.mod is a
// flag mistake, reported before the build tools are looked for.
func TestCompanionInstall_SourceWithNoCheckoutIsAFlagError(t *testing.T) {
	dir := testutil.TempCwd(t)

	_, _, err := runSplit(t, "companion", "install", "--source", filepath.Join(dir, "missing"))

	if errs.CodeOf(err) != errs.CodeFlagConflict || !strings.Contains(err.Error(), "is not the companion folder of an agnostic-ai checkout") {
		t.Errorf("err = %v, want %s naming --source", err, errs.CodeFlagConflict)
	}
}
