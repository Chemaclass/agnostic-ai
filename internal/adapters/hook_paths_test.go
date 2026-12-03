package adapters

import (
	"os"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/adapters/internal/emit"
	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/spec"
)

type hookPathTestAdapter struct {
	Adapter
}

func (hookPathTestAdapter) Name() string { return "hook-path-test" }

func (hookPathTestAdapter) HookPaths() emit.HookPaths {
	return emit.HookPaths{ScriptsDir: ".test-tool/native", ProjectRootVariable: "TEST_PROJECT_ROOT"}
}

func (a hookPathTestAdapter) Emit(sess *emit.Session, b spec.Bundle, _ *config.Config, dryRun bool) error {
	command, _ := b.Hooks[0].Meta["command"].(string)
	command = emit.RewriteHookPath(command, a.Name())
	return sess.WriteFile("hooks.txt", command, dryRun)
}

func TestHookPaths_UseRegisteredAdapterPathsWhenEmitting(t *testing.T) {
	t.Chdir(t.TempDir())
	a := hookPathTestAdapter{registry["claude"]}
	registry[a.Name()] = a
	t.Cleanup(func() { delete(registry, a.Name()) })

	hook := spec.Entry{Kind: spec.KindHook, Name: "guard", Meta: map[string]any{
		"event":   "PreToolUse",
		"command": `sh "${CLAUDE_PROJECT_DIR}/.agnostic-ai/scripts/guard.sh" && sh "${TEST_PROJECT_ROOT}/.agnostic-ai/scripts/guard.sh"`,
	}}
	if err := EmitWithProvenance(NewSession(), a, spec.NewBundle([]spec.Entry{hook}), &config.Config{}, false); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile("hooks.txt")
	if err != nil {
		t.Fatal(err)
	}
	want := `sh "${TEST_PROJECT_ROOT}/.test-tool/native/guard.sh" && sh "${TEST_PROJECT_ROOT}/.test-tool/native/guard.sh"` + "\n"
	if string(got) != want {
		t.Errorf("emitted hook = %q, want %q", got, want)
	}
}
