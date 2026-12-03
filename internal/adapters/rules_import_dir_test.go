package adapters

import (
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/spec"
)

type rulesImportDirAdapter struct{ Adapter }

func (rulesImportDirAdapter) RulesImportDir(*config.Config) string { return "instructions/rules" }

func TestRenderRulesImportAppendix_UsesAdapterDirectory(t *testing.T) {
	original := registry["claude"]
	registry["claude"] = rulesImportDirAdapter{original}
	t.Cleanup(func() { registry["claude"] = original })

	cfg := &config.Config{}
	bundle := spec.Bundle{Rules: []spec.Entry{{Name: "review", Body: "Review code."}}}
	if got := RenderRulesImportAppendix(cfg, "claude", bundle); !strings.Contains(got, "@instructions/rules/review.md") {
		t.Errorf("import appendix did not use the adapter's directory:\n%s", got)
	}
}
