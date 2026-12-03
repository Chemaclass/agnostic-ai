package adapters

import "testing"

type declaringInlineRulesAdapter struct{ Adapter }

func (declaringInlineRulesAdapter) Name() string                     { return "inline-rules-test" }
func (declaringInlineRulesAdapter) InlinesRulesIntoEntryPoint() bool { return true }

func TestInlineRules_UseTheRegisteredAdapterDeclaration(t *testing.T) {
	a := declaringInlineRulesAdapter{registry["junie"]}
	registry[a.Name()] = a
	t.Cleanup(func() { delete(registry, a.Name()) })

	if !InlinesRulesIntoEntryPoint(a.Name()) {
		t.Errorf("registered adapter %s did not advertise inline rules", a.Name())
	}
}

func TestInlineRulesSupportSnapshot(t *testing.T) {
	assertAdapterFlagSnapshot(t, "inline_rules_support.txt", InlinesRulesIntoEntryPoint)
}
