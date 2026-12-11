package qoder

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

func TestEmit_HookEntriesCarryTheTargetEnv(t *testing.T) {
	emitTargetHooks(t, &config.Config{},
		spec.Entry{Kind: spec.KindHook, Name: "shell", Meta: map[string]any{"event": "PreToolUse", "command": "guard.sh"}},
		spec.Entry{Kind: spec.KindHook, Name: "exec", Meta: map[string]any{"event": "Stop", "command": "node", "args": []any{"done.js"}}},
	)
	got := adaptertest.ReadFile(t, ".qoder/settings.json")
	if n := strings.Count(got, `"AGNOSTIC_AI_TARGET": "qoder"`); n != 2 {
		t.Errorf("target env on %d entries, want 2:\n%s", n, got)
	}
	adaptertest.AssertContainsAll(t, got, `"command": "guard.sh"`, `"command": "node"`)
}
