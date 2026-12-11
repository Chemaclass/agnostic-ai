package adapters

import (
	"io"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/spec"
	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

// noisyBundle holds specs that make the preparation steps record notes:
// agent fields some targets drop, an agent-only server no agent names,
// a server with nothing to run, an unresolved variable, a portable hook
// some targets cannot map, a negative timeout, a command written as a
// skill, a Delete permission and a scoped rule.
func noisyBundle() spec.Bundle {
	return spec.NewBundle([]spec.Entry{
		{Kind: spec.KindAgent, Name: "helper", Path: "agents/helper.md", Body: "Use {{$MISSING}}.", Meta: map[string]any{"description": "Helps.", "effort": "high", "model": "sonnet", "mcpServers": []any{"ghost", "solo"}, "tools": []any{"Delete"}}},
		{Kind: spec.KindCommand, Name: "ship", Path: "commands/ship.md", Body: "Ship it.", Meta: map[string]any{"description": "Ships.", "argument-hint": "[tag]", "model": "sonnet"}},
		{Kind: spec.KindSkill, Name: "probe", Path: "skills/probe/SKILL.md", Body: "Probe {{$MISSING}}.", Meta: map[string]any{"description": "Probes.", "disable-model-invocation": true}},
		{Kind: spec.KindRule, Name: "web", Path: "rules/web.md", Body: "Web {{$MISSING}}.", Meta: map[string]any{"description": "Web.", "scope": "web", "model": "sonnet"}},
		{Kind: spec.KindHook, Name: "portable", Path: "hooks/portable.yaml", Meta: map[string]any{"on": "permission-request", "command": "true"}},
		{Kind: spec.KindHook, Name: "slow", Path: "hooks/slow.yaml", Meta: map[string]any{"event": "PostToolUse", "command": "true", "timeout": -1, "model": "sol", "x-codex": map[string]any{"command": "echo ready"}}},
		{Kind: spec.KindMCP, Name: "solo", Path: "mcps/solo.yaml", Meta: map[string]any{"command": "npx", "agent-only": true}},
		{Kind: spec.KindMCP, Name: "unused", Path: "mcps/unused.yaml", Meta: map[string]any{"command": "npx", "agent-only": true}},
		{Kind: spec.KindMCP, Name: "empty", Path: "mcps/empty.yaml", Meta: map[string]any{}},
		{Kind: spec.KindSettings, Name: "defaults", Path: "settings/defaults.yaml", Meta: map[string]any{"permissions": map[string]any{"allow": []any{"Delete"}}, "protected": map[string]any{"paths": []any{".github/**"}}}},
	})
}

// noteBuffersEmpty fails the test when any buffer a sync flushes holds
// something. It takes the resolved aliases, which empties that one.
func noteBuffersEmpty(t *testing.T) {
	t.Helper()
	if d := DefaultNotes().CoverageNotesDigest(); d != "" {
		t.Errorf("coverage notes recorded: %s", d)
	}
	if d := DefaultNotes().CapabilityWarningsDigest(); d != "" {
		t.Errorf("capability warnings recorded: %s", d)
	}
	for _, name := range []string{"solo", "unused", "empty"} {
		for _, target := range Names() {
			if DefaultNotes().OmittedEntry(target, spec.KindMCP, name) {
				t.Errorf("omitted entry recorded for %s on %s", name, target)
			}
		}
	}
	if aliases := DefaultNotes().TakeResolvedAliases(); len(aliases) > 0 {
		t.Errorf("resolved aliases recorded: %v", aliases)
	}
}

func resetNoteBuffers(t *testing.T) {
	t.Helper()
	DefaultNotes().ResetCoverageNotes()
	DefaultNotes().ResetCapabilityWarnings()
	DefaultNotes().TakeResolvedAliases()
	t.Cleanup(func() {
		DefaultNotes().ResetCoverageNotes()
		DefaultNotes().ResetCapabilityWarnings()
		DefaultNotes().TakeResolvedAliases()
	})
}

// HandedBundle is a read-only prediction: validate asks it while a sync
// may run on the same server, so it must leave every buffer that sync
// flushes untouched.
func TestHandedBundle_LeavesTheNoteBuffersUntouched(t *testing.T) {
	cfg := &config.Config{Targets: Names(), OnUnsupported: "warn"}
	resetNoteBuffers(t)
	for _, target := range Names() {
		a, _ := Get(target)
		if _, err := HandedBundle(a, noisyBundle(), cfg, nil); err != nil {
			t.Logf("%s: %v", target, err)
		}
	}
	noteBuffersEmpty(t)

	// The same steps on a sync's session do record, so the bundle above
	// reaches the steps that note.
	for _, target := range Names() {
		a, _ := Get(target)
		_, _, _ = prepareEmit(NewSession(DefaultNotes()), a, noisyBundle(), cfg)
	}
	if model, _ := ModelAlias("codex", "sol"); DefaultNotes().TakeResolvedAliases()["codex"]["sol"] != model {
		t.Error("the sync session did not record the resolved Codex model alias")
	}
	if DefaultNotes().CoverageNotesDigest() == "" {
		t.Error("the noisy bundle recorded no note on a sync session")
	}
}

func TestEmitWithProvenance_RecordsEnvironmentAliasesOnRender(t *testing.T) {
	testutil.TempCwd(t)
	resetNoteBuffers(t)
	a, _ := Get("codex")
	notes := NewNotes(io.Discard)
	entry := spec.Entry{
		Kind: spec.KindEnvironment,
		Name: "dev",
		Meta: map[string]any{"setup": "echo ready", "model": "luna"},
	}
	if err := EmitWithProvenance(NewSession(notes), a, spec.NewBundle([]spec.Entry{entry}), &config.Config{}, true); err != nil {
		t.Fatal(err)
	}
	if model, _ := ModelAlias("codex", "luna"); notes.TakeResolvedAliases()["codex"]["luna"] != model {
		t.Error("environment alias was not recorded on the render")
	}
	if got := DefaultNotes().TakeResolvedAliases(); len(got) != 0 {
		t.Errorf("environment alias reached shared notes: %v", got)
	}
}

func TestNoteDroppedSkillFields_RecordsAliasesOnTheGivenNotes(t *testing.T) {
	resetNoteBuffers(t)
	notes := NewNotes(io.Discard)
	skill := spec.Entry{
		Kind: spec.KindSkill,
		Name: "sample",
		Body: "Check the project.",
		Meta: map[string]any{"name": "sample", "description": "Check the project.", "model": "luna"},
	}
	NoteDroppedSkillFields("codex", []spec.Entry{skill}, false, notes)
	if model, _ := ModelAlias("codex", "luna"); notes.TakeResolvedAliases()["codex"]["luna"] != model {
		t.Error("skill alias was not recorded on the supplied collector")
	}
	if got := DefaultNotes().TakeResolvedAliases(); len(got) != 0 {
		t.Errorf("skill alias reached shared notes: %v", got)
	}
}

func TestNoteManualOnlySkillDrops_RecordsAliasesOnTheGivenNotes(t *testing.T) {
	resetNoteBuffers(t)
	notes := NewNotes(io.Discard)
	skill := spec.Entry{Kind: spec.KindSkill, Name: "sample", Meta: map[string]any{"model": "luna"}}
	if err := NoteManualOnlySkillDrops("codex", []spec.Entry{skill}, false, notes); err != nil {
		t.Fatal(err)
	}
	if model, _ := ModelAlias("codex", "luna"); notes.TakeResolvedAliases()["codex"]["luna"] != model {
		t.Error("skill alias was not recorded on the supplied collector")
	}
	if got := DefaultNotes().TakeResolvedAliases(); len(got) != 0 {
		t.Errorf("manual-only check recorded aliases in shared notes: %v", got)
	}
}

func TestPredictingSkillSidecar_LeavesAliasesOutOfSharedNotes(t *testing.T) {
	resetNoteBuffers(t)
	skill := spec.Entry{Kind: spec.KindSkill, Name: "sample", Meta: map[string]any{
		"model": "luna", "disable-model-invocation": true,
	}}
	body, err := NewPredictingSession().OpenAIYAML(skill)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(body, "allow_implicit_invocation: false") {
		t.Errorf("predicted sidecar lost the manual-only policy: %q", body)
	}
	if got := DefaultNotes().TakeResolvedAliases(); len(got) != 0 {
		t.Errorf("sidecar prediction recorded aliases in shared notes: %v", got)
	}
}

func TestEntryPointRules_LeavesAliasesOutOfSharedNotes(t *testing.T) {
	resetNoteBuffers(t)
	rule := spec.Entry{Kind: spec.KindRule, Name: "guide", Body: "Read the project notes.", Meta: map[string]any{"model": "luna"}}
	got := EntryPointRules(spec.NewBundle([]spec.Entry{rule}), "codex")
	if len(got.Rules) != 1 || got.Rules[0].Name != rule.Name {
		t.Errorf("entry point rules = %v, want %s", got.Rules, rule.Name)
	}
	if aliases := DefaultNotes().TakeResolvedAliases(); len(aliases) != 0 {
		t.Errorf("entry point selection recorded aliases in shared notes: %v", aliases)
	}
}
