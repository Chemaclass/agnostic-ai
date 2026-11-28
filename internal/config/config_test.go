package config

import (
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
)

func TestLoad_Defaults(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, ConfigFileName),
		[]byte("sources:\n  agents: ''\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	cfg, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Version != 1 {
		t.Errorf("expected version 1, got %d", cfg.Version)
	}
	wantSources := Sources{
		Agents:       ".agnostic-ai/agents",
		Skills:       ".agnostic-ai/skills",
		Rules:        ".agnostic-ai/rules",
		Hooks:        ".agnostic-ai/hooks",
		MCPs:         ".agnostic-ai/mcps",
		Commands:     ".agnostic-ai/commands",
		Settings:     ".agnostic-ai/settings",
		Reviews:      ".agnostic-ai/reviews",
		Environments: ".agnostic-ai/environments",
		Ignore:       ".agnostic-ai/ignore",
	}
	if cfg.Sources != wantSources {
		t.Errorf("sources = %+v, want %+v", cfg.Sources, wantSources)
	}
	if cfg.OnUnsupported != "warn" {
		t.Errorf("expected default warn, got %q", cfg.OnUnsupported)
	}
	if len(cfg.Targets) == 0 {
		t.Error("expected default targets to be populated")
	}
}

func TestLoad_Overrides(t *testing.T) {
	dir := t.TempDir()
	yaml := `
version: 1
sources:
  agents: prompts/agents
  rules: prompts/rules
targets:
  - claude
  - cursor
outputs:
  claude:
    dir: vendor/.claude
    rules-file: vendor/CLAUDE.md
on-unsupported: error
`
	if err := os.WriteFile(filepath.Join(dir, ConfigFileName),
		[]byte(yaml), 0o644); err != nil {
		t.Fatal(err)
	}

	cfg, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Sources.Agents != "prompts/agents" {
		t.Errorf("agents override not applied: %q", cfg.Sources.Agents)
	}
	if len(cfg.Targets) != 2 {
		t.Errorf("expected 2 targets, got %d", len(cfg.Targets))
	}
	out := cfg.Outputs["claude"]
	if out.Dir != "vendor/.claude" || out.RulesFile != "vendor/CLAUDE.md" {
		t.Errorf("output overrides not applied: %+v", out)
	}
	if cfg.OnUnsupported != "error" {
		t.Errorf("expected error, got %q", cfg.OnUnsupported)
	}
	// Defaults still fill missing source
	if cfg.Sources.Skills != ".agnostic-ai/skills" {
		t.Errorf("expected default skills, got %q", cfg.Sources.Skills)
	}
}

func TestLoad_VerifyCommandPreservesArgv(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, ConfigFileName), []byte(`version: 1
verify:
  command: [./scripts/verify-harness, --strict]
`), 0o644); err != nil {
		t.Fatal(err)
	}

	cfg, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"./scripts/verify-harness", "--strict"}
	if !reflect.DeepEqual(cfg.Verify.Command, want) {
		t.Errorf("verify command = %v, want %v", cfg.Verify.Command, want)
	}
}

func TestDefaultTargets(t *testing.T) {
	// amp, warp, jules, goose, and augment are intentionally absent:
	// each only contributes to the shared root AGENTS.md and has no
	// unique default output, so the default set keeps to targets with a
	// native surface of their own.
	want := []string{
		"claude", "codex", "gemini", "qwen", "cursor",
		"copilot", "aider", "cline", "windsurf", "continue",
		"zed", "opencode", "antigravity",
		"junie", "kiro", "crush", "trae",
		"qoder", "openhands", "factory", "kilo", "pi", "vibe",
	}
	targets := DefaultTargets()
	if len(targets) != len(want) {
		t.Fatalf("expected %d targets, got %d: %v", len(want), len(targets), targets)
	}
	wantSet := make(map[string]bool, len(want))
	for _, w := range want {
		wantSet[w] = true
	}
	for _, tgt := range targets {
		if !wantSet[tgt] {
			t.Errorf("unexpected target %q in DefaultTargets()", tgt)
		}
	}
	for _, banned := range []string{"amp", "warp"} {
		for _, tgt := range targets {
			if tgt == banned {
				t.Errorf("%q must not be in DefaultTargets (collides with codex on AGENTS.md)", banned)
			}
		}
	}
}

