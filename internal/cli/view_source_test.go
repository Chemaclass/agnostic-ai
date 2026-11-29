package cli

import (
	"bytes"
	"encoding/json"
	"io"
	"net"
	"os"
	"path/filepath"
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

func TestView_JSONValidatesAddrAndAcceptsAValidOne(t *testing.T) {
	userOverviewHome(t)
	projectWithSubfolder(t)

	for _, addr := range []string{"bogus", "example.com:4310", "0.0.0.0:4310", "127.0.0.1:65536"} {
		out, jsonErr := viewWithoutBrowser(t, "--json", "--addr", addr)
		_, serveErr := viewWithoutBrowser(t, "--addr", addr)
		if jsonErr == nil || serveErr == nil || jsonErr.Error() != serveErr.Error() {
			t.Errorf("view --json --addr %s: err = %v, want the error without --json: %v", addr, jsonErr, serveErr)
		}
		if out != "" {
			t.Errorf("view --json --addr %s printed a document:\n%s", addr, out)
		}
	}

	out, err := viewWithoutBrowser(t, "--json", "--addr", "127.0.0.1:1")
	if err != nil {
		t.Fatalf("view --json with a valid --addr: %v", err)
	}
	if name := viewJSONProjectName(t, out); strings.HasPrefix(name, "user (") {
		t.Errorf("view --json with a valid --addr read %q, want the project", name)
	}
}

func TestView_DirWithoutConfigNamesItAndTheProjectAbove(t *testing.T) {
	userOverviewHome(t)
	root := projectWithSubfolder(t)
	testutil.Chdir(t, root)

	for _, args := range [][]string{{"--json", "--dir", "sub"}, {"--dir", "sub"}} {
		_, err := viewWithoutBrowser(t, args...)
		if err == nil || errs.CodeOf(err) != errs.CodeConfigMissing {
			t.Errorf("view %v: err = %v, want %s", args, err, errs.CodeConfigMissing)
			continue
		}
		if !strings.HasSuffix(err.Error(), " in sub") {
			t.Errorf("view %v does not name the folder passed: %v", args, err)
		}
		text := ErrorText(err)
		if !strings.Contains(text, "inside the agnostic-ai project at "+root+"; pass --dir "+root) || strings.Contains(text, "agnostic-ai init") {
			t.Errorf("view %v should point at %s and not at init:\n%s", args, root, text)
		}
	}
}

func TestView_DirInTheUserConfigurationPointsToUserScope(t *testing.T) {
	home := userOverviewHome(t)
	source := filepath.Join(home, "source")
	local := filepath.Join(source, "local")
	writeFile(t, filepath.Join(local, "agnostic-ai.yaml"), "targets: [codex]\n")
	writeFile(t, filepath.Join(local, "rules", "local-rule.md"), "---\nname: local-rule\n---\nLocal instructions.\n")
	testutil.Chdir(t, t.TempDir())

	for _, dir := range []string{filepath.Join(local, "rules"), filepath.Join(source, "skills")} {
		for _, args := range [][]string{{"--json", "--dir", dir}, {"--dir", dir}} {
			_, err := viewWithoutBrowser(t, args...)
			if err == nil || errs.CodeOf(err) != errs.CodeConfigMissing {
				t.Errorf("view %v: err = %v, want %s", args, err, errs.CodeConfigMissing)
				continue
			}
			text := ErrorText(err)
			if !strings.Contains(text, "agnostic-ai view --scope user") || strings.Contains(text, "pass --dir") || strings.Contains(text, "agnostic-ai init") {
				t.Errorf("view %v should point to --scope user only:\n%s", args, text)
			}
		}
	}
}

func TestView_DirInAProjectBelowTheUserLayerPointsToThatProject(t *testing.T) {
	home := userOverviewHome(t)
	local := filepath.Join(home, "source", "local")
	writeFile(t, filepath.Join(local, "agnostic-ai.yaml"), "targets: [codex]\n")
	project := filepath.Join(local, "projects", "service")
	writeFile(t, filepath.Join(project, "agnostic-ai.yaml"), "version: 1\ntargets: [claude]\n")
	sub := filepath.Join(project, "src")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	testutil.Chdir(t, t.TempDir())
	want := canonicalDir(project)

	for _, args := range [][]string{{"--json", "--dir", sub}, {"--dir", sub}} {
		_, err := viewWithoutBrowser(t, args...)
		if err == nil || errs.CodeOf(err) != errs.CodeConfigMissing {
			t.Errorf("view %v: err = %v, want %s", args, err, errs.CodeConfigMissing)
			continue
		}
		text := ErrorText(err)
		if !strings.Contains(text, "inside the agnostic-ai project at "+want+"; pass --dir "+want) || strings.Contains(text, "--scope user") {
			t.Errorf("view %v should point to the project at %s:\n%s", args, want, text)
		}
	}
}

func TestView_DirWithoutConfigOrProjectAboveKeepsTheInitHint(t *testing.T) {
	userOverviewHome(t)
	// The working directory sits in a project; the folder passed does not.
	projectWithSubfolder(t)
	elsewhere := t.TempDir()

	_, err := viewWithoutBrowser(t, "--json", "--dir", elsewhere)
	if err == nil || errs.CodeOf(err) != errs.CodeConfigMissing {
		t.Fatalf("view --json --dir %s: err = %v, want %s", elsewhere, err, errs.CodeConfigMissing)
	}
	if !strings.HasSuffix(err.Error(), " in "+elsewhere) {
		t.Errorf("error does not name the folder passed: %v", err)
	}
	if text := ErrorText(err); !strings.Contains(text, "agnostic-ai init") || strings.Contains(text, "inside the agnostic-ai project") {
		t.Errorf("a folder outside any project got the subfolder hint:\n%s", text)
	}
}

func TestView_HelpPointsToServeForNoBrowser(t *testing.T) {
	out, err := viewWithoutBrowser(t, "--help")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "To serve without opening a browser, run `agnostic-ai serve`.") {
		t.Errorf("view --help does not point to serve:\n%s", out)
	}
}

