package emit

import (
	"io"
	"reflect"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"

	"github.com/chemaclass/agnostic-ai/internal/spec"
)

func foreignModelCaps() Capabilities {
	return Capabilities{
		Target:              "codex",
		Supports:            []spec.Kind{spec.KindAgent, spec.KindSettings},
		ForeignClaudeModels: ClaudeModelNames,
	}
}

func agentWithModel(path string, model any) spec.Entry {
	return spec.Entry{Name: "reviewer", Path: path, Meta: map[string]any{"model": model}}
}

func TestReportUnsupported_NotesSharedClaudeModelOnForeignTarget(t *testing.T) {
	notes, buf := newTestNotes()
	b := spec.Bundle{Agents: []spec.Entry{
		agentWithModel("agents/a.md", "sonnet"),
		agentWithModel("agents/b.md", map[string]any{"claude": "opus", "default": "claude-opus-4-8"}),
	}}
	if err := ReportUnsupported(foreignModelCaps(), b, OnUnsupportedWarn, NewSession(notes)); err != nil {
		t.Fatal(err)
	}
	notes.FlushCoverageNotes()
	got := buf.String()
	for _, want := range []string{
		"`model` on 1 agent has no effect on codex (sonnet is a Claude model name; write model: {claude: sonnet} so codex uses its own default)",
		"`model` on 1 agent has no effect on codex (claude-opus-4-8 is a Claude model name; write model: {claude: claude-opus-4-8} so codex uses its own default)",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("missing note %q in:\n%s", want, got)
		}
	}
}

func TestReportUnsupported_SkipsClaudeModelNamedForTarget(t *testing.T) {
	notes, buf := newTestNotes()
	b := spec.Bundle{Agents: []spec.Entry{
		agentWithModel("agents/a.md", map[string]any{"claude": "sonnet"}),
		agentWithModel("agents/b.md", map[string]any{"codex": "claude-sonnet-4-6"}),
		agentWithModel("agents/c.md", "gpt-5.5"),
		{Name: "d", Meta: map[string]any{"model": "sonnet", "x-codex": map[string]any{"model": "gpt-5.5"}}},
	}}
	if err := ReportUnsupported(foreignModelCaps(), b, OnUnsupportedWarn, NewSession(notes)); err != nil {
		t.Fatal(err)
	}
	notes.FlushCoverageNotes()
	if got := buf.String(); strings.Contains(got, "`model`") {
		t.Errorf("expected no model note, got:\n%s", got)
	}
}

func TestReportUnsupported_SkipsClaudeModelTheTargetReads(t *testing.T) {
	notes, buf := newTestNotes()
	caps := Capabilities{Target: "cursor", Supports: []spec.Kind{spec.KindAgent}, ForeignClaudeModels: []string{"sonnet", "opus", "haiku"}}
	b := spec.Bundle{Agents: []spec.Entry{
		agentWithModel("agents/a.md", "inherit"),
		agentWithModel("agents/b.md", "claude-opus-5[effort=high]"),
	}}
	if err := ReportUnsupported(caps, b, OnUnsupportedWarn, NewSession(notes)); err != nil {
		t.Fatal(err)
	}
	notes.FlushCoverageNotes()
	if got := buf.String(); strings.Contains(got, "`model`") {
		t.Errorf("expected no model note, got:\n%s", got)
	}
}

func TestReportUnsupported_ErrorModeFailsOnSharedClaudeModel(t *testing.T) {
	notes := NewNotes(io.Discard)
	b := spec.Bundle{Agents: []spec.Entry{agentWithModel("agents/reviewer.md", "sonnet")}}
	err := ReportUnsupported(foreignModelCaps(), b, OnUnsupportedError, NewSession(notes))
	if err == nil {
		t.Fatal("expected an error under on-unsupported: error")
	}
	want := `agents/reviewer.md: model "sonnet" is a Claude model name; write model: {claude: sonnet} so codex uses its own default`
	if err.Error() != want {
		t.Errorf("error = %q, want %q", err, want)
	}
}

