package emit

import (
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/spec"
)

func ruleBundle() spec.Bundle {
	return spec.Bundle{Rules: []spec.Entry{
		{Kind: spec.KindRule, Name: "r1", Path: "rules/r1.md", Body: "rule one body"},
		{Kind: spec.KindRule, Name: "r2", Path: "rules/r2.md", Body: "rule two body"},
	}}
}

func TestRenderRulesAppendix_EmitsEachRuleBody(t *testing.T) {
	t.Parallel()
	got := RenderRulesAppendix(ruleBundle())
	for _, want := range []string{
		RulesStartMarker, RulesEndMarker,
		"## Rules", "### r1", "rule one body", "### r2", "rule two body",
		"<!-- source: rules/r1.md -->",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("appendix missing %q:\n%s", want, got)
		}
	}
}

func TestRenderRulesAppendix_EmptyWhenNoRules(t *testing.T) {
	t.Parallel()
	if got := RenderRulesAppendix(spec.Bundle{}); got != "" {
		t.Errorf("want empty appendix for ruleless bundle, got %q", got)
	}
}

func TestAppendRulesAppendix_DoesNotStack(t *testing.T) {
	t.Parallel()
	body := "# Pointer body\n"
	app := RenderRulesAppendix(ruleBundle())
	once := AppendRulesAppendix(body, app)
	twice := AppendRulesAppendix(once, app)
	if once != twice {
		t.Errorf("re-appending stacked the block:\nonce:\n%s\ntwice:\n%s", once, twice)
	}
	if n := strings.Count(twice, RulesStartMarker); n != 1 {
		t.Errorf("want exactly one rules block, got %d", n)
	}
}

func TestStripRulesAppendix_RoundTrips(t *testing.T) {
	t.Parallel()
	body := "# Pointer body\n"
	withRules := AppendRulesAppendix(body, RenderRulesAppendix(ruleBundle()))
	if got := StripRulesAppendix(withRules); got != body {
		t.Errorf("strip did not restore body.\nwant %q\ngot  %q", body, got)
	}
}

func TestStripGeneratedAppendices_RemovesRulesAndOverview(t *testing.T) {
	t.Parallel()
	body := "# Pointer body\n"
	withRules := AppendRulesAppendix(body, RenderRulesAppendix(ruleBundle()))
	withBoth := AppendTargetOverview(withRules, RenderTargetOverview([]TargetArtifacts{
		{Target: "codex", Artifacts: []NativeArtifact{{Label: "Agents", Location: ".codex/agents/"}}},
	}))
	if got := StripGeneratedAppendices(withBoth); got != body {
		t.Errorf("strip did not restore canonical body.\nwant %q\ngot  %q", body, got)
	}
}

func importCfg(mode string) *config.Config {
	return &config.Config{Outputs: map[string]config.Output{"claude": {RulesMode: mode}}}
}

func TestImportsRulesIntoEntryPoint(t *testing.T) {
	t.Parallel()
	if !ImportsRulesIntoEntryPoint(importCfg("import"), "claude") {
		t.Error("claude with rules-mode: import should import rules into CLAUDE.md")
	}
	if ImportsRulesIntoEntryPoint(importCfg(""), "claude") {
		t.Error("default rules-mode must not import")
	}
	if ImportsRulesIntoEntryPoint(importCfg("import"), "codex") {
		t.Error("codex has no per-rule directory and must not import")
	}
	if ImportsRulesIntoEntryPoint(nil, "claude") {
		t.Error("nil config must not import")
	}
}

func TestImportsRulesIntoEntryPoint_LegacyRulesFileOverrides(t *testing.T) {
	t.Parallel()
	cfg := &config.Config{Outputs: map[string]config.Output{
		"claude": {RulesMode: "import", RulesFile: "CLAUDE.md"},
	}}
	if ImportsRulesIntoEntryPoint(cfg, "claude") {
		t.Error("legacy rules-file must override import mode")
	}
}

func TestRenderRulesImportAppendix_EmitsImportLines(t *testing.T) {
	t.Parallel()
	got := RenderRulesImportAppendix(importCfg("import"), "claude", ruleBundle())
	for _, want := range []string{
		RulesStartMarker, RulesEndMarker, "## Rules",
		"@.claude/rules/r1.md", "@.claude/rules/r2.md",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("import appendix missing %q:\n%s", want, got)
		}
	}
	// Import mode references files, never inlines bodies.
	if strings.Contains(got, "rule one body") {
		t.Errorf("import appendix must not inline rule bodies:\n%s", got)
	}
}

