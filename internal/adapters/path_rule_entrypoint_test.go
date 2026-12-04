package adapters

import (
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/spec"
)

type declaringPathRuleAdapter struct{ Adapter }

func (declaringPathRuleAdapter) PathRuleEntryPoint() string { return "PROJECT.md" }

func TestPathRuleEntryPoint_UsesRegisteredAdapterDeclaration(t *testing.T) {
	const target = "qwen"
	bundle := spec.NewBundle([]spec.Entry{{
		Kind: spec.KindRule, Name: "react", Body: "Use function components.",
		Meta: map[string]any{"globs": []any{"src/**/*.tsx"}},
	}})
	cfg := &config.Config{}
	if got := EntryPointRules(bundle, target, cfg).Rules; len(got) != 0 {
		t.Errorf("default QWEN.md kept %d path rules, want 0", len(got))
	}

	original := registry[target]
	registry[target] = declaringPathRuleAdapter{original}
	t.Cleanup(func() { registry[target] = original })

	if got := EntryPointRules(bundle, target, cfg).Rules; len(got) != 1 || got[0].Name != "react" {
		t.Errorf("QWEN.md kept rules %v after the declaration changed, want react", got)
	}
	cfg.Outputs = map[string]config.Output{target: {File: "PROJECT.md"}}
	if got := EntryPointRules(bundle, target, cfg).Rules; len(got) != 0 {
		t.Errorf("PROJECT.md kept %d path rules, want 0", len(got))
	}
}
