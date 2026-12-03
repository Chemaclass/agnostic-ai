package spec

import (
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/config"
)

func TestWithoutLocal_KeepsSharedSpecsOfCommittedKinds(t *testing.T) {
	shared := Entry{Kind: KindRule, Name: "style", Layer: "project", Body: "shared"}
	b := Bundle{
		Rules: []Entry{
			{Kind: KindRule, Name: "style", Layer: LocalLayerName, Body: "local", Base: &shared},
			{Kind: KindRule, Name: "probe", Layer: LocalLayerName, Body: "probe"},
		},
		Skills: []Entry{{Kind: KindSkill, Name: "review", Layer: LocalLayerName}},
	}

	got := b.WithoutLocal([]string{config.GitignoreInstructions}, nil)

	if len(got.Rules) != 1 || got.Rules[0].Body != "shared" {
		t.Errorf("rules = %+v, want only the shared style rule", got.Rules)
	}
	if len(got.Skills) != 1 {
		t.Errorf("skills = %+v, want the local skill kept: skills are not committed", got.Skills)
	}
	if len(b.Rules) != 2 || b.Rules[0].Body != "local" {
		t.Errorf("WithoutLocal changed the bundle it was given: %+v", b.Rules)
	}
}
