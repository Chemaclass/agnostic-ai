package adapters

import (
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/adapters/internal/emit"
	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/spec"
)

type referenceTestAdapter struct{ Adapter }

func (referenceTestAdapter) Name() string { return "reference-test" }

func (referenceTestAdapter) ReferenceForms() map[string]string {
	return map[string]string{RefSkill: "invoke(%s)"}
}

func TestReferences_UseTheRegisteredAdaptersForms(t *testing.T) {
	base, _ := Get("claude")
	adapter := referenceTestAdapter{base}
	registry[adapter.Name()] = adapter
	t.Cleanup(func() { delete(registry, adapter.Name()) })
	cfg := &config.Config{Targets: []string{adapter.Name()}}
	const body = "Run {{$SKILL:format}} with {{$AGENT:reviewer}}."
	const want = "Run invoke(format) with the reviewer agent."
	bundle := spec.NewBundle([]spec.Entry{
		{Kind: spec.KindCommand, Name: "check", Body: body},
		{Kind: spec.KindRule, Name: "rule", Body: body},
	})
	commands := expandBundleVars(bundle, cfg, adapter.Name(), emit.DiscardNotes).Commands
	if got := commands[0].Body; got != want {
		t.Errorf("command body = %q, want %q", got, want)
	}
	rules, _, err := emit.PrepareScopedRules(bundle, cfg, adapter.Name())
	if err != nil || len(rules.Rules) != 1 {
		t.Fatalf("expected one rule, got %v, %v", rules.Rules, err)
	}
	if got := rules.Rules[0].Body; got != want {
		t.Errorf("rule body = %q, want %q", got, want)
	}
}
