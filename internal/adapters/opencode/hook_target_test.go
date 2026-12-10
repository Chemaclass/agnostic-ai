package opencode

import (
	"io"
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

// Bun's `$` replaces the environment given to `.env()`, so the plugin
// spreads process.env, and never touches the `$` other plugins share.
func TestEmit_PluginRunsCommandsWithTheTargetEnv(t *testing.T) {
	emitTargetHooks(t, &config.Config{}, spec.Entry{Kind: spec.KindHook, Name: "guard", Meta: map[string]any{"event": "tool.execute.before", "command": "guard.sh"}})
	got := adaptertest.ReadFile(t, ".opencode/plugins/guard.ts")
	adaptertest.AssertContainsAll(t, got, `.env({ ...process.env, AGNOSTIC_AI_TARGET: "opencode" })`)
}
