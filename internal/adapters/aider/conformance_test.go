package aider

import (
	"io"
	"path/filepath"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/adapters/header"
	"github.com/chemaclass/agnostic-ai/internal/adapters/internal/adaptertest"
	"github.com/chemaclass/agnostic-ai/internal/adapters/internal/emit"
	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/spec"
	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

func TestEmit_Conformance(t *testing.T) {
	adaptertest.RunConformance(t, adaptertest.Conformance{
		Adapter: New(),
		Bundle:  kitSinkBundle(),
		Config: &config.Config{
			Outputs: map[string]config.Output{
				"aider": {RulesFile: "CONVENTIONS.md"},
			},
		},
		HeaderConfig: conventionsAndConfFileConfig(),
		ExpectedText: map[spec.Kind]adaptertest.FileText{
			spec.KindRule:  {Path: "CONVENTIONS.md", AnyOf: []string{"### r1", "### r2", "### r3"}},
			spec.KindAgent: {Path: "CONVENTIONS.md", AnyOf: []string{"### Agent: alpha", "### Agent: beta", "### Agent: gamma"}},
			spec.KindSkill: {Path: "CONVENTIONS.md", AnyOf: []string{"### uno", "### dos", "### tres"}},
		},
		ExpectedPaths: map[spec.Kind][]string{
			spec.KindIgnore: {".aiderignore"},
		},
	})
}

func conventionsAndConfFileConfig() *config.Config {
	return &config.Config{
		Outputs: map[string]config.Output{
			"aider": {
				RulesFile: "CONVENTIONS.md",
				ConfFile:  ".aider.conf.yml",
				Model:     "gpt-4o",
				WeakModel: "gpt-4o-mini",
			},
		},
	}
}

// CONVENTIONS.md gets the marker from the legacy rules-file intro, and
// .aider.conf.yml from a YAML header block.
func TestEmit_ConventionsAndConfFileCarryTheHeader(t *testing.T) {
	dir := testutil.TempCwd(t)
	if err := New().Emit(emit.NewSession(emit.NewNotes(io.Discard)), kitSinkBundle(), conventionsAndConfFileConfig(), false); err != nil {
		t.Fatalf("emit: %v", err)
	}
	for _, rel := range []string{"CONVENTIONS.md", ".aider.conf.yml"} {
		content := adaptertest.ReadFile(t, filepath.Join(dir, rel))
		if !header.Has(content) {
			t.Errorf("missing provenance header in %s:\n%s", rel, adaptertest.HeadFor(t, []byte(content)))
		}
	}
}

// kitSinkBundle returns a Bundle that exercises every kind the aider
// adapter declares in caps.Supports (Agent, Skill, Rule) with three
// specimens per kind. Hooks, Commands, and MCPs are intentionally
// absent so other tests can assert ReportUnsupported behavior.
func kitSinkBundle() spec.Bundle {
	entries := []spec.Entry{
		{Kind: spec.KindRule, Name: "r1", Path: "rules/r1.md", Body: "rule 1 body"},
		{Kind: spec.KindRule, Name: "r2", Path: "rules/r2.md", Body: "rule 2 body"},
		{Kind: spec.KindRule, Name: "r3", Path: "rules/r3.md", Body: "rule 3 body"},
		{Kind: spec.KindAgent, Name: "alpha", Path: "agents/alpha.md", Body: "alpha body"},
		{Kind: spec.KindAgent, Name: "beta", Path: "agents/beta.md", Body: "beta body"},
		{Kind: spec.KindAgent, Name: "gamma", Path: "agents/gamma.md", Body: "gamma body"},
		{Kind: spec.KindSkill, Name: "uno", Path: "skills/uno/SKILL.md", Body: "uno skill body"},
		{Kind: spec.KindSkill, Name: "dos", Path: "skills/dos/SKILL.md", Body: "dos skill body"},
		{Kind: spec.KindSkill, Name: "tres", Path: "skills/tres/SKILL.md", Body: "tres skill body"},
		{Kind: spec.KindIgnore, Name: "secrets", Path: "ignore/secrets.md", Body: "*.env\nsecrets/"},
	}
	return spec.NewBundle(entries)
}