func TestRenderRulesImportAppendix_HonorsRulesDirOverride(t *testing.T) {
	t.Parallel()
	cfg := &config.Config{Outputs: map[string]config.Output{
		"claude": {RulesMode: "import", Dir: "custom/claude", RulesDir: ".claude/conventions"},
	}}
	got := RenderRulesImportAppendix(cfg, "claude", ruleBundle())
	if !strings.Contains(got, "@.claude/conventions/r1.md") {
		t.Errorf("import appendix ignored rules-dir override:\n%s", got)
	}
}

func TestRenderRulesImportAppendix_UsesRelocatedClaudeDir(t *testing.T) {
	t.Parallel()
	cfg := &config.Config{Outputs: map[string]config.Output{
		"claude": {RulesMode: "import", Dir: "custom/claude"},
	}}
	got := RenderRulesImportAppendix(cfg, "claude", ruleBundle())
	if !strings.Contains(got, "@custom/claude/rules/r1.md") {
		t.Errorf("import appendix ignored dir override:\n%s", got)
	}
}

func TestRenderRulesImportAppendix_EmptyWhenNoRules(t *testing.T) {
	t.Parallel()
	if got := RenderRulesImportAppendix(importCfg("import"), "claude", spec.Bundle{}); got != "" {
		t.Errorf("want empty import appendix for ruleless bundle, got %q", got)
	}
}

func TestRenderRulesImportAppendix_RoundTrips(t *testing.T) {
	t.Parallel()
	body := "# Pointer body\n"
	withImports := AppendRulesAppendix(body, RenderRulesImportAppendix(importCfg("import"), "claude", ruleBundle()))
	if got := StripRulesAppendix(withImports); got != body {
		t.Errorf("strip did not restore body.\nwant %q\ngot  %q", body, got)
	}
}

func TestInlinesRulesIntoEntryPoint(t *testing.T) {
	t.Parallel()
	// junie has no native rules destination at all (#552: `.junie/rules/`
	// sits outside Junie's guidelines lookup order, so nothing ever read
	// it) and inlines into its own `.junie/AGENTS.md`, not the shared
	// root AGENTS.md this function otherwise drives.
	inline := []string{"codex", "amp", "warp", "zed", "gemini", "aider", "opencode", "crush", "junie"}
	for _, tgt := range inline {
		if !InlinesRulesIntoEntryPoint(tgt) {
			t.Errorf("%s should inline rules into its entry-point", tgt)
		}
	}
	// Targets with a native rules destination must not inline.
	for _, tgt := range []string{"claude", "cursor", "cline", "continue", "windsurf", "antigravity", "copilot", "kiro", "trae"} {
		if InlinesRulesIntoEntryPoint(tgt) {
			t.Errorf("%s has a native rules destination and must not inline", tgt)
		}
	}
}

