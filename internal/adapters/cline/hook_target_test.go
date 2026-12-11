package cline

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

// Cline runs each generated event script with bash on every platform.
func TestEmit_HookScriptExportsTheTarget(t *testing.T) {
	emitTargetHooks(t, &config.Config{}, spec.Entry{Kind: spec.KindHook, Name: "guard", Meta: map[string]any{"event": "PreToolUse", "command": "guard.sh"}})
	got := adaptertest.ReadFile(t, ".clinerules/hooks/PreToolUse")
	adaptertest.AssertContainsAll(t, got, "set -e\nexport AGNOSTIC_AI_TARGET=cline\n", "\n(\nset -e\nguard.sh\n)")
}