func TestReportUnsupported_NotesSharedClaudeSettingsModel(t *testing.T) {
	notes, buf := newTestNotes()
	b := spec.Bundle{Settings: []spec.Entry{
		{Name: "base", Path: "settings/base.yaml", Meta: map[string]any{"model": "gpt-5.5"}},
		{Name: "claude", Path: "settings/claude.yaml", Meta: map[string]any{"model": map[string]any{"default": "opus"}}},
	}}
	if err := ReportUnsupported(foreignModelCaps(), b, OnUnsupportedWarn, NewSession(notes)); err != nil {
		t.Fatal(err)
	}
	notes.FlushCoverageNotes()
	want := "`model` on 1 settings has no effect on codex (opus is a Claude model name; write model: {claude: opus} so codex uses its own default)"
	if got := buf.String(); !strings.Contains(got, want) {
		t.Errorf("missing note %q in:\n%s", want, got)
	}
}

func TestReportUnsupported_ProbesTheSettingsModelWithoutRecordingAnAlias(t *testing.T) {
	DefaultNotes().TakeResolvedAliases()
	notes, _ := newTestNotes()
	b := spec.Bundle{Settings: []spec.Entry{
		{Name: "base", Path: "settings/base.yaml", Meta: map[string]any{"model": "sol"}},
	}}
	if err := ReportUnsupported(foreignModelCaps(), b, OnUnsupportedWarn, NewSession(notes)); err != nil {
		t.Fatal(err)
	}
	if got := DefaultNotes().TakeResolvedAliases(); len(got) != 0 {
		t.Errorf("the settings model probe recorded aliases on the shared collector: %v", got)
	}
	if got := notes.TakeResolvedAliases(); len(got) != 0 {
		t.Errorf("the settings model probe recorded aliases on the run's notes: %v", got)
	}
}

func TestReportUnsupported_SkipsSettingsModelNamedForTarget(t *testing.T) {
	notes, buf := newTestNotes()
	b := spec.Bundle{Settings: []spec.Entry{
		{Name: "base", Path: "settings/base.yaml", Meta: map[string]any{"model": "sonnet"}},
		{Name: "codex", Path: "settings/codex.yaml", Meta: map[string]any{"model": map[string]any{"codex": "gpt-5.5"}}},
	}}
	if err := ReportUnsupported(foreignModelCaps(), b, OnUnsupportedWarn, NewSession(notes)); err != nil {
		t.Fatal(err)
	}
	notes.FlushCoverageNotes()
	if got := buf.String(); strings.Contains(got, "`model`") {
		t.Errorf("expected no model note, got:\n%s", got)
	}
}

func TestReportUnsupported_NamesTheTierOfATierModel(t *testing.T) {
	notes, buf := newTestNotes()
	agent := agentWithModel("agents/a.md", map[string]any{"claude": "opus", "default": "opus"})
	agent.ModelTier = "strong"
	if err := ReportUnsupported(foreignModelCaps(), spec.Bundle{Agents: []spec.Entry{agent}}, OnUnsupportedWarn, NewSession(notes)); err != nil {
		t.Fatal(err)
	}
	notes.FlushCoverageNotes()
	want := "(opus is a Claude model name from models.strong; add models.strong.codex so codex gets its own model)"
	if got := buf.String(); !strings.Contains(got, want) {
		t.Errorf("missing %q in:\n%s", want, got)
	}
}

func TestClaudeModel_KnowsEveryClaudeCodeAlias(t *testing.T) {
	for _, model := range []string{"sonnet", "opus", "haiku", "fable", "best", "opusplan", "sonnet[1m]", "opus[1m]", "inherit", "claude-opus-5"} {
		if !ClaudeModel(model) {
			t.Errorf("ClaudeModel(%q) = false, want true", model)
		}
	}
	for _, model := range []string{"default", "gpt-6.1-sol", "fable-5", "Opus"} {
		if ClaudeModel(model) {
			t.Errorf("ClaudeModel(%q) = true, want false", model)
		}
	}
}

