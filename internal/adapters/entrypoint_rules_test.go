package adapters

import (
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/config"
)

type rulesFileOnlyAdapter struct{ Adapter }

func (rulesFileOnlyAdapter) LoadsEntryPointRules(*config.Config) bool { return false }

func TestEntryPointRuleInliner_UsesAdapterDeclaration(t *testing.T) {
	original := registry["cline"]
	registry["cline"] = rulesFileOnlyAdapter{original}
	t.Cleanup(func() { registry["cline"] = original })

	cfg := &config.Config{Targets: []string{"codex", "cline"}}
	if got := EntryPointRuleInliner(cfg, "cline"); got != "" {
		t.Errorf("entry-point inliner = %q for an adapter that keeps its rule files", got)
	}
}
