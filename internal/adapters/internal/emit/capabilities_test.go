package emit

import (
	"io"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/spec"
)

func TestReportUnsupported_FlushGroupsByKind(t *testing.T) {
	notes, buf := newTestNotes()
	b := spec.Bundle{
		Hooks: []spec.Entry{{Name: "h1"}, {Name: "h2"}, {Name: "h3"}, {Name: "h4"}},
	}
	for _, target := range []string{"aider", "cline", "cursor"} {
		caps := Capabilities{Target: target, Supports: []spec.Kind{spec.KindRule}}
		if err := ReportUnsupported(caps, b, OnUnsupportedWarn, NewSession(notes)); err != nil {
			t.Fatal(err)
		}
	}
	if buf.Len() != 0 {
		t.Fatalf("warnings must buffer until flush, got early output: %s", buf)
	}
	notes.FlushCapabilityWarnings()
	got := buf.String()
	want := "  ! 4 hooks unsupported by aider, cline, cursor\n"
	if !strings.Contains(got, want) {
		t.Errorf("expected grouped line %q, got:\n%s", want, got)
	}
	if strings.Count(got, "hooks unsupported") != 1 {
		t.Errorf("expected exactly one hooks line after flush, got:\n%s", got)
	}
}

func TestReportUnsupported_DedupTargetKindWithinFlush(t *testing.T) {
	notes, buf := newTestNotes()
	caps := Capabilities{Target: "aider", Supports: []spec.Kind{spec.KindRule}}
	b := spec.Bundle{Hooks: []spec.Entry{{Name: "h1"}}}
	for range 3 {
		if err := ReportUnsupported(caps, b, OnUnsupportedWarn, NewSession(notes)); err != nil {
			t.Fatal(err)
		}
	}
	notes.FlushCapabilityWarnings()
	got := buf.String()
	if strings.Count(got, "hook unsupported") != 1 {
		t.Errorf("expected single warning line for repeat reports of same (target, kind), got:\n%s", got)
	}
}

func TestReportUnsupported_PrintsSuppressionHintOnce(t *testing.T) {
	notes, buf := newTestNotes()
	caps := Capabilities{Target: "aider", Supports: []spec.Kind{spec.KindRule}}
	b := spec.Bundle{
		Hooks:    []spec.Entry{{Name: "h1"}},
		Commands: []spec.Entry{{Name: "c1"}},
	}
	if err := ReportUnsupported(caps, b, OnUnsupportedWarn, NewSession(notes)); err != nil {
		t.Fatal(err)
	}
	notes.FlushCapabilityWarnings()
	if strings.Count(buf.String(), "on-unsupported: silent") != 1 {
		t.Errorf("expected suppression hint exactly once per flush, got:\n%s", buf.String())
	}
}

func TestReportUnsupported_PluralizesCorrectly(t *testing.T) {
	notes, buf := newTestNotes()
	caps := Capabilities{Target: "aider", Supports: []spec.Kind{spec.KindRule}}
	b := spec.Bundle{Hooks: []spec.Entry{{Name: "h1"}}}
	if err := ReportUnsupported(caps, b, OnUnsupportedWarn, NewSession(notes)); err != nil {
		t.Fatal(err)
	}
	notes.FlushCapabilityWarnings()
	if !strings.Contains(buf.String(), "1 hook unsupported by aider") {
		t.Errorf("expected singular 'hook' for n=1, got:\n%s", buf.String())
	}
}

func TestReportUnsupported_SilentSkipsAll(t *testing.T) {
	notes, buf := newTestNotes()
	caps := Capabilities{Target: "aider", Supports: []spec.Kind{spec.KindRule}}
	b := spec.Bundle{Hooks: []spec.Entry{{Name: "h1"}}}
	if err := ReportUnsupported(caps, b, OnUnsupportedSilent, NewSession(notes)); err != nil {
		t.Fatal(err)
	}
	notes.FlushCapabilityWarnings()
	if buf.Len() != 0 {
		t.Errorf("silent mode must produce no output, got: %s", buf.String())
	}
}