func TestLoad_MissingFile(t *testing.T) {
	dir := t.TempDir()
	_, err := Load(dir)
	if err == nil {
		t.Fatal("expected error when config file is missing")
	}
}

func TestLoad_MalformedYAML(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, ConfigFileName),
		[]byte("targets: [unclosed\n  - bad\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	_, err := Load(dir)
	if err == nil {
		t.Fatal("expected error on malformed yaml")
	}
}

func TestLoad_LegacyWarningFiresOncePerPath(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, LegacyConfigFileName),
		[]byte("version: 1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	// Reset the dedupe map so this test is independent of other tests
	// that already loaded a legacy file in the same process.
	legacyWarnedPaths = sync.Map{}

	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	origStderr := os.Stderr
	os.Stderr = w
	t.Cleanup(func() { os.Stderr = origStderr })

	for i := range 5 {
		if _, err := Load(dir); err != nil {
			t.Fatalf("load %d: %v", i, err)
		}
	}
	_ = w.Close()

	buf := make([]byte, 4096)
	n, _ := r.Read(buf)
	got := string(buf[:n])
	count := strings.Count(got, "is deprecated. Rename to")
	if count != 1 {
		t.Errorf("expected 1 deprecation warning across 5 loads, got %d: %q", count, got)
	}
}

func TestLoad_LegacyFilenameFallback(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, LegacyConfigFileName),
		[]byte("version: 1\ntargets:\n  - claude\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg, sources, err := LoadWithSources(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg.Targets) != 1 || cfg.Targets[0] != "claude" {
		t.Errorf("expected claude only, got %v", cfg.Targets)
	}
	if len(sources) != 1 || filepath.Base(sources[0]) != LegacyConfigFileName {
		t.Errorf("expected legacy filename in sources, got %v", sources)
	}
}

func TestLoad_NewFilenamePreferredOverLegacy(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, LegacyConfigFileName),
		[]byte("version: 1\ntargets:\n  - codex\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, ConfigFileName),
		[]byte("version: 1\ntargets:\n  - claude\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg, sources, err := LoadWithSources(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg.Targets) != 1 || cfg.Targets[0] != "claude" {
		t.Errorf("expected new filename to win, got %v", cfg.Targets)
	}
	if filepath.Base(sources[0]) != ConfigFileName {
		t.Errorf("expected new filename in sources, got %v", sources)
	}
}

func TestLoad_LocalOverrideDeepMerge(t *testing.T) {
	dir := t.TempDir()
	base := `
version: 1
sources:
  agents: prompts/agents
targets:
  - claude
  - cursor
outputs:
  claude:
    dir: vendor/.claude
    rules-file: vendor/CLAUDE.md
on-unsupported: warn
`
	local := `
on-unsupported: error
sources:
  agents: null
outputs:
  claude:
    dir: .claude-local
  codex:
    dir: .codex-local
`
	if err := os.WriteFile(filepath.Join(dir, ConfigFileName),
		[]byte(base), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, LocalOverrideFileName),
		[]byte(local), 0o644); err != nil {
		t.Fatal(err)
	}

	cfg, sources, err := LoadWithSources(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(sources) != 2 {
		t.Fatalf("expected base + local in sources, got %v", sources)
	}
	if cfg.OnUnsupported != "error" {
		t.Errorf("scalar should be replaced by local, got %q", cfg.OnUnsupported)
	}
	if cfg.Sources.Agents != ".agnostic-ai/agents" {
		t.Errorf("local null source should use the default, got %q", cfg.Sources.Agents)
	}
	if cfg.Outputs["claude"].Dir != ".claude-local" {
		t.Errorf("nested map should merge: claude.dir = %q", cfg.Outputs["claude"].Dir)
	}
	if cfg.Outputs["claude"].RulesFile != "vendor/CLAUDE.md" {
		t.Errorf("base field should survive merge: claude.rules-file = %q",
			cfg.Outputs["claude"].RulesFile)
	}
	if cfg.Outputs["codex"].Dir != ".codex-local" {
		t.Errorf("local-only output should be added: %+v", cfg.Outputs["codex"])
	}
}

