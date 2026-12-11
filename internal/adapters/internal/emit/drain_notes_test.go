package emit

import (
	"io"
	"reflect"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/errs"
	"github.com/chemaclass/agnostic-ai/internal/spec"
)

func TestDrainNotes_ReturnsEveryBufferedShapeAndClears(t *testing.T) {
	notes, buf := newTestNotes()

	caps := Capabilities{Target: "zed", Supports: []spec.Kind{spec.KindRule}}
	b := spec.Bundle{Hooks: []spec.Entry{{Kind: spec.KindHook, Name: "h"}}}
	if err := ReportUnsupported(caps, b, OnUnsupportedWarn, NewSession(notes)); err != nil {
		t.Fatal(err)
	}
	notes.CoverageGap("aider", spec.KindAgent, 1, "outputs.aider.rules-file")
	notes.FieldNoOp("cursor", spec.KindAgent, "tools", 1, "no tools field")
	notes.SurfaceGap("cline", spec.KindAgent, 1, "the Cline VS Code extension", "CLI only")
	notes.Project("project-wide text")

	got := notes.DrainNotes()
	want := []Note{
		{Shape: NoteUnsupportedKind, Target: "zed", Kind: spec.KindHook},
		{Shape: NoteGap, Target: "aider", Kind: spec.KindAgent, Reason: "outputs.aider.rules-file"},
		{Shape: NoteField, Target: "cursor", Kind: spec.KindAgent, Field: "tools", Reason: "no tools field"},
		{Shape: NoteSurface, Target: "cline", Kind: spec.KindAgent, Surface: "the Cline VS Code extension", Reason: "CLI only"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("DrainNotes() =\n%#v\nwant\n%#v", got, want)
	}
	if n := notes.PendingCoverageNotesCount() + notes.PendingCapabilityWarningsCount(); n != 0 {
		t.Errorf("drain must clear every buffer, %d still pending", n)
	}
	notes.FlushCoverageNotes()
	notes.FlushCapabilityWarnings()
	if buf.Len() != 0 {
		t.Errorf("drained notes must not print on a later flush: %q", buf)
	}
}

func TestDrainNotes_EmptyBuffersReturnNil(t *testing.T) {
	notes := NewNotes(io.Discard)
	if got := notes.DrainNotes(); got != nil {
		t.Errorf("DrainNotes() = %#v, want nil", got)
	}
}

func TestDiscardNotes_RecordNothing(t *testing.T) {
	skill := spec.Entry{Kind: spec.KindSkill, Name: "s", Meta: map[string]any{"name": "s", "description": "d", "license": "MIT"}}
	renders := 0
	plain := SkillFieldCoverage{Markdown: func(spec.Entry) string {
		renders++
		return "---\nname: s\ndescription: d\n---\nbody\n"
	}}
	raise := func(notes *Notes) {
		notes.CoverageGap("aider", spec.KindAgent, 1, "outputs.aider.rules-file")
		notes.FieldNoOp("cursor", spec.KindAgent, "tools", 1, "no tools field")
		notes.SurfaceGap("cline", spec.KindAgent, 1, "the Cline VS Code extension", "CLI only")
		notes.Project("project-wide text")
		notes.NoteDroppedSkillFields("cursor", []spec.Entry{skill}, plain)
		notes.EntryOmitted("aider", spec.KindAgent, "a")
	}

	raise(DiscardNotes)
	if renders != 0 {
		t.Errorf("discarded notes rendered the skill %d times, want none", renders)
	}
	if got := DiscardNotes.DrainNotes(); got != nil {
		t.Errorf("discarded notes must not buffer, got %#v", got)
	}
	if DiscardNotes.OmittedEntry("aider", spec.KindAgent, "a") {
		t.Error("discarded notes must not record an omitted entry")
	}

	notes := NewNotes(io.Discard)
	raise(notes)
	if renders == 0 {
		t.Error("recorded notes must render the skill to find dropped fields")
	}
	got := notes.DrainNotes()
	if len(got) != 4 || got[2].Field != "license" {
		t.Errorf("recorded notes = %#v, want the gap, both field no-ops, and the surface gap", got)
	}
	if !notes.OmittedEntry("aider", spec.KindAgent, "a") {
		t.Error("recorded notes must keep the omitted entry")
	}
}

func TestNotes_NilDiscardsDiagnostics(t *testing.T) {
	var notes *Notes
	if notes.Records() {
		t.Fatal("a nil collector must discard diagnostics")
	}

	caps := Capabilities{Target: "zed", Supports: []spec.Kind{spec.KindRule}}
	bundle := spec.Bundle{Hooks: []spec.Entry{{Kind: spec.KindHook, Name: "guard"}}}
	sess := NewSession(notes)
	if err := ReportUnsupported(caps, bundle, OnUnsupportedWarn, sess); err != nil {
		t.Error(err)
	}
	if err := ReportUnsupported(caps, bundle, OnUnsupportedError, sess); errs.CodeOf(err) != errs.CodeUnsupportedKind {
		t.Errorf("unsupported hook error = %v, want %s", err, errs.CodeUnsupportedKind)
	}

	notes.CoverageGap("zed", spec.KindRule, 1, "project rules")
	notes.EntryOmitted("zed", spec.KindHook, "guard")
	meta := map[string]any{"model": "sol"}
	resolveModelAlias(meta, "codex", notes)
	if model, ok := ModelAlias("codex", "sol"); !ok || meta["model"] != model {
		t.Errorf("resolved model = %v, want Codex's sol alias to resolve to %q", meta["model"], model)
	}
	if got := notes.DrainNotes(); len(got) > 0 {
		t.Errorf("a nil collector buffered notes: %v", got)
	}
	if notes.OmittedEntry("zed", spec.KindHook, "guard") {
		t.Error("a nil collector recorded an omitted entry")
	}
	if got := notes.TakeResolvedAliases(); len(got) > 0 {
		t.Errorf("a nil collector recorded aliases: %v", got)
	}
}