func TestCapabilityWarningsDigest_StableAcrossOrder(t *testing.T) {
	notes := NewNotes(io.Discard)
	bA := spec.Bundle{Hooks: []spec.Entry{{Name: "h"}, {Name: "h2"}}}
	for _, target := range []string{"aider", "cline"} {
		caps := Capabilities{Target: target, Supports: []spec.Kind{spec.KindRule}}
		_ = ReportUnsupported(caps, bA, OnUnsupportedWarn, NewSession(notes))
	}
	first := notes.CapabilityWarningsDigest()
	notes.ResetCapabilityWarnings()
	// Reverse the order of adapters; digest must be identical.
	for _, target := range []string{"cline", "aider"} {
		caps := Capabilities{Target: target, Supports: []spec.Kind{spec.KindRule}}
		_ = ReportUnsupported(caps, bA, OnUnsupportedWarn, NewSession(notes))
	}
	second := notes.CapabilityWarningsDigest()
	if first == "" || first != second {
		t.Errorf("digest must be stable across input order, got %q vs %q", first, second)
	}
}

func TestCapabilityWarningsDigest_EmptyWhenNoPending(t *testing.T) {
	notes := NewNotes(io.Discard)
	if got := notes.CapabilityWarningsDigest(); got != "" {
		t.Errorf("expected empty digest with no pending warnings, got %q", got)
	}
}

func TestCapabilityWarningsDigest_ChangesWithCount(t *testing.T) {
	notes := NewNotes(io.Discard)
	caps := Capabilities{Target: "aider", Supports: []spec.Kind{spec.KindRule}}
	_ = ReportUnsupported(caps, spec.Bundle{Hooks: []spec.Entry{{Name: "h"}}}, OnUnsupportedWarn, NewSession(notes))
	one := notes.CapabilityWarningsDigest()
	notes.ResetCapabilityWarnings()
	_ = ReportUnsupported(caps, spec.Bundle{Hooks: []spec.Entry{{Name: "h"}, {Name: "h2"}}}, OnUnsupportedWarn, NewSession(notes))
	two := notes.CapabilityWarningsDigest()
	if one == two {
		t.Errorf("digest must change when count changes, got identical %q", one)
	}
}

func TestReportUnsupported_FlushClearsBuffer(t *testing.T) {
	notes, buf := newTestNotes()
	caps := Capabilities{Target: "aider", Supports: []spec.Kind{spec.KindRule}}
	b := spec.Bundle{Hooks: []spec.Entry{{Name: "h1"}}}
	if err := ReportUnsupported(caps, b, OnUnsupportedWarn, NewSession(notes)); err != nil {
		t.Fatal(err)
	}
	notes.FlushCapabilityWarnings()
	first := buf.String()
	notes.FlushCapabilityWarnings()
	if buf.String() != first {
		t.Errorf("second flush should be no-op, got extra output:\n%s", buf.String())
	}
}

func droppedAgentFieldNotes(t *testing.T, c Capabilities, agents ...spec.Entry) string {
	t.Helper()
	notes, buf := newTestNotes()
	c.Supports = []spec.Kind{spec.KindAgent}
	if err := ReportUnsupported(c, spec.Bundle{Agents: agents}, OnUnsupportedWarn, NewSession(notes)); err != nil {
		t.Fatal(err)
	}
	notes.FlushCoverageNotes()
	return buf.String()
}

// A target without a per-agent key for effort or mcpServers must say so,
// instead of dropping the field silently on some targets and noting it on
// others (#1072).
func TestReportUnsupported_NotesDroppedAgentFields(t *testing.T) {
	got := droppedAgentFieldNotes(t, Capabilities{Target: "kilo"},
		spec.Entry{Name: "a", Meta: map[string]any{"effort": "high", "mcpServers": []any{"github"}}},
		spec.Entry{Name: "b", Meta: map[string]any{"effort": "low"}},
		spec.Entry{Name: "c", Meta: map[string]any{}},
	)
	for _, want := range []string{
		"`effort` on 2 agents has no effect on kilo (the agent file has no reasoning effort key)",
		"`mcpServers` on 1 agent has no effect on kilo (the agent file has no MCP server list)",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in:\n%s", want, got)
		}
	}
}

func TestReportUnsupported_NotesDroppedTurnLimitAndBackground(t *testing.T) {
	got := droppedAgentFieldNotes(t, Capabilities{Target: "codex"},
		spec.Entry{Name: "a", Meta: map[string]any{"maxTurns": 10, "background": true}},
		spec.Entry{Name: "b", Meta: map[string]any{"background": false}},
	)
	for _, want := range []string{
		"`maxTurns` on 1 agent has no effect on codex (the agent file has no turn limit key)",
		"`background` on 1 agent has no effect on codex (the agent file has no background run key)",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in:\n%s", want, got)
		}
	}
}

