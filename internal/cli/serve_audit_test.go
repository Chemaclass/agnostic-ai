package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/errs"
	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

func TestServe_FailsBeforeListeningOutsideAProject(t *testing.T) {
	silence(t)
	t.Setenv(envUserRoot, t.TempDir())
	project := t.TempDir()
	writeFile(t, filepath.Join(project, "agnostic-ai.yaml"), "version: 1\ntargets: [claude]\n")
	sub := filepath.Join(project, "sub")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	for name, dir := range map[string]string{"empty folder": t.TempDir(), "project subfolder": sub} {
		testutil.Chdir(t, dir)
		out, err := runCLI(t, "serve", "--addr", "127.0.0.1:0")
		if errs.CodeOf(err) != errs.CodeConfigMissing || strings.Contains(out, "Serving") {
			t.Errorf("%s: error = %v, output %q; want AAI-003 and no listener", name, err, out)
		}
	}
}

func TestServe_StartsWithAConfigErrorThePageReports(t *testing.T) {
	silence(t)
	t.Setenv(envUserRoot, t.TempDir())
	testutil.Chdir(t, t.TempDir())
	writeFile(t, "agnostic-ai.yaml", "version: 1\ntargets: [not-a-tool]\n")
	root := NewRootCmd("test")
	var out strings.Builder
	root.SetOut(&out)
	root.SetErr(&out)
	root.SetIn(strings.NewReader(""))
	root.SetArgs([]string{"serve", "--api-only", "--addr", "127.0.0.1:0", "--stop-with-stdin"})
	if err := root.Execute(); err != nil || !strings.Contains(out.String(), "Serving agnostic-ai at ") {
		t.Errorf("serve with an invalid config = %q, %v; want it to start as before", out.String(), err)
	}
}
