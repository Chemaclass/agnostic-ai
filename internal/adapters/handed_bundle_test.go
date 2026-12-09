package adapters

import (
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/spec"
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
	if d := CoverageNotesDigest(); d != "" {
		t.Errorf("coverage notes recorded: %s", d)
	}
	if d := CapabilityWarningsDigest(); d != "" {
		t.Errorf("capability warnings recorded: %s", d)
	}
	for _, name := range []string{"solo", "unused", "empty"} {
		for _, target := range Names() {
			if OmittedEntry(target, spec.KindMCP, name) {
				t.Errorf("omitted entry recorded for %s on %s", name, target)
			}
		}
	}
	if aliases := TakeResolvedAliases(); len(aliases) > 0 {
		t.Errorf("resolved aliases recorded: %v", aliases)
	}
}

func resetNoteBuffers(t *testing.T) {
	t.Helper()
	ResetCoverageNotes()
	ResetCapabilityWarnings()
	TakeResolvedAliases()
	t.Cleanup(func() {
		ResetCoverageNotes()
		ResetCapabilityWarnings()
		TakeResolvedAliases()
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
		_, _, _ = prepareEmit(NewSession(), a, noisyBundle(), cfg)
	}
	if model, _ := ModelAlias("codex", "sol"); TakeResolvedAliases()["codex"]["sol"] != model {
		t.Error("the sync session did not record the resolved Codex model alias")
	}
	if CoverageNotesDigest() == "" {
		t.Error("the noisy bundle recorded no note on a sync session")
	}
}
