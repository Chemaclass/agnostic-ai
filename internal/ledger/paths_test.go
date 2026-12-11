package ledger

import (
	"io"
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/adapters"
	"github.com/chemaclass/agnostic-ai/internal/config"
)

func TestSyncState_RespellsAndFiltersTheRecordedWriters(t *testing.T) {
	root := t.TempDir()
	s := SyncStateFile{OutputTargets: map[string][]string{
		"./AGENTS.md": {"codex"},
		"AGENTS.md":   {"claude"},
		"../x.md":     {"claude"},
	}}
	s.dropEscapingEntries(root, ".sync-state", io.Discard)
	s.mergeSpellings(root, func(p string) string { return strings.TrimPrefix(p, "./") })
	if want := map[string][]string{"AGENTS.md": {"claude", "codex"}}; !maps.EqualFunc(s.OutputTargets, want, slices.Equal) {
		t.Errorf("writers = %v, want %v", s.OutputTargets, want)
	}
}

func TestSync_LedgerSpelling_KeepsWindowsSeparatorsAndDotDot(t *testing.T) {
	state := SyncStateFile{
		Outputs:    []string{`.claude\settings.json`, "./AGENTS.md", "alias/../settings.json"},
		OutputSums: map[string]string{`.claude\settings.json`: "a", "./AGENTS.md": "b", "alias/../settings.json": "c"},
		Merged:     map[string]MergedOutput{`.claude\settings.json`: {Created: true}, "alias/../settings.json": {Created: true}},
	}

	state.mergeSpellings(t.TempDir(), func(p string) string { return config.CleanOutputPathOn(p, "windows") })

	want := []string{`.claude\settings.json`, "AGENTS.md", "alias/../settings.json"}
	if !slices.Equal(state.Outputs, want) {
		t.Errorf("outputs = %q, want %q", state.Outputs, want)
	}
	if state.OutputSums[`.claude\settings.json`] != "a" || state.OutputSums["AGENTS.md"] != "b" || state.OutputSums["alias/../settings.json"] != "c" {
		t.Errorf("sums = %v", state.OutputSums)
	}
	if _, ok := state.Merged[`.claude\settings.json`]; !ok {
		t.Errorf("merged = %v, want the backslash record kept", state.Merged)
	}
	if _, ok := state.Merged["alias/../settings.json"]; !ok {
		t.Errorf("merged = %v, want the .. record kept", state.Merged)
	}
}

func TestSync_LedgerSpelling_UnitesTheClaimsOfTwoSpellings(t *testing.T) {
	theme := adapters.MergedKey{Path: []string{"theme"}}
	model := adapters.MergedKey{Path: []string{"model"}}
	state := SyncStateFile{
		Outputs: []string{"./settings.json", "settings.json"},
		Merged: map[string]MergedOutput{
			"./settings.json": {Keys: []adapters.MergedKey{theme}, Created: true},
			"settings.json":   {Keys: []adapters.MergedKey{model}},
		},
	}

	state.mergeSpellings(t.TempDir(), config.CleanOutputPath)

	got, ok := state.Merged["settings.json"]
	if !ok || len(state.Merged) != 1 {
		t.Fatalf("merged = %v, want one settings.json record", state.Merged)
	}
	if len(got.Keys) != 2 || !got.Created {
		t.Errorf("record = %+v, want both keys and created", got)
	}
	if !slices.Equal(state.Outputs, []string{"settings.json"}) {
		t.Errorf("outputs = %q", state.Outputs)
	}
}
