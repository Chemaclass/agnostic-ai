package cli

import (
	"slices"
	"strings"
	"testing"

	"github.com/spf13/cobra"

	"github.com/chemaclass/agnostic-ai/internal/errs"
	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

// allScopes are the values any command's --scope can name.
var allScopes = []string{specScopeProject, specScopeLocal, specScopeUser}

// import refuses local, so its parse error must not offer it.
func TestScopeFlag_ImportBadValueDoesNotOfferLocal(t *testing.T) {
	_, _, err := runSplit(t, "import", "claude", "--scope", "bogus")
	if err == nil {
		t.Fatal("want an error for --scope bogus")
	}
	if strings.Contains(err.Error(), specScopeLocal) {
		t.Errorf("error %q offers local, which import refuses", err)
	}
}

func TestScopeFlag_SyncBadValueNamesSyncScopesWithTheFlagCode(t *testing.T) {
	_, _, err := runSplit(t, "sync", "--scope", "bogus")
	if err == nil {
		t.Fatal("want an error for --scope bogus")
	}
	if errs.CodeOf(err) != errs.CodeFlagConflict {
		t.Errorf("code = %q, want %q (err %v)", errs.CodeOf(err), errs.CodeFlagConflict, err)
	}
	if !strings.HasPrefix(err.Error(), "[AAI-302] ") || !strings.HasSuffix(err.Error(), "must be project or user") {
		t.Errorf("error = %q, want the code first and exactly project and user named", err)
	}
	if !strings.Contains(ErrorText(err), "\n  fix: ") {
		t.Errorf("error text has no fix line:\n%s", ErrorText(err))
	}
}

func TestScopeFlag_ListBadValueStillNamesLocal(t *testing.T) {
	_, _, err := runSplit(t, "list", "--scope", "bogus")
	if err == nil || !strings.HasSuffix(err.Error(), "must be project, local, or user") {
		t.Errorf("err = %v, want project, local and user named", err)
	}
}

// Every command with the shared flag names exactly the scopes it takes
// when the value is unknown, and refuses each scope it does not take.
func TestScopeFlag_EveryCommandNamesExactlyTheScopesItAccepts(t *testing.T) {
	testutil.Chdir(t, setupEmptyProject(t))
	silence(t)
	var walk func(cmd *cobra.Command)
	seen := 0
	walk = func(cmd *cobra.Command) {
		for _, child := range cmd.Commands() {
			walk(child)
		}
		f := cmd.Flags().Lookup(scopeFlagName)
		if f == nil {
			return
		}
		// new keeps a string flag of its own, so it is named here. doctor's
		// --scope is the older spelling of --checks (all or project), not
		// where specs live, so it is not this flag.
		if _, ok := f.Value.(scopeValue); !ok && cmd.Name() != "new" {
			return
		}
		seen++
		path := strings.Fields(cmd.CommandPath())[1:]
		// new takes its scope after a kind and a name.
		if cmd.Name() == "new" {
			path = append(path, "agent", "reviewer")
		}
		t.Run(strings.Join(path, " "), func(t *testing.T) {
			// What the command accepts, as completion offers it.
			out, _, err := runSplit(t, append(append([]string{cobra.ShellCompNoDescRequestCmd}, path...), "--scope", "")...)
			if err != nil {
				t.Fatal(err)
			}
			var accepts []string
			for _, line := range strings.Split(out, "\n") {
				if slices.Contains(allScopes, line) {
					accepts = append(accepts, line)
				}
			}
			_, _, err = runSplit(t, append(slices.Clone(path), "--scope", "bogus")...)
			if err == nil || errs.CodeOf(err) != errs.CodeFlagConflict {
				t.Fatalf("--scope bogus: err=%v, want a %s error", err, errs.CodeFlagConflict)
			}
			_, named, found := strings.Cut(err.Error(), "must be ")
			if !found {
				t.Fatalf("--scope bogus: err=%q names no scope", err)
			}
			for _, scope := range allScopes {
				if got, want := strings.Contains(named, scope), slices.Contains(accepts, scope); got != want {
					t.Errorf("--scope bogus names %s=%t, want %t: %q", scope, got, want, err)
				}
				if slices.Contains(accepts, scope) {
					continue
				}
				_, _, err := runSplit(t, append(slices.Clone(path), "--scope", scope)...)
				if err == nil || !strings.Contains(err.Error(), "does not support --scope "+scope) {
					t.Errorf("--scope %s: err=%v, want it refused", scope, err)
				}
			}
		})
	}
	walk(NewRootCmd("test"))
	if seen < 10 {
		t.Errorf("found %d commands with --scope, want the full set", seen)
	}
}

// new keeps its own --scope flag, since a value that reads as a rule
// directory is the older spelling of --dir. A bad value still carries
// the flag error code, the scopes new accepts, and the fix line.
func TestNew_BadScopeCarriesTheFlagCodeAndItsScopes(t *testing.T) {
	testutil.Chdir(t, setupEmptyProject(t))
	silence(t)
	_, _, err := runSplit(t, "new", "agent", "reviewer", "--scope", "bogus")
	if errs.CodeOf(err) != errs.CodeFlagConflict {
		t.Fatalf("code = %q, want %q (err %v)", errs.CodeOf(err), errs.CodeFlagConflict, err)
	}
	if !strings.Contains(err.Error(), "--scope must be project, local, or user") || !strings.Contains(err.Error(), `"bogus"`) {
		t.Errorf("error = %q, want new's three scopes and the value named", err)
	}
	if !strings.Contains(ErrorText(err), "\n  fix: ") {
		t.Errorf("error text has no fix line:\n%s", ErrorText(err))
	}
}
