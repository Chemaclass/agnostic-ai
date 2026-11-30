package cli

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"

	"github.com/chemaclass/agnostic-ai/internal/errs"
	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

// emptyFlagCase is one text flag of one command, by its path under root,
// and the flag arguments that pass it a blank value.
type emptyFlagCase struct {
	path []string
	flag string
	args []string
}

// textFlagCases walks every command of root and returns each text flag
// it defines, the root's persistent ones once.
func textFlagCases(root *cobra.Command) []emptyFlagCase {
	var cases []emptyFlagCase
	var walk func(cmd *cobra.Command, path []string)
	walk = func(cmd *cobra.Command, path []string) {
		if !cmd.DisableFlagParsing {
			flags := cmd.LocalNonPersistentFlags()
			if cmd == root {
				flags = cmd.PersistentFlags()
			}
			flags.VisitAll(func(f *pflag.Flag) {
				if !isTextFlag(f) {
					return
				}
				flag := "--" + f.Name
				cases = append(cases, emptyFlagCase{path: path, flag: f.Name, args: []string{flag + "="}})
				switch f.Value.Type() {
				case "stringSlice":
					// pflag drops a blank occurrence and a blank comma
					// element, so the value read afterwards looks fine.
					for _, args := range [][]string{{flag + "=", flag + "=x"}, {flag + "=x", flag + "= "}, {flag + "=x,,y"}, {flag + "= ,x"}, {flag + "=x\ny,"}} {
						cases = append(cases, emptyFlagCase{path: path, flag: f.Name, args: args})
					}
				case "stringArray":
					for _, args := range [][]string{{flag + "=", flag + "=x"}, {flag + "=x", flag + "= "}} {
						cases = append(cases, emptyFlagCase{path: path, flag: f.Name, args: args})
					}
				}
			})
		}
		for _, sub := range cmd.Commands() {
			if sub.Name() == "help" || sub.Name() == cobra.ShellCompRequestCmd || sub.Name() == cobra.ShellCompNoDescRequestCmd {
				continue
			}
			walk(sub, append(append([]string{}, path...), sub.Name()))
		}
	}
	walk(root, nil)
	return cases
}

// Every text flag passed with an empty value is refused with the flag
// error code before its command runs, except the few where empty means
// something.
func TestEmptyFlagValue_EveryTextFlagIsAFlagErrorBeforeTheCommandRuns(t *testing.T) {
	dir := testutil.TempCwd(t)
	t.Setenv("HOME", filepath.Join(dir, "home"))
	silence(t)
	cases := textFlagCases(NewRootCmd("test"))
	if len(cases) < 50 {
		t.Fatalf("found only %d text flags; the walk is broken", len(cases))
	}
	for _, tc := range cases {
		name := strings.Join(append(append([]string{}, tc.path...), "--"+tc.flag), " ")
		key := strings.Join(tc.path, " ") + " " + tc.flag
		if emptyValueAllowed["* "+tc.flag] || emptyValueAllowed[key] {
			continue
		}
		// A flag that checks its own empty value is covered by its own
		// tests, such as TestNew_MistypedScopeIsNotTakenForADirectory.
		if emptyValueChecked[tc.flag] {
			continue
		}
		t.Run(name+" "+strings.Join(tc.args, " "), func(t *testing.T) {
			root := NewRootCmd("test")
			root.SetOut(&strings.Builder{})
			root.SetErr(&strings.Builder{})
			cmd, _, err := root.Find(tc.path)
			if err != nil {
				t.Fatal(err)
			}
			ran := false
			// Positional arguments are checked before the pre-run, so any
			// count passes here; the command itself must never run.
			cmd.Args = cobra.ArbitraryArgs
			cmd.PreRunE = func(*cobra.Command, []string) error { ran = true; return errors.New("pre-run reached") }
			cmd.RunE = func(*cobra.Command, []string) error { ran = true; return errors.New("command ran") }
			cmd.Run = nil
			root.SetArgs(append(append([]string{}, tc.path...), tc.args...))

			err = root.Execute()

			if ran {
				t.Fatalf("the command ran with an empty --%s: %v", tc.flag, err)
			}
			if got := errs.CodeOf(err); got != errs.CodeFlagConflict {
				t.Errorf("code = %q, want %s: %v", got, errs.CodeFlagConflict, err)
			}
		})
	}
}

// Without --check, project --against "" used to run a plain sync; with
// it, the empty revision skipped the comparison. Both are refused.
func TestEmptyFlagValue_ProjectAgainst(t *testing.T) {
	for _, args := range [][]string{
		{"project", "--against", ""},
		{"project", "--check", "--against", ""},
		{"sync", "--check", "--against", ""},
		{"hook", "run", "g", "--expect", ""},
	} {
		t.Run(strings.Join(args, " "), func(t *testing.T) {
			dir := newProject(t)
			t.Setenv("HOME", filepath.Join(dir, "home"))
			writeFile(t, filepath.Join(dir, "agnostic-ai.yaml"), "version: 1\ntargets: [claude]\n")

			_, _, err := runSplit(t, args...)

			if errs.CodeOf(err) != errs.CodeFlagConflict || !strings.Contains(err.Error(), "needs a value") {
				t.Errorf("err = %v, want the empty value refused with %s", err, errs.CodeFlagConflict)
			}
		})
	}
}

// hook paths --target "" is refused without reading stdin.
func TestEmptyFlagValue_HookPathsTargetDoesNotReadStdin(t *testing.T) {
	root := NewRootCmd("test")
	root.SetIn(failingReader{t})
	root.SetOut(&strings.Builder{})
	root.SetErr(&strings.Builder{})
	root.SetArgs([]string{"hook", "paths", "--target", ""})

	err := root.Execute()

	if errs.CodeOf(err) != errs.CodeFlagConflict {
		t.Errorf("err = %v, want %s", err, errs.CodeFlagConflict)
	}
}

// revert --force --except claude --except "" read as --except claude, so
// it removed every other target's outputs. Each blank occurrence and
// blank comma element is refused, and no output is touched.
func TestEmptyFlagValue_RevertExceptWithABlankOccurrenceRemovesNothing(t *testing.T) {
	for _, args := range [][]string{
		{"--except", "", "--except", "claude"},
		{"--except", "claude", "--except", ""},
		{"--except", "claude,,cursor"},
		{"--except", " ,claude"},
		// pflag keeps only the first line, so codex would not be excluded.
		{"--except", "claude\ncodex,"},
	} {
		t.Run(strings.Join(args, " "), func(t *testing.T) {
			testutil.TempCwd(t)
			silence(t)
			writeFile(t, "agnostic-ai.yaml", "version: 1\ntargets: [claude, codex]\n")
			writeFile(t, filepath.Join(".agnostic-ai", "rules", "style.md"), "Be brief.\n")
			if _, err := runCLI(t, "sync"); err != nil {
				t.Fatal(err)
			}

			_, err := runCLI(t, append([]string{"revert", "--force"}, args...)...)

			if got := errs.CodeOf(err); got != errs.CodeFlagConflict {
				t.Errorf("code = %q, want %s: %v", got, errs.CodeFlagConflict, err)
			}
			for _, file := range []string{"CLAUDE.md", "AGENTS.md"} {
				if _, statErr := os.Stat(file); statErr != nil {
					t.Errorf("%s was touched: %v", file, statErr)
				}
			}
		})
	}
}
