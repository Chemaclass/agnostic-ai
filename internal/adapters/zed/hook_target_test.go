package zed

import (
	"io"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/adapters/internal/adaptertest"
	"github.com/chemaclass/agnostic-ai/internal/adapters/internal/emit"
	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/spec"
	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

func emitTargetHooks(t *testing.T, cfg *config.Config, entries ...spec.Entry) {
	t.Helper()
	testutil.TempCwd(t)
	if err := New().Emit(emit.NewSession(emit.NewNotes(io.Discard)), spec.NewBundle(entries), cfg, false); err != nil {
		t.Fatal(err)
	}
}

func TestEmit_HookTasksCarryTheTargetEnv(t *testing.T) {
	cfg := &config.Config{Outputs: map[string]config.Output{"zed": {TasksFile: ".zed/tasks.json"}}}
	emitTargetHooks(t, cfg,
		spec.Entry{Kind: spec.KindHook, Name: "fmt", Meta: map[string]any{"event": "PostToolUse", "command": "gofmt -w ."}},
		spec.Entry{Kind: spec.KindHook, Name: "own", Meta: map[string]any{"event": "PostToolUse", "command": "lint", "x-zed": map[string]any{"env": map[string]any{"FOO": "bar"}}}},
	)
	got := adaptertest.ReadFile(t, ".zed/tasks.json")
	if n := strings.Count(got, `"AGNOSTIC_AI_TARGET": "zed"`); n != 2 {
		t.Errorf("target env on %d tasks, want 2:\n%s", n, got)
	}
	adaptertest.AssertContainsAll(t, got, `"FOO": "bar"`)
}
