package integration

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

func TestRoundTrip_OpenCodeAgentPermissionOrder(t *testing.T) {
	binary := builtBinary(t)
	t.Setenv("AGNOSTIC_AI_HOME", t.TempDir())
	t.Setenv("AGNOSTIC_AI_NO_UPDATE_CHECK", "1")
	dir := testutil.TempCwd(t)
	must(t, os.WriteFile(filepath.Join(dir, "agnostic-ai.yaml"), []byte("version: 1\ntargets: [opencode]\n"), 0o644))
	path := filepath.Join(dir, ".opencode/agents/reviewer.md")
	must(t, os.MkdirAll(filepath.Dir(path), 0o755))
	permission := "permission:\n  read:\n    secrets/public/*: allow\n    secrets/*: deny\n  bash:\n    git status: allow\n    git *: ask\n  github_create_issue: allow\n  github_*: deny\n"
	native := "---\ndescription: Review project files\n" + permission + "---\nReview.\n"
	must(t, os.WriteFile(path, []byte(native), 0o644))

	run := func(args ...string) {
		t.Helper()
		cmd := exec.Command(binary, args...)
		cmd.Dir = dir
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("%v: %v\n%s", args, err, out)
		}
	}
	run("import", "opencode")
	imported, err := os.ReadFile(filepath.Join(dir, ".agnostic-ai/agents/reviewer.md"))
	must(t, err)
	want := strings.Replace(native, permission, permission+"x-opencode:\n  mode: null\n", 1)
	if string(imported) != want {
		t.Errorf("import changed native agent:\n%s", imported)
	}
	run("sync")
	got, err := os.ReadFile(path)
	must(t, err)
	if strings.Contains(string(got), "mode:") {
		t.Errorf("sync added a mode to the native agent:\n%s", got)
	}
	if !strings.Contains(string(got), permission) {
		t.Errorf("sync reordered native permissions:\n%s", got)
	}
	run("sync", "--check")
	run("lint")
}