func TestLoad_LocalOverrideReplacesSlice(t *testing.T) {
	dir := t.TempDir()
	base := `
version: 1
targets:
  - claude
  - cursor
  - codex
`
	local := `
targets:
  - claude
`
	if err := os.WriteFile(filepath.Join(dir, ConfigFileName),
		[]byte(base), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, LocalOverrideFileName),
		[]byte(local), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(cfg.Targets, []string{"claude"}) {
		t.Errorf("slice should be replaced wholesale, got %v", cfg.Targets)
	}
}

func TestLoad_LocalOverrideOverBaseWithNoDocument(t *testing.T) {
	for _, base := range []string{"", "\n", "# only a comment\n"} {
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, ConfigFileName), []byte(base), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, LocalOverrideFileName), []byte("targets: [claude]\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		cfg, err := Load(dir)
		if err != nil {
			t.Fatalf("base %q: %v", base, err)
		}
		if !reflect.DeepEqual(cfg.Targets, []string{"claude"}) {
			t.Errorf("base %q: targets = %v", base, cfg.Targets)
		}
	}
}

func TestLoad_LocalOverrideAloneIsNotEnough(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, LocalOverrideFileName),
		[]byte("version: 1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	_, err := Load(dir)
	if err == nil {
		t.Fatal("local-only should error: base file is required")
	}
}

func TestDeepMerge_NestedMaps(t *testing.T) {
	dst := map[string]any{
		"a": map[string]any{"x": 1, "y": 2},
		"b": "keep",
	}
	src := map[string]any{
		"a": map[string]any{"y": 20, "z": 30},
		"c": "new",
	}
	deepMerge(dst, src)

	a := dst["a"].(map[string]any)
	gotKeys := make([]string, 0, len(a))
	for k := range a {
		gotKeys = append(gotKeys, k)
	}
	slices.Sort(gotKeys)
	wantKeys := []string{"x", "y", "z"}
	if !reflect.DeepEqual(gotKeys, wantKeys) {
		t.Errorf("merged map keys = %v, want %v", gotKeys, wantKeys)
	}
	if a["x"] != 1 || a["y"] != 20 || a["z"] != 30 {
		t.Errorf("merged values wrong: %+v", a)
	}
	if dst["b"] != "keep" {
		t.Errorf("unrelated key should survive: %v", dst["b"])
	}
	if dst["c"] != "new" {
		t.Errorf("new top-level key should be added: %v", dst["c"])
	}
}

func TestDefaultTargets_GrokNeedsExplicitInstructionPolicy(t *testing.T) {
	for _, target := range DefaultTargets() {
		if target == "grok" {
			t.Fatal("Grok skips ignored instructions and must be selected explicitly")
		}
	}
}

func TestTeamBuiltins_IgnoresLocalOverride(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, ConfigFileName), []byte("version: 1\nbuiltins: [handoff]\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, LocalOverrideFileName), []byte("builtins: [caveman]\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	got, err := TeamBuiltins(dir)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, []string{"handoff"}) {
		t.Errorf("TeamBuiltins = %v, want [handoff]", got)
	}
}

func TestLoad_LocalNullKeepsSharedMaps(t *testing.T) {
	dir := t.TempDir()
	base := "version: 1\ntargets: [codex]\noutputs:\n  codex:\n    config:\n      sandbox: read-only\ngitignore:\n  enabled: true\n"
	local := "outputs:\n  # claude:\n  #   model: x\ngitignore:\n"
	if err := os.WriteFile(filepath.Join(dir, ConfigFileName), []byte(base), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, LocalOverrideFileName), []byte(local), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Outputs == nil || cfg.Outputs["codex"].Config == nil || cfg.Outputs["codex"].Config.Sandbox != "read-only" {
		t.Errorf("shared outputs lost: %+v", cfg.Outputs)
	}
	if !cfg.Gitignore.Enabled {
		t.Error("shared gitignore.enabled lost")
	}
}

func TestLoad_LocalEmptyMapClearsSharedMap(t *testing.T) {
	dir := t.TempDir()
	base := "version: 1\ntargets: [codex]\noutputs:\n  codex:\n    config:\n      sandbox: read-only\n"
	if err := os.WriteFile(filepath.Join(dir, ConfigFileName), []byte(base), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, LocalOverrideFileName), []byte("outputs: {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg.Outputs) != 0 {
		t.Errorf("explicit {} should clear outputs, got %+v", cfg.Outputs)
	}
}
