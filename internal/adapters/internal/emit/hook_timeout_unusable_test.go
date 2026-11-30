package emit

import (
	"math"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/spec"
)

// A negative or non-numeric timeout is left out with a note. A usable
// one, also from the target's override, stays as written.
func TestTargetHooksForEmit_LeavesOutATimeoutNoToolCanUse(t *testing.T) {
	buf := &strings.Builder{}
	prev := Warner()
	SetWarner(buf)
	t.Cleanup(func() { SetWarner(prev) })
	ResetCoverageNotes()
	t.Cleanup(ResetCoverageNotes)

	hook := func(name string, timeout any, override any) spec.Entry {
		meta := map[string]any{"event": "Stop", "command": "x", "timeout": timeout}
		if override != nil {
			meta["x-claude"] = map[string]any{"timeout": override}
		}
		return spec.Entry{Kind: spec.KindHook, Name: name, Meta: meta}
	}
	in := []spec.Entry{
		hook("negative", -5, nil), hook("text", "ten", nil), hook("list", []any{1}, nil),
		hook("fine", 30, nil), hook("quoted", "30", nil), hook("zero", 0, nil),
		hook("override-bad", 30, -1), hook("override-good", -5, 10), hook("fraction", 0.5, nil), hook("exponent", "1e2", nil), hook("infinite", math.Inf(1), nil),
	}
	out := TargetHooksForEmit("claude", in)
	for i, want := range []bool{false, false, false, true, true, true, false, true, true, false, false} {
		if _, kept := out[i].Meta["timeout"]; kept != want {
			t.Errorf("%s: timeout kept = %v, want %v", in[i].Name, kept, want)
		}
	}
	if native, _ := out[6].Meta["x-claude"].(map[string]any); native["timeout"] != nil {
		t.Errorf("the override block must lose the timeout too: %v", native)
	}
	if native, _ := in[6].Meta["x-claude"].(map[string]any); native["timeout"] != -1 {
		t.Errorf("the spec's own override must stay as written: %v", native)
	}
	if in[0].Meta["timeout"] != -5 {
		t.Error("the spec's own meta must stay as written")
	}
	FlushCoverageNotes()
	if got := buf.String(); !strings.Contains(got, "timeout") || !strings.Contains(got, "6 hook") {
		t.Errorf("want one note counting 6 hooks, got: %q", got)
	}
}

func TestTargetHooks_DropsTheTimeoutWithoutANote(t *testing.T) {
	buf := &strings.Builder{}
	prev := Warner()
	SetWarner(buf)
	t.Cleanup(func() { SetWarner(prev) })
	ResetCoverageNotes()
	t.Cleanup(ResetCoverageNotes)
	out := TargetHooks("claude", []spec.Entry{{Kind: spec.KindHook, Name: "h", Meta: map[string]any{"event": "Stop", "command": "x", "timeout": -5}}})
	FlushCoverageNotes()
	if _, kept := out[0].Meta["timeout"]; kept || buf.Len() != 0 {
		t.Errorf("want the timeout dropped and no note, got %v and %q", out[0].Meta, buf.String())
	}
}

// hook run resolves one hook at a time and must see what sync wrote.
// OpenCode refuses a bad timeout itself, so it gets the value as written.
func TestTargetHook_SingleHookDropsTheTimeoutExceptWhereTheAdapterChecks(t *testing.T) {
	h := spec.Entry{Kind: spec.KindHook, Name: "h", Meta: map[string]any{"event": "Stop", "command": "x", "timeout": "ten"}}
	if _, kept := TargetHook("cursor", h).Meta["timeout"]; kept {
		t.Error("cursor must not get a timeout it cannot read")
	}
	for _, target := range []string{"opencode", "kimi"} {
		if TargetHook(target, h).Meta["timeout"] != "ten" {
			t.Errorf("%s validates the timeout itself and must get it as written", target)
		}
	}
}