func TestReportUnsupported_AgentFieldsCarriedOrPassedThroughStaySilent(t *testing.T) {
	agents := []spec.Entry{
		{Name: "a", Meta: map[string]any{"effort": map[string]any{"claude": "xhigh"}}},
		{Name: "b", Meta: map[string]any{"mcpServers": []any{"github"}, "x-kiro": map[string]any{"mcpServers": map[string]any{}}}},
	}
	if got := droppedAgentFieldNotes(t, Capabilities{Target: "claude", AgentFields: []string{"effort", "mcpServers"}}, agents...); got != "" {
		t.Errorf("claude carries both fields, got notes:\n%s", got)
	}
	// effort resolves to nothing for kiro, and x-kiro.mcpServers writes the
	// native key, so neither field is dropped.
	if got := droppedAgentFieldNotes(t, Capabilities{Target: "kiro"}, agents...); got != "" {
		t.Errorf("kiro drops nothing here, got notes:\n%s", got)
	}
}

func TestReportUnsupported_AgentFieldReasonOverridesDefault(t *testing.T) {
	got := droppedAgentFieldNotes(t, Capabilities{Target: "kiro", AgentFieldReasons: map[string]string{"mcpServers": "set x-kiro.mcpServers"}},
		spec.Entry{Name: "a", Meta: map[string]any{"mcpServers": []any{"github"}}})
	if !strings.Contains(got, "`mcpServers` on 1 agent has no effect on kiro (set x-kiro.mcpServers)") {
		t.Errorf("expected the target reason, got:\n%s", got)
	}
}

// The hint names the real fix first: a warning about a target nobody uses
// goes away when the target leaves `targets:`. Silencing is the fallback.
func TestFlushCapabilityWarnings_HintSuggestsDroppingUnusedTargets(t *testing.T) {
	notes, buf := newTestNotes()
	caps := Capabilities{Target: "aider", Supports: []spec.Kind{spec.KindRule}}
	if err := ReportUnsupported(caps, spec.Bundle{Hooks: []spec.Entry{{Name: "h1"}}}, OnUnsupportedWarn, NewSession(notes)); err != nil {
		t.Fatal(err)
	}
	notes.FlushCapabilityWarnings()
	got := buf.String()
	for _, want := range []string{"remove targets you do not use from `targets:`", "`on-unsupported: silent`"} {
		if !strings.Contains(got, want) {
			t.Errorf("hint should mention %q, got:\n%s", want, got)
		}
	}
}

func TestReportUnsupported_NotesDroppedReadonly(t *testing.T) {
	got := droppedAgentFieldNotes(t, Capabilities{Target: "gemini"},
		spec.Entry{Name: "reviewer", Meta: map[string]any{"readonly": true}},
		spec.Entry{Name: "writer", Meta: map[string]any{"readonly": false}},
		spec.Entry{Name: "default"},
		spec.Entry{Name: "target-only", Meta: map[string]any{"x-gemini": map[string]any{"readonly": true}}},
		spec.Entry{Name: "cleared", Meta: map[string]any{"readonly": true, "x-gemini": map[string]any{"readonly": nil}}},
	)
	want := "`readonly` on 2 agents has no effect on gemini (the agent file has no read-only mode)"
	if !strings.Contains(got, want) {
		t.Errorf("missing readonly coverage note: %s", got)
	}
}

// The native key a note recommends counts as handling the field (#3052).
func TestReportUnsupported_NativeKeyUnderTargetBlockSilencesTheNote(t *testing.T) {
	caps := Capabilities{Target: "openhands", AgentFieldNativeKeys: map[string]string{"permissionMode": "permission_mode"}}
	got := droppedAgentFieldNotes(t, caps,
		spec.Entry{Name: "a", Meta: map[string]any{"permissionMode": "plan", "x-openhands": map[string]any{"permission_mode": "confirm_risky"}}},
	)
	if strings.Contains(got, "permissionMode") {
		t.Errorf("the native key is set, got:\n%s", got)
	}
	got = droppedAgentFieldNotes(t, caps, spec.Entry{Name: "b", Meta: map[string]any{"permissionMode": "plan"}})
	if !strings.Contains(got, "`permissionMode` on 1 agent has no effect on openhands") {
		t.Errorf("expected the note without the native key, got:\n%s", got)
	}
}

func TestNoteDroppedAgentFields_UsesDeclaredReadonlySupport(t *testing.T) {
	notes := NewNotes(nil)
	caps := Capabilities{Target: "test-target", AgentReadonly: true}
	notes.NoteDroppedAgentFields(caps, []spec.Entry{{Name: "reviewer", Meta: map[string]any{"readonly": true}}})
	if got := notes.PendingCoverageNotes(); len(got) > 0 {
		t.Errorf("supported readonly got notes: %v", got)
	}
}
