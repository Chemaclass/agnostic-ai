package cli

import (
	"bytes"
	"encoding/json"
	"io"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/errs"
	"github.com/chemaclass/agnostic-ai/internal/overview"
	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

// viewWithoutBrowser runs view with a browser that fails the test when
// called, and returns what the command printed.
func viewWithoutBrowser(t *testing.T, args ...string) (string, error) {
	t.Helper()
	cmd := newViewCmdWithBrowser(func(string) error {
		t.Error("view opened a browser")
		return nil
	})
	var out bytes.Buffer
	cmd.SetOut(&out)
	cmd.SetErr(io.Discard)
	// The root command silences both; a bare command prints its usage.
	cmd.SilenceUsage = true
	cmd.SilenceErrors = true
	cmd.SetArgs(args)
	err := cmd.Execute()
	return out.String(), err
}

// viewJSONProjectName returns the name view --json gave its source; the
// user-level document starts it with "user (".
func viewJSONProjectName(t *testing.T, out string) string {
	t.Helper()
	var view overview.View
	if err := json.Unmarshal([]byte(out), &view); err != nil {
		t.Fatalf("output is not an overview: %v\n%s", err, out)
	}
	return view.Snapshot.Project.Name
}

func TestView_ExplicitProjectScopeOutsideAProjectIsAMissingConfig(t *testing.T) {
	userOverviewHome(t)
	testutil.Chdir(t, t.TempDir())

	for _, args := range [][]string{{"--json", "--scope", "project"}, {"--scope", "project"}} {
		out, err := viewWithoutBrowser(t, args...)
		if err == nil || errs.CodeOf(err) != errs.CodeConfigMissing {
			t.Errorf("view %v: err = %v, want %s\n%s", args, err, errs.CodeConfigMissing, out)
			continue
		}
		if out != "" {
			t.Errorf("view %v printed output for a project that is not there:\n%s", args, out)
		}
		if text := ErrorText(err); !strings.Contains(text, "agnostic-ai init") {
			t.Errorf("view %v lost the init hint:\n%s", args, text)
		}
	}

	out, err := viewWithoutBrowser(t, "--json")
	if err != nil {
		t.Fatalf("bare view --json outside a project: %v", err)
	}
	if name := viewJSONProjectName(t, out); !strings.HasPrefix(name, "user (") {
		t.Errorf("bare view --json outside a project read %q, want the user-level document", name)
	}
}

func TestView_JSONRejectsAddr(t *testing.T) {
	userOverviewHome(t)
	projectWithSubfolder(t)

	for _, addr := range []string{"127.0.0.1:1", "bogus"} {
		out, err := viewWithoutBrowser(t, "--json", "--addr", addr)
		if err == nil || errs.CodeOf(err) != errs.CodeFlagConflict {
			t.Errorf("view --json --addr %s: err = %v, want %s", addr, err, errs.CodeFlagConflict)
		}
		if out != "" {
			t.Errorf("view --json --addr %s printed a document:\n%s", addr, out)
		}
	}
}

func TestView_ExplicitProjectScopeInASubfolderReadsTheProject(t *testing.T) {
	userOverviewHome(t)
	projectWithSubfolder(t)

	out, err := viewWithoutBrowser(t, "--json", "--scope", "project")
	if err != nil {
		t.Fatalf("view --json --scope project in a subfolder: %v", err)
	}
	if name := viewJSONProjectName(t, out); strings.HasPrefix(name, "user (") {
		t.Errorf("view --json --scope project read %q, want the project", name)
	}
}
