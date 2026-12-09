package adapters

import "testing"

type declaringInlineRulesAdapter struct{ Adapter }

func (declaringInlineRulesAdapter) Name() string                     { return "inline-rules-test" }
func (declaringInlineRulesAdapter) InlinesRulesIntoEntryPoint() bool { return true }

func TestInlineRules_UseTheRegisteredAdapterDeclaration(t *testing.T) {
	a := declaringInlineRulesAdapter{registry["junie"]}
	registerTestDeclarations(t, a)

	if !InlinesRulesIntoEntryPoint(a.Name()) {
		t.Errorf("registered adapter %s did not advertise inline rules", a.Name())
	}
}