func TestEntryPointRuleInliner(t *testing.T) {
	cases := []struct {
		name   string
		cfg    config.Config
		target string
		want   string
	}{
		{"cline reads codex's AGENTS.md", config.Config{Targets: []string{"codex", "cline"}}, "cline", "codex"},
		{"cline alone", config.Config{Targets: []string{"cline"}}, "cline", ""},
		{"trae may not read AGENTS.md", config.Config{Targets: []string{"codex", "trae"}}, "trae", ""},
		{"kilo inlines for itself", config.Config{Targets: []string{"kilo"}}, "kilo", "kilo"},
		{"unmanaged AGENTS.md", config.Config{Targets: []string{"codex", "cline"}, Sync: config.SyncConfig{Unmanaged: []string{"AGENTS.md"}}}, "cline", ""},
		{"cline on its own file", config.Config{Targets: []string{"codex", "cline"}, Outputs: map[string]config.Output{"cline": {File: "CLINE.md"}}}, "cline", ""},
		{"codex owns AGENTS.md", config.Config{Targets: []string{"codex", "cline"}, Outputs: map[string]config.Output{"codex": {RulesFile: "AGENTS.md"}}}, "cline", ""},
		{"target outside the config", config.Config{Targets: []string{"codex"}}, "kiro", "codex"},
		{"windsurf reads codex's AGENTS.md", config.Config{Targets: []string{"codex", "windsurf"}}, "windsurf", "codex"},
		{"cursor reads codex's AGENTS.md", config.Config{Targets: []string{"codex", "cursor"}}, "cursor", "codex"},
		{"cursor alone", config.Config{Targets: []string{"cursor"}}, "cursor", ""},
		{"cursor beside an AGENTS.md without rules", config.Config{Targets: []string{"cursor", "windsurf", "trae"}}, "cursor", ""},
		{"cursor beside claude only", config.Config{Targets: []string{"claude", "cursor"}}, "cursor", ""},
		{"cursor with an unmanaged AGENTS.md", config.Config{Targets: []string{"codex", "cursor"}, Sync: config.SyncConfig{Unmanaged: []string{"AGENTS.md"}}}, "cursor", ""},
		{"cursor with a moved codex entry point", config.Config{Targets: []string{"codex", "cursor"}, Outputs: map[string]config.Output{"codex": {File: "docs/AGENTS.md"}}}, "cursor", ""},
		{"trae declares it reads AGENTS.md", config.Config{Targets: []string{"codex", "trae"}, Outputs: map[string]config.Output{"trae": {RulesMode: "entry-point"}}}, "trae", "codex"},
		{"kilo on a moved entry point", config.Config{Targets: []string{"kilo"}, Outputs: map[string]config.Output{"kilo": {File: "docs/KILO.md"}}}, "kilo", ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := EntryPointRuleInliner(&c.cfg, c.target); got != c.want {
				t.Errorf("EntryPointRuleInliner(%s) = %q, want %q", c.target, got, c.want)
			}
		})
	}
}

func TestRenderRulesAppendix_StatesGlobScope(t *testing.T) {
	t.Parallel()
	rule := func(name string, meta map[string]any) spec.Entry {
		return spec.Entry{Kind: spec.KindRule, Name: name, Path: "rules/" + name + ".md", Body: "# Title\n\nbody of " + name, Meta: meta}
	}
	got := RenderRulesAppendix(spec.Bundle{Rules: []spec.Entry{
		rule("js", map[string]any{"description": "Inertia React conventions.", "globs": []any{"resources/js/**"}}),
		rule("backend", map[string]any{"globs": "app/Http/**, routes/**"}),
		rule("always", map[string]any{"globs": "src/**", "alwaysApply": true}),
		rule("catchall", map[string]any{"globs": "**/*"}),
		rule("plain", nil),
	}})
	for _, want := range []string{
		"### js\n\n<!-- source: rules/js.md headings: +3 scope: 1 -->\nApplies to: `resources/js/**`\n\n_Inertia React conventions._\n\n#### Title",
		"### backend\n\n<!-- source: rules/backend.md headings: +3 scope: 1 -->\nApplies to: `app/Http/**`, `routes/**`\n\n#### Title",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("appendix missing %q:\n%s", want, got)
		}
	}
	if n := strings.Count(got, "Applies to:"); n != 2 {
		t.Errorf("want 2 scope lines, got %d:\n%s", n, got)
	}
}

func TestRenderRulesAppendix_ScopeLineEdgeCases(t *testing.T) {
	t.Parallel()
	rule := func(name string, meta map[string]any) spec.Entry {
		return spec.Entry{Kind: spec.KindRule, Name: name, Path: "rules/" + name + ".md", Body: "body of " + name, Meta: meta}
	}
	got := RenderRulesAppendix(spec.Bundle{Rules: []spec.Entry{
		rule("viapaths", map[string]any{"paths": []any{"src/**"}}),
		rule("mixed", map[string]any{"globs": []any{"**/*", "src/**"}}),
		rule("tick", map[string]any{"globs": "src/`x`/**"}),
	}})
	if !strings.Contains(got, "<!-- source: rules/viapaths.md scope: 1 -->\nApplies to: `src/**`\n\n") {
		t.Errorf("paths-scoped rule lacks the marked scope line:\n%s", got)
	}
	if n := strings.Count(got, "Applies to:"); n != 1 {
		t.Errorf("want only the paths rule scoped, got %d lines:\n%s", n, got)
	}
	if n := strings.Count(got, "scope: 1"); n != 1 {
		t.Errorf("want one scope marker, got %d:\n%s", n, got)
	}
}