func TestValidateServeAddr_RefusesOnlyPortsTheListenerRefuses(t *testing.T) {
	for _, addr := range []string{"127.0.0.1:65536", "127.0.0.1:-1", "127.0.0.1:99999", "127.0.0.1:no-such-service", "[::1]:65536"} {
		if err := validateServeAddr(addr); err == nil {
			t.Errorf("accepted %s", addr)
		}
		if ln, err := net.Listen("tcp", addr); err == nil {
			_ = ln.Close()
			t.Errorf("the listener takes %s, so the check must too", addr)
		}
	}
	// An empty port and port 0 ask for any free port; a service name is
	// looked up. The listener takes all of them.
	for _, addr := range []string{"127.0.0.1:", "127.0.0.1:0", "127.0.0.1:00", "127.0.0.1:65535", "127.0.0.1:http"} {
		if err := validateServeAddr(addr); err != nil {
			t.Errorf("refused %s: %v", addr, err)
		}
	}
	for _, addr := range []string{"127.0.0.1:", "127.0.0.1:0", "127.0.0.1:00"} {
		ln, err := net.Listen("tcp", addr)
		if err != nil {
			t.Errorf("the listener refuses %s: %v", addr, err)
			continue
		}
		_ = ln.Close()
	}
}

func TestView_ExplicitProjectScopeInTheUserSourceIsAMissingConfig(t *testing.T) {
	home := userOverviewHome(t)
	source := filepath.Join(home, "source")

	for _, cwd := range []string{source, filepath.Join(source, "skills")} {
		testutil.Chdir(t, cwd)
		out, err := viewWithoutBrowser(t, "--json", "--scope", "project")
		if err == nil || errs.CodeOf(err) != errs.CodeConfigMissing {
			t.Errorf("view --json --scope project in %s: err = %v, want %s\n%s", cwd, err, errs.CodeConfigMissing, out)
			continue
		}
		if out != "" {
			t.Errorf("view --json --scope project in %s printed a document:\n%s", cwd, out)
		}
		if text := ErrorText(err); !strings.Contains(text, "user configuration") || !strings.Contains(text, "--scope user") || strings.Contains(text, "agnostic-ai init") {
			t.Errorf("error in %s should name the user configuration and not init:\n%s", cwd, text)
		}

		out, err = viewWithoutBrowser(t, "--json")
		if err != nil {
			t.Errorf("bare view --json in %s: %v", cwd, err)
			continue
		}
		if name := viewJSONProjectName(t, out); !strings.HasPrefix(name, "user (") {
			t.Errorf("bare view --json in %s read %q, want the user-level document", cwd, name)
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
