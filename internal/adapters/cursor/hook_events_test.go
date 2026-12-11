package cursor

import (
	"io"
	"os"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/adapters/internal/adaptertest"
	"github.com/chemaclass/agnostic-ai/internal/adapters/internal/emit"
	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/spec"
	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

func claudeEventHook() spec.Entry {
	return spec.Entry{Kind: spec.KindHook, Name: "protect", Path: ".agnostic-ai/hooks/protect.yaml", Meta: map[string]any{
		"event": "PreToolUse", "matcher": "Bash", "command": "cat >/dev/null; exit 2",
	}}
}

// Cursor's hooks.json has no PreToolUse key, so sync leaves the hook
// out there and keeps the ones Cursor runs.
func TestEmit_Hook_LeavesOutAnEventCursorDoesNotHave(t *testing.T) {
	notes := emit.NewNotes(io.Discard)
	emitTargetHooks(t, notes, &config.Config{}, claudeEventHook(), spec.Entry{Kind: spec.KindHook, Name: "audit", Meta: map[string]any{
		"event": "beforeShellExecution", "command": "./audit.sh",
	}})
	got := adaptertest.ReadFile(t, ".cursor/hooks.json")
	if strings.Contains(got, "PreToolUse") || strings.Contains(got, "exit 2") {
		t.Errorf("hooks.json must not carry an event Cursor ignores:\n%s", got)
	}
	adaptertest.AssertContainsAll(t, got, `"beforeShellExecution": [`, `"command": "./audit.sh"`)
	if !notes.OmittedEntry(target, spec.KindHook, "protect") {
		t.Error("the skipped hook must be recorded as left out")
	}
}

// A file with only such a hook gets no hooks file at all, not even the
// sessionStart hook that names the target.
func TestEmit_Hook_OnlyAnEventCursorDoesNotHaveWritesNoHooksFile(t *testing.T) {
	emitTargetHooks(t, emit.NewNotes(io.Discard), &config.Config{OnUnsupported: emit.OnUnsupportedSilent}, claudeEventHook())
	if _, err := os.Stat(".cursor/hooks.json"); !os.IsNotExist(err) {
		t.Errorf("no hook Cursor runs, so no hooks file: %v", err)
	}
}

func TestEmit_Hook_EventCursorDoesNotHaveFailsUnderOnUnsupportedError(t *testing.T) {
	testutil.TempCwd(t)
	err := New().Emit(emit.NewSession(emit.NewNotes(io.Discard)), spec.NewBundle([]spec.Entry{claudeEventHook()}), &config.Config{OnUnsupported: emit.OnUnsupportedError}, false)
	const want = `.agnostic-ai/hooks/protect.yaml: cursor: hook "protect" skipped (Cursor has no PreToolUse event); use on: with a portable event, or set x-cursor.event`
	if err == nil || err.Error() != want {
		t.Errorf("err = %v, want %q", err, want)
	}
}

func TestDroppedHookEvent(t *testing.T) {
	cases := []struct {
		name string
		meta map[string]any
		want string
	}{
		{"claude event with a command", map[string]any{"event": "PreToolUse", "command": "x"}, "PreToolUse"},
		{"claude event with a prompt", map[string]any{"event": "Stop", "type": "prompt", "prompt": "Check."}, "Stop"},
		{"cursor event", map[string]any{"event": "preToolUse", "command": "x"}, ""},
		{"no handler", map[string]any{"event": "PreToolUse"}, ""},
		{"empty prompt", map[string]any{"event": "Stop", "type": "prompt"}, ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := DroppedHookEvent(spec.Entry{Kind: spec.KindHook, Meta: c.meta}); got != c.want {
				t.Errorf("DroppedHookEvent = %q, want %q", got, c.want)
			}
		})
	}
}