func TestForeignClaudeModel_AliasListSkipsWhatAliasFreeTargetsRead(t *testing.T) {
	for _, model := range []string{"fable", "best", "opusplan", "opus[1m]"} {
		if !ForeignClaudeModel(ClaudeModelAliases, model) {
			t.Errorf("%q is an alias a target without aliases cannot load", model)
		}
	}
	for _, model := range []string{"inherit", "claude-opus-5"} {
		if ForeignClaudeModel(ClaudeModelAliases, model) {
			t.Errorf("%q is no alias, so a target that reads claude-* ids loads it", model)
		}
	}
}

func TestFlowScalar_SuggestedClaudeScopeParsesToTheSameModel(t *testing.T) {
	for _, model := range []string{"opus", "fable", "sonnet[1m]", "opus[1m]", "claude-opus-5"} {
		var got map[string]string
		if err := yaml.Unmarshal([]byte("{claude: "+FlowScalar(model)+"}"), &got); err != nil {
			t.Errorf("%q: suggested scope does not parse: %v", model, err)
			continue
		}
		if got["claude"] != model {
			t.Errorf("%q: suggested scope parses to %q", model, got["claude"])
		}
	}
}

func TestWithoutForeignClaudeModels_DropsWhatTheNoteReports(t *testing.T) {
	shared := map[string]any{"claude": "opus", "default": "fable"}
	b := spec.Bundle{
		Agents: []spec.Entry{
			agentWithModel("agents/a.md", "sonnet"),
			agentWithModel("agents/b.md", shared),
			agentWithModel("agents/c.md", "gpt-6.1-sol"),
			agentWithModel("agents/d.md", map[string]any{"codex": "gpt-6-luna", "default": "opus"}),
			{Name: "e", Meta: map[string]any{"model": "sonnet", "x-codex": map[string]any{"model": "gpt-5.5"}}},
		},
		Settings: []spec.Entry{
			{Name: "base", Meta: map[string]any{"model": "gpt-5.5"}},
			{Name: "team", Meta: map[string]any{"model": "opus[1m]"}},
		},
	}

	got := WithoutForeignClaudeModels(foreignModelCaps(), b)

	if _, ok := got.Agents[0].Meta["model"]; ok {
		t.Errorf("a shared Claude name must be dropped: %v", got.Agents[0].Meta)
	}
	if model := got.Agents[1].Meta["model"]; !reflect.DeepEqual(model, map[string]any{"claude": "opus"}) {
		t.Errorf("only the shared default goes; the claude entry stays: %v", model)
	}
	for i, want := range []any{"gpt-6.1-sol", map[string]any{"codex": "gpt-6-luna", "default": "opus"}, "sonnet"} {
		if model := got.Agents[i+2].Meta["model"]; !reflect.DeepEqual(model, want) {
			t.Errorf("agent %d: a model the target names or overrides must stay: %v", i+2, model)
		}
	}
	if model := DiscardNotes.SettingsModel(got.Settings, "codex"); model != "gpt-5.5" {
		t.Errorf("settings must fall back to the last model the target can load, got %q", model)
	}
	if !reflect.DeepEqual(shared, map[string]any{"claude": "opus", "default": "fable"}) || b.Agents[0].Meta["model"] != "sonnet" {
		t.Errorf("the input bundle must not change, other targets read it: %v %v", shared, b.Agents[0].Meta)
	}
}

func TestWithoutForeignClaudeModels_KeepsModelsWhenTheTargetConfigReplacesThem(t *testing.T) {
	caps := foreignModelCaps()
	caps.SettingsModelOverridden = true
	b := spec.Bundle{Settings: []spec.Entry{{Name: "team", Meta: map[string]any{"model": "opus"}}}}

	if got := WithoutForeignClaudeModels(caps, b); got.Settings[0].Meta["model"] != "opus" {
		t.Errorf("no note fires for an overridden settings model, so nothing drops: %v", got.Settings[0].Meta)
	}
	if got := WithoutForeignClaudeModels(Capabilities{Target: "claude", Supports: caps.Supports}, spec.Bundle{Agents: []spec.Entry{agentWithModel("a.md", "opus")}}); got.Agents[0].Meta["model"] != "opus" {
		t.Errorf("a target with no foreign names keeps every model: %v", got.Agents[0].Meta)
	}
}
