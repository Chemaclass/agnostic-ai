package spec

import (
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

func TestSplitFrontmatter_NoFrontmatter(t *testing.T) {
	t.Parallel()
	front, body, err := splitFrontmatter([]byte("hello world"))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	meta, keys := front.meta, front.keys
	if len(meta) != 0 {
		t.Fatalf("expected empty meta, got %v", meta)
	}
	if len(keys) != 0 {
		t.Fatalf("expected empty keys, got %v", keys)
	}
	if body != "hello world" {
		t.Fatalf("body mismatch: %q", body)
	}
}

func TestSplitFrontmatter_WithFrontmatter(t *testing.T) {
	t.Parallel()
	input := []byte("---\nname: foo\ndescription: bar\n---\nbody here\n")
	front, body, err := splitFrontmatter(input)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	meta, keys := front.meta, front.keys
	if meta["name"] != "foo" {
		t.Fatalf("expected name=foo, got %v", meta["name"])
	}
	if len(keys) != 2 || keys[0] != "name" || keys[1] != "description" {
		t.Fatalf("expected ordered keys [name description], got %v", keys)
	}
	if body != "body here\n" {
		t.Fatalf("body mismatch: %q", body)
	}
}

func TestSplitFrontmatter_EmptyMeta(t *testing.T) {
	t.Parallel()
	input := []byte("---\n---\nbody only\n")
	front, body, err := splitFrontmatter(input)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	meta := front.meta
	if len(meta) != 0 {
		t.Fatalf("expected empty meta, got %v", meta)
	}
	if body != "body only\n" {
		t.Fatalf("body mismatch: %q", body)
	}
}

func TestSplitFrontmatter_MalformedYAML(t *testing.T) {
	t.Parallel()
	input := []byte("---\n: : :\n---\nbody\n")
	if _, _, err := splitFrontmatter(input); err == nil {
		t.Fatal("expected error on malformed yaml")
	}
}

func TestParseMarkdownBytes_KeepsLeadingNonMappingBlocks(t *testing.T) {
	for _, block := range []string{"Never push to main without review.", "- one\n- two", "null"} {
		t.Run(block, func(t *testing.T) {
			input := "---\n" + block + "\n---\nKeep functions small.\n"
			e, err := ParseMarkdownBytes(KindRule, []byte(input))
			if err != nil || e.Body != input {
				t.Errorf("body = %q, err=%v, want %q", e.Body, err, input)
			}
		})
	}
}

func TestParseMarkdownBytes_HeadingBlocksStayBodyAndCommentsStayFrontmatter(t *testing.T) {
	for _, block := range []string{"## Setup", "# Setup\n\ntext", "###### Deep"} {
		input := "---\n" + block + "\n---\nbody\n"
		e, err := ParseMarkdownBytes(KindRule, []byte(input))
		if err != nil || e.Body != input || !e.OpeningBlockKept {
			t.Errorf("%q: body = %q, kept=%v, err=%v", block, e.Body, e.OpeningBlockKept, err)
		}
	}
	for _, block := range []string{"#", "#note", "# \n#x"} {
		input := "---\n" + block + "\n---\nbody\n"
		e, err := ParseMarkdownBytes(KindRule, []byte(input))
		if err != nil || e.Body != "body\n" || e.OpeningBlockKept {
			t.Errorf("%q: body = %q, kept=%v, err=%v", block, e.Body, e.OpeningBlockKept, err)
		}
	}
}

func TestLoadBundle_ParsesEachKind(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()

	testutil.WriteFile(t, filepath.Join(dir, "agents", "a1.md"),
		"---\nname: a1\n---\nagent body")
	testutil.WriteFile(t, filepath.Join(dir, "skills", "s1", "SKILL.md"),
		"---\nname: s1\n---\nskill body")
	testutil.WriteFile(t, filepath.Join(dir, "rules", "r1.md"),
		"---\nname: r1\nalwaysApply: true\n---\nrule body")
	testutil.WriteFile(t, filepath.Join(dir, "hooks", "h1.yaml"),
		"name: h1\nevent: PostToolUse\nmatcher: \"*\"\ncommand: \"echo\"\n")

	cfg := defaultsForTest()
	b, err := LoadBundle(dir, cfg)
	if err != nil {
		t.Fatal(err)
	}
	entries := b.All()

	want := map[Kind]int{
		KindAgent: 1,
		KindSkill: 1,
		KindRule:  1,
		KindHook:  1,
	}
	got := map[Kind]int{}
	for _, e := range entries {
		got[e.Kind]++
	}
	for kind, n := range want {
		if got[kind] != n {
			t.Errorf("kind %s: expected %d, got %d", kind, n, got[kind])
		}
	}
}

func TestLoadBundle_NameFromFilenameIfMissing(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	testutil.WriteFile(t, filepath.Join(dir, "rules", "implicit-name.md"), "body without frontmatter")

	cfg := defaultsForTest()
	b, err := LoadBundle(dir, cfg)
	if err != nil {
		t.Fatal(err)
	}
	entries := b.All()
	if len(entries) != 1 || entries[0].Name != "implicit-name" {
		t.Fatalf("expected entry named implicit-name, got %+v", entries)
	}
}

func TestLoadBundle_SkillNameFromParentDirWhenFrontmatterMissing(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	testutil.WriteFile(t, filepath.Join(dir, "skills", "my-skill", "SKILL.md"), "skill body without frontmatter")

	cfg := defaultsForTest()
	b, err := LoadBundle(dir, cfg)
	if err != nil {
		t.Fatal(err)
	}
	entries := b.All()
	if len(entries) != 1 {
		t.Fatalf("expected 1 entry, got %d", len(entries))
	}
	if entries[0].Name != "my-skill" {
		t.Errorf("expected name=my-skill (parent dir), got %q", entries[0].Name)
	}
	if entries[0].Kind != KindSkill {
		t.Errorf("expected kind=skill, got %q", entries[0].Kind)
	}
}

// A markdown asset that lives next to a folder-based skill's SKILL.md is a
// bundled asset, not a skill of its own. It must not be promoted to a
// top-level skill (#431).
func TestLoadBundle_MarkdownAssetInsideSkillNotPromoted(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	testutil.WriteFile(t, filepath.Join(dir, "skills", "alpha", "SKILL.md"), "---\nname: alpha\n---\nskill body")
	testutil.WriteFile(t, filepath.Join(dir, "skills", "alpha", "examples.md"), "extra markdown asset")
	testutil.WriteFile(t, filepath.Join(dir, "skills", "alpha", "docs", "notes.md"), "nested markdown asset")

	cfg := defaultsForTest()
	b, err := LoadBundle(dir, cfg)
	if err != nil {
		t.Fatal(err)
	}

	skills := b.Skills
	if len(skills) != 1 {
		names := make([]string, len(skills))
		for i, s := range skills {
			names[i] = s.Name
		}
		t.Fatalf("expected 1 skill, got %d: %v", len(skills), names)
	}
	if skills[0].Name != "alpha" {
		t.Errorf("expected skill alpha, got %q", skills[0].Name)
	}
}

// Flat-file skills, including ones nested in a scope subdir, stay skills.
// They have no SKILL.md ancestor, so the asset-detection must not eat them.
func TestLoadBundle_FlatFileSkillsSurviveAssetDetection(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	testutil.WriteFile(t, filepath.Join(dir, "skills", "alpha.md"), "flat skill")
	testutil.WriteFile(t, filepath.Join(dir, "skills", "backend", "loader.md"), "scoped flat skill")
	testutil.WriteFile(t, filepath.Join(dir, "skills", "beta", "SKILL.md"), "folder skill")

	cfg := defaultsForTest()
	cfg.Sources.Skills = "skills"
	b, err := LoadBundle(dir, cfg)
	if err != nil {
		t.Fatal(err)
	}

	got := map[string]bool{}
	for _, s := range b.Skills {
		got[s.Name] = true
	}
	for _, name := range []string{"alpha", "loader", "beta"} {
		if !got[name] {
			t.Errorf("expected skill %q to load, got %v", name, got)
		}
	}
	if len(got) != 3 {
		t.Errorf("expected exactly 3 skills, got %d: %v", len(got), got)
	}
}

// A YAML file under the settings source dir loads as a settings spec
// (#432), parsed like hooks and MCPs, with its fields kept in Meta.
func TestLoadBundle_ParsesSettingsKind(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	testutil.WriteFile(t, filepath.Join(dir, "settings", "defaults.yaml"),
		"model: claude-opus-4-8\npermissions:\n  allow:\n    - Bash(go test:*)\n")

	cfg := defaultsForTest()
	cfg.Sources.Settings = "settings"
	b, err := LoadBundle(dir, cfg)
	if err != nil {
		t.Fatal(err)
	}
	settings := b.Settings
	if len(settings) != 1 {
		t.Fatalf("expected 1 settings spec, got %d", len(settings))
	}
	if settings[0].Name != "defaults" {
		t.Errorf("name = %q, want defaults (from filename)", settings[0].Name)
	}
	if settings[0].Meta["model"] != "claude-opus-4-8" {
		t.Errorf("model = %v", settings[0].Meta["model"])
	}
}

// A spec whose frontmatter name carries path separators or `..` is a path
// traversal: the name becomes a filename/dir segment in every adapter, so
// the loader rejects it instead of letting sync write outside the tree.
func TestLoadBundle_RejectsPathTraversalName(t *testing.T) {
	t.Parallel()
	for _, bad := range []string{"../escape", "../../etc/passwd", "a/b", ".."} {
		dir := t.TempDir()
		testutil.WriteFile(t, filepath.Join(dir, "rules", "r.md"), "---\nname: "+bad+"\n---\nbody")
		cfg := defaultsForTest()
		if _, err := LoadBundle(dir, cfg); err == nil {
			t.Errorf("name %q: expected load error, got nil", bad)
		}
	}
}

func TestLoadBundle_AcceptsSafeNames(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	testutil.WriteFile(t, filepath.Join(dir, "rules", "ok.md"), "---\nname: code-style\n---\nbody")
	cfg := defaultsForTest()
	b, err := LoadBundle(dir, cfg)
	if err != nil {
		t.Fatalf("safe name rejected: %v", err)
	}
	entries := b.All()
	if len(entries) != 1 || entries[0].Name != "code-style" {
		t.Errorf("expected 1 entry named code-style, got %+v", entries)
	}
}

func TestLoadBundle_AcceptsPackageStyleMCPName(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	want := "npm:@modelcontextprotocol/server-sequential.thinking"
	testutil.WriteFile(t, filepath.Join(dir, "mcps", "package.yaml"), "name: "+want+"\ncommand: npx\n")
	cfg := defaultsForTest()
	cfg.Sources.MCPs = "mcps"

	b, err := LoadBundle(dir, cfg)
	if err != nil {
		t.Fatalf("package-style MCP name rejected: %v", err)
	}
	mcps := b.MCPs
	if len(mcps) != 1 || mcps[0].Name != want {
		t.Errorf("expected 1 MCP named %q, got %+v", want, mcps)
	}
}

func TestMCPFileName(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		name string
		want string
	}{
		{"filesystem", "filesystem.yaml"},
		{"legacy:@ name", "legacy:@ name.yaml"},
		{"npm:@scope/server", "npm%3A%40scope%2Fserver.yaml"},
		{"literal%2Fname", "literal%252Fname.yaml"},
		{"scope/日本", "scope%2F%E6%97%A5%E6%9C%AC.yaml"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if got := MCPFileName(tt.name); got != tt.want {
				t.Errorf("MCPFileName(%q) = %q, want %q", tt.name, got, tt.want)
			}
		})
	}
}

func TestValidateName_MCPAllowsVendorPathsWithoutTraversal(t *testing.T) {
	t.Parallel()
	if err := ValidateName(KindMCP, "npm:@scope/server"); err != nil {
		t.Fatalf("package-style MCP name rejected: %v", err)
	}
	if err := ValidateName(KindRule, "nested/rule"); err == nil {
		t.Fatal("rule name with a slash must stay invalid")
	}
	for _, bad := range []string{"", ".", "..", "../escape", "scope/../escape", `scope\server`, "bad\x00name"} {
		if err := ValidateName(KindMCP, bad); err == nil {
			t.Errorf("MCP name %q: expected validation error", bad)
		}
	}
}

func TestValidateMCPNames_RejectsCaseFoldedFilenameCollision(t *testing.T) {
	t.Parallel()
	err := ValidateMCPNames([]string{"Foo/Bar", "foo/bar"})
	if err == nil {
		t.Fatal("expected case-folded MCP filename collision")
	}
	for _, want := range []string{"Foo/Bar", "foo/bar"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error %q does not name %q", err, want)
		}
	}
}

func TestLoadBundle_MissingDirsAreSkipped(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	cfg := defaultsForTest()
	b, err := LoadBundle(dir, cfg)
	if err != nil {
		t.Fatal(err)
	}
	entries := b.All()
	if len(entries) != 0 {
		t.Fatalf("expected 0 entries, got %d", len(entries))
	}
}

func TestLoadBundle_DerivesScopeFromLayout(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "backend", "api"), 0o755); err != nil {
		t.Fatal(err)
	}
	testutil.WriteFile(t, filepath.Join(dir, "rules", "root.md"), "body")
	testutil.WriteFile(t, filepath.Join(dir, "rules", "backend", "auth.md"), "body")
	testutil.WriteFile(t, filepath.Join(dir, "rules", "backend", "api", "limits.md"), "body")
	testutil.WriteFile(t, filepath.Join(dir, "skills", "validator", "SKILL.md"), "skill body")
	testutil.WriteFile(t, filepath.Join(dir, "skills", "backend", "loader.md"), "body")

	cfg := defaultsForTest()
	cfg.Sources.Skills = "skills"
	b, err := LoadBundle(dir, cfg)
	if err != nil {
		t.Fatal(err)
	}
	entries := b.All()

	want := map[string]string{
		"root":   "",
		"auth":   "backend",
		"limits": "backend/api",
		"loader": "backend",
	}
	for _, e := range entries {
		exp, ok := want[e.Name]
		if !ok {
			continue
		}
		if e.Scope != exp {
			t.Errorf("entry %q scope = %q, want %q", e.Name, e.Scope, exp)
		}
	}
	for _, e := range entries {
		if e.Name == "validator" && e.Scope != "" {
			t.Errorf("nested SKILL.md should have empty scope, got %q", e.Scope)
		}
	}
}

func TestEffectiveScope_FrontmatterFallback(t *testing.T) {
	t.Parallel()
	e := Entry{Meta: map[string]any{"scope": "/frontend/"}}
	if got := e.EffectiveScope(); got != "frontend" {
		t.Errorf("expected scope frontend, got %q", got)
	}
	e.Scope = "explicit"
	if got := e.EffectiveScope(); got != "explicit" {
		t.Errorf("layout scope should win, got %q", got)
	}
}

func TestParseYAML_HookFields(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	path := filepath.Join(dir, "hook.yaml")
	testutil.WriteFile(t, path, "name: foo\nevent: PreToolUse\ncommand: \"true\"\n")

	e, err := parseYAML(path)
	if err != nil {
		t.Fatal(err)
	}
	if e.Meta["name"] != "foo" {
		t.Fatalf("expected name=foo, got %v", e.Meta["name"])
	}
}

func TestLoadLayered_HigherLayerOverridesByName(t *testing.T) {
	t.Parallel()
	base := t.TempDir()
	over := t.TempDir()

	testutil.WriteFile(t, filepath.Join(base, "rules", "shared.md"),
		"---\nname: shared\n---\nbase body")
	testutil.WriteFile(t, filepath.Join(base, "rules", "only-base.md"),
		"---\nname: only-base\n---\nbase only")
	testutil.WriteFile(t, filepath.Join(over, "rules", "shared.md"),
		"---\nname: shared\n---\nover body")
	testutil.WriteFile(t, filepath.Join(over, "rules", "only-over.md"),
		"---\nname: only-over\n---\nover only")

	src := defaultsForTest().Sources
	bundle, err := LoadLayered([]Layer{
		{Name: "base", Root: base, Sources: src},
		{Name: "over", Root: over, Sources: src},
	})
	if err != nil {
		t.Fatal(err)
	}

	if len(bundle.Rules) != 3 {
		t.Fatalf("expected 3 rules, got %d", len(bundle.Rules))
	}
	got := map[string]Entry{}
	for _, e := range bundle.Rules {
		got[e.Name] = e
	}
	if got["shared"].Body != "over body" {
		t.Errorf("shared.Body = %q, want over body", got["shared"].Body)
	}
	if got["shared"].Layer != "over" {
		t.Errorf("shared.Layer = %q, want over", got["shared"].Layer)
	}
	if got["only-base"].Layer != "base" {
		t.Errorf("only-base.Layer = %q, want base", got["only-base"].Layer)
	}
	if got["only-over"].Layer != "over" {
		t.Errorf("only-over.Layer = %q, want over", got["only-over"].Layer)
	}
}

func TestLoadLayered_RecordsSameLayerDuplicatesAsShadowed(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	// Two files in one layer declaring the same name. One silently wins and
	// the other's body is lost, with nothing surfacing the loss (#582).
	testutil.WriteFile(t, filepath.Join(root, "rules", "a.md"),
		"---\nname: dupe\n---\nbody one")
	testutil.WriteFile(t, filepath.Join(root, "rules", "b.md"),
		"---\nname: dupe\n---\nbody two")

	bundle, err := LoadLayered([]Layer{
		{Name: "project", Root: root, Sources: defaultsForTest().Sources},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(bundle.Rules) != 1 {
		t.Fatalf("expected 1 surviving rule, got %d", len(bundle.Rules))
	}
	if len(bundle.Shadowed) != 1 {
		t.Fatalf("expected 1 shadowed entry, got %d", len(bundle.Shadowed))
	}
	if got := bundle.Shadowed[0].Name; got != "dupe" {
		t.Errorf("shadowed name = %q, want dupe", got)
	}
	if got := bundle.Shadowed[0].Body; got != "body one" {
		t.Errorf("shadowed body = %q, want the replaced one (body one)", got)
	}
}

func TestLoadLayered_CrossLayerOverrideIsNotShadowing(t *testing.T) {
	t.Parallel()
	base := t.TempDir()
	over := t.TempDir()
	testutil.WriteFile(t, filepath.Join(base, "rules", "shared.md"),
		"---\nname: shared\n---\nbase body")
	testutil.WriteFile(t, filepath.Join(over, "rules", "shared.md"),
		"---\nname: shared\n---\nover body")

	src := defaultsForTest().Sources
	bundle, err := LoadLayered([]Layer{
		{Name: "base", Root: base, Sources: src},
		{Name: "over", Root: over, Sources: src},
	})
	if err != nil {
		t.Fatal(err)
	}
	// Layering is the documented way to override a spec, so it must not be
	// reported as an accidental collision.
	if len(bundle.Shadowed) != 0 {
		t.Errorf("expected no shadowed entries across layers, got %v", bundle.Shadowed)
	}
}

func TestLoadLayered_PreservesOrderForExistingNames(t *testing.T) {
	t.Parallel()
	base := t.TempDir()
	over := t.TempDir()

	testutil.WriteFile(t, filepath.Join(base, "rules", "a.md"), "---\nname: a\n---\nbase a")
	testutil.WriteFile(t, filepath.Join(base, "rules", "b.md"), "---\nname: b\n---\nbase b")
	testutil.WriteFile(t, filepath.Join(over, "rules", "a.md"), "---\nname: a\n---\nover a")

	src := defaultsForTest().Sources
	bundle, err := LoadLayered([]Layer{
		{Name: "base", Root: base, Sources: src},
		{Name: "over", Root: over, Sources: src},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(bundle.Rules) != 2 {
		t.Fatalf("expected 2 rules, got %d", len(bundle.Rules))
	}
	if bundle.Rules[0].Name != "a" || bundle.Rules[1].Name != "b" {
		t.Fatalf("order changed: %+v", bundle.Rules)
	}
	if bundle.Rules[0].Body != "over a" {
		t.Errorf("expected override body, got %q", bundle.Rules[0].Body)
	}
}

func TestLoadBundle_TagsLayerProject(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	testutil.WriteFile(t, filepath.Join(dir, "rules", "x.md"), "---\nname: x\n---\nbody")
	bundle, err := LoadBundle(dir, defaultsForTest())
	if err != nil {
		t.Fatal(err)
	}
	if len(bundle.Rules) != 1 || bundle.Rules[0].Layer != "project" {
		t.Fatalf("expected layer=project, got %+v", bundle.Rules)
	}
}

func TestEntry_EmitsTo(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name   string
		meta   map[string]any
		target string
		want   bool
	}{
		{"no scoping → all targets", nil, "claude", true},
		{"empty target → permissive", map[string]any{"target": "claude"}, "", true},
		{"target match", map[string]any{"target": "claude"}, "claude", true},
		{"target mismatch", map[string]any{"target": "codex"}, "claude", false},
		{"targets list match", map[string]any{"targets": []any{"claude", "codex"}}, "codex", true},
		{"targets list miss", map[string]any{"targets": []any{"claude"}}, "codex", false},
		{"targets []string match", map[string]any{"targets": []string{"gemini"}}, "gemini", true},
		{"targets []string miss", map[string]any{"targets": []string{"gemini"}}, "claude", false},
		{"empty target string falls through to permissive", map[string]any{"target": ""}, "claude", true},
		{"empty targets list permissive", map[string]any{"targets": []any{}}, "claude", true},
		// target-exclude (single string): emits everywhere except the
		// named target. Mirrors target: but negated. Closes #292.
		{"target-exclude string blocks named", map[string]any{"target-exclude": "gemini"}, "gemini", false},
		{"target-exclude string passes other", map[string]any{"target-exclude": "gemini"}, "claude", true},
		// targets-exclude (list): blocks every listed target, emits to
		// the rest.
		{"targets-exclude []any blocks listed", map[string]any{"targets-exclude": []any{"gemini", "aider"}}, "aider", false},
		{"targets-exclude []any passes unlisted", map[string]any{"targets-exclude": []any{"gemini", "aider"}}, "claude", true},
		{"targets-exclude []string blocks listed", map[string]any{"targets-exclude": []string{"copilot"}}, "copilot", false},
		// Empty exclude list is permissive (do not block anything).
		{"empty targets-exclude is permissive", map[string]any{"targets-exclude": []any{}}, "claude", true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			e := Entry{Kind: KindHook, Meta: tc.meta}
			if got := e.EmitsTo(tc.target); got != tc.want {
				t.Errorf("EmitsTo(%q) = %v, want %v (meta=%v)", tc.target, got, tc.want, tc.meta)
			}
		})
	}
}

// Bundle.For filters every kind by EmitsTo so adapters see only the
// entries scoped to their target. Mirrors Bundle.HooksFor across
// agents/skills/rules/mcps/commands. Closes #292.
func TestBundle_For(t *testing.T) {
	t.Parallel()
	b := Bundle{
		Agents: []Entry{
			{Kind: KindAgent, Name: "a1"},
			{Kind: KindAgent, Name: "a2", Meta: map[string]any{"target": "codex"}},
		},
		Skills: []Entry{
			{Kind: KindSkill, Name: "s1", Meta: map[string]any{"targets": []any{"claude"}}},
		},
		Rules: []Entry{
			{Kind: KindRule, Name: "r1"},
			{Kind: KindRule, Name: "r2", Meta: map[string]any{"target-exclude": "claude"}},
		},
		MCPs: []Entry{
			{Kind: KindMCP, Name: "m1", Meta: map[string]any{"targets-exclude": []any{"codex"}}},
		},
		Commands: []Entry{
			{Kind: KindCommand, Name: "c1", Meta: map[string]any{"target": "claude"}},
		},
		Hooks: []Entry{
			{Kind: KindHook, Name: "h1"},
			{Kind: KindHook, Name: "h2", Meta: map[string]any{"target": "codex"}},
		},
	}
	claude := b.For("claude")
	if names := agentNames(claude.Agents); !slices.Equal(names, []string{"a1"}) {
		t.Errorf("claude agents = %v, want [a1]", names)
	}
	if names := agentNames(claude.Skills); !slices.Equal(names, []string{"s1"}) {
		t.Errorf("claude skills = %v, want [s1]", names)
	}
	if names := agentNames(claude.Rules); !slices.Equal(names, []string{"r1"}) {
		t.Errorf("claude rules = %v, want [r1] (r2 excluded)", names)
	}
	if names := agentNames(claude.MCPs); !slices.Equal(names, []string{"m1"}) {
		t.Errorf("claude mcps = %v, want [m1]", names)
	}
	if names := agentNames(claude.Commands); !slices.Equal(names, []string{"c1"}) {
		t.Errorf("claude commands = %v, want [c1]", names)
	}
	if names := agentNames(claude.Hooks); !slices.Equal(names, []string{"h1"}) {
		t.Errorf("claude hooks = %v, want [h1]", names)
	}

	codex := b.For("codex")
	if names := agentNames(codex.Agents); !slices.Equal(names, []string{"a1", "a2"}) {
		t.Errorf("codex agents = %v, want [a1 a2]", names)
	}
	if names := agentNames(codex.Skills); !slices.Equal(names, []string{}) {
		t.Errorf("codex skills = %v, want []", names)
	}
	if names := agentNames(codex.MCPs); !slices.Equal(names, []string{}) {
		t.Errorf("codex mcps = %v, want [] (excluded)", names)
	}

	if all := b.For(""); len(all.Agents) != 2 || len(all.Hooks) != 2 {
		t.Errorf("empty target = identity copy, got agents=%d hooks=%d", len(all.Agents), len(all.Hooks))
	}
}

func agentNames(es []Entry) []string {
	out := make([]string, 0, len(es))
	for _, e := range es {
		out = append(out, e.Name)
	}
	return out
}

func TestBundle_HooksFor(t *testing.T) {
	t.Parallel()
	all := Bundle{Hooks: []Entry{
		{Kind: KindHook, Name: "a"},
		{Kind: KindHook, Name: "b", Meta: map[string]any{"target": "claude"}},
		{Kind: KindHook, Name: "c", Meta: map[string]any{"target": "codex"}},
		{Kind: KindHook, Name: "d", Meta: map[string]any{"targets": []any{"claude", "gemini"}}},
	}}
	got := all.HooksFor("claude")
	gotNames := make([]string, len(got))
	for i, h := range got {
		gotNames[i] = h.Name
	}
	want := []string{"a", "b", "d"}
	if len(got) != len(want) {
		t.Fatalf("HooksFor(claude) = %v, want %v", gotNames, want)
	}
	for i, n := range want {
		if gotNames[i] != n {
			t.Errorf("at %d: got %q, want %q", i, gotNames[i], n)
		}
	}
	if untouched := all.HooksFor(""); len(untouched) != 4 {
		t.Errorf("empty target should return all hooks, got %d", len(untouched))
	}
}

func defaultsForTest() *config.Config {
	return &config.Config{
		Sources: config.Sources{
			Agents: "agents",
			Skills: "skills",
			Rules:  "rules",
			Hooks:  "hooks",
		},
	}
}

func TestLoadBundle_ListsTheFilesOfAFolderSkill(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	testutil.WriteFile(t, filepath.Join(dir, "skills", "alpha", "SKILL.md"), "---\nname: alpha\n---\nskill body")
	testutil.WriteFile(t, filepath.Join(dir, "skills", "alpha", "scripts", "run.sh"), "#!/bin/sh\n")
	testutil.WriteFile(t, filepath.Join(dir, "skills", "beta", "SKILL.md"), "---\nname: beta\n---\nbeta body")

	b, err := LoadBundle(dir, defaultsForTest())
	if err != nil {
		t.Fatal(err)
	}

	got := map[string][]string{}
	for _, s := range b.Skills {
		if s.Assets == nil {
			t.Fatalf("%s: assets not listed at load", s.Name)
		}
		for _, f := range *s.Assets {
			got[s.Name] = append(got[s.Name], f.Rel)
		}
	}
	if want := []string{"SKILL.md", "scripts/run.sh"}; !slices.Equal(got["alpha"], want) {
		t.Errorf("alpha files = %v, want %v", got["alpha"], want)
	}
	if want := []string{"SKILL.md"}; !slices.Equal(got["beta"], want) {
		t.Errorf("beta files = %v, want %v", got["beta"], want)
	}
}

// A key written twice in one frontmatter block keeps its last value, and
// the entry names the key so lint can report it (#2202).
func TestParseMarkdownBytes_RecordsRepeatedFrontmatterKeys(t *testing.T) {
	t.Parallel()
	e, err := ParseMarkdownBytes(KindSkill, []byte("---\nname: web\nworkspaces: [apps/web]\ndescription: Web.\nworkspaces: [apps/api]\nname: web\nworkspaces: [apps/web]\n---\nBody.\n"))
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"workspaces", "name"}; !slices.Equal(e.DuplicateKeys, want) {
		t.Errorf("DuplicateKeys = %v, want %v", e.DuplicateKeys, want)
	}
	if want := []string{"name", "workspaces", "description"}; !slices.Equal(e.MetaKeys, want) {
		t.Errorf("MetaKeys = %v, want %v", e.MetaKeys, want)
	}
	if got := e.Meta["workspaces"].([]any); len(got) != 1 || got[0] != "apps/web" {
		t.Errorf("workspaces = %v, want the last value", got)
	}
}

func TestParseYAMLBytes_RecordsRepeatedKeys(t *testing.T) {
	t.Parallel()
	e, err := ParseYAMLBytes(KindHook, []byte("event: PostToolUse\ncommand: a\ncommand: b\n"))
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"command"}; !slices.Equal(e.DuplicateKeys, want) {
		t.Errorf("DuplicateKeys = %v, want %v", e.DuplicateKeys, want)
	}
}

func TestParseMarkdownBytes_LeavesDuplicateKeysEmptyWhenEachKeyIsOnce(t *testing.T) {
	t.Parallel()
	e, err := ParseMarkdownBytes(KindSkill, []byte("---\nname: web\ndescription: Web.\nx-claude:\n  model: a\n  other: b\nx-codex:\n  model: c\n---\nBody.\n"))
	if err != nil {
		t.Fatal(err)
	}
	if len(e.DuplicateKeys) != 0 {
		t.Errorf("DuplicateKeys = %v, want none", e.DuplicateKeys)
	}
}

func TestValidateName_RefusesTheGitFolder(t *testing.T) {
	t.Parallel()
	for _, bad := range []string{".git", ".GIT ", ".Git."} {
		if err := ValidateName(KindSkill, bad); err == nil || !strings.Contains(err.Error(), "Git folder") {
			t.Errorf("skill name %q: error = %v, want one naming the Git folder", bad, err)
		}
	}
	if err := ValidateName(KindMCP, "vendor/.git"); err == nil {
		t.Error("MCP name with a .git segment: expected validation error")
	}
	for _, good := range []string{".github", "git", "gitlab"} {
		if err := ValidateName(KindSkill, good); err != nil {
			t.Errorf("skill name %q rejected: %v", good, err)
		}
	}
}

func TestParseMarkdownBytes_CommentedKeysStayEmptyFrontmatter(t *testing.T) {
	for _, block := range []string{"# description: TODO", "# paths: src/**\n# globs: x", "#name: x\n# model : y"} {
		for _, kind := range []Kind{KindRule, KindAgent} {
			e, err := ParseMarkdownBytes(kind, []byte("---\n"+block+"\n---\nbody\n"))
			if err != nil || e.Body != "body\n" || e.OpeningBlockKept {
				t.Errorf("%s %q: body = %q, kept=%v, err=%v", kind, block, e.Body, e.OpeningBlockKept, err)
			}
		}
	}
}

func TestExtendEntry_CarriesKeptOpeningBlockFromSharedBody(t *testing.T) {
	base := Entry{Kind: KindRule, Body: "---\nprose\n---\ntext\n", OpeningBlockKept: true}
	got := extendEntry(base, Entry{Kind: KindRule, Meta: map[string]any{"description": "d"}})
	if !got.OpeningBlockKept {
		t.Error("local layer over a shared body lost OpeningBlockKept")
	}
}

func TestSplitFrontmatter_ReportsOnlyAnUnclosedBlockAsUnclosed(t *testing.T) {
	cases := map[string]bool{
		"---\ndescription: x\nBody\n":                            true,
		"---\ndescription: x\n---\nBody\n":                       false,
		"---\n# description: TODO\n---\n---\nUse short names.\n": false,
		"Body only\n": false,
		// A four-dash divider is not an opener.
		"----\nKeep tests fast.\n": false,
		// The split takes a line that starts with the delimiter as a
		// closer, so the header is closed.
		"---\ndescription: x\n---suffix\nBody\n": false,
		"---\ndescription: x\n----\nBody\n":      false,
		"---\ndescription: x\n--- \nBody\n":      false,
		"--- \ndescription: x\nBody\n":           true,
	}
	for input, want := range cases {
		front, _, err := splitFrontmatter([]byte(input))
		if err != nil {
			t.Fatalf("%q: %v", input, err)
		}
		if front.unclosed != want {
			t.Errorf("%q: unclosed = %v, want %v", input, front.unclosed, want)
		}
	}
}

// The flag must not move the split: these inputs keep the metadata and
// body they had before it existed.
func TestSplitFrontmatter_LooseDelimitersSplitAsBefore(t *testing.T) {
	front, body, err := splitFrontmatter([]byte("---\ndescription: x\n---suffix\nBody\n"))
	if err != nil {
		t.Fatal(err)
	}
	if front.meta["description"] != "x" || body != "suffix\nBody\n" {
		t.Errorf("meta = %v, body = %q", front.meta, body)
	}
	front, body, err = splitFrontmatter([]byte("----\nKeep tests fast.\n"))
	if err != nil {
		t.Fatal(err)
	}
	if len(front.meta) != 0 || body != "----\nKeep tests fast.\n" {
		t.Errorf("meta = %v, body = %q", front.meta, body)
	}
}

// A skill folder that is its own clone, or a skills folder that is one,
// lists no file of its history and makes no skill from it (#4766).
func TestLoadBundle_LeavesOutTheHistoryOfASkillClone(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	testutil.WriteFile(t, filepath.Join(dir, "skills", "alpha", "SKILL.md"), "---\nname: alpha\n---\nskill body")
	testutil.WriteFile(t, filepath.Join(dir, "skills", "alpha", "run.sh"), "#!/bin/sh\n")
	testutil.WriteFile(t, filepath.Join(dir, "skills", "alpha", ".git", "HEAD"), "ref: refs/heads/main\n")
	testutil.WriteFile(t, filepath.Join(dir, "skills", "alpha", ".git", "refs", "heads", "notes.md"), "---\nname: notes\n---\nnot a skill")
	testutil.WriteFile(t, filepath.Join(dir, "skills", "beta", "SKILL.md"), "---\nname: beta\n---\nbeta body")
	testutil.WriteFile(t, filepath.Join(dir, "skills", "beta", ".git"), "gitdir: /nowhere\n")
	testutil.WriteFile(t, filepath.Join(dir, "skills", ".git", "notes", "SKILL.md"), "---\nname: notes\n---\nnot a skill")
	testutil.WriteFile(t, filepath.Join(dir, "skills", ".git", "notes.md"), "---\nname: notes\n---\nnot a skill")

	b, err := LoadBundle(dir, defaultsForTest())
	if err != nil {
		t.Fatal(err)
	}
	got := map[string][]string{}
	for _, s := range b.Skills {
		if s.Assets == nil {
			t.Fatalf("%s: assets not listed at load", s.Name)
		}
		got[s.Name] = []string{}
		for _, f := range *s.Assets {
			got[s.Name] = append(got[s.Name], f.Rel)
		}
	}
	want := map[string][]string{"alpha": {"SKILL.md", "run.sh"}, "beta": {"SKILL.md"}}
	if !maps.EqualFunc(got, want, slices.Equal[[]string]) {
		t.Errorf("skills and their files = %v, want %v", got, want)
	}
}

// A folder of installed packages in a skill is no asset, and no spec
// of any kind comes from one (#4777).
func TestLoadBundle_LeavesOutInstalledPackagesOfASkill(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	testutil.WriteFile(t, filepath.Join(dir, "skills", "alpha", "SKILL.md"), "---\nname: alpha\n---\nskill body")
	testutil.WriteFile(t, filepath.Join(dir, "skills", "alpha", "node_modules", "pkg", "index.js"), "x\n")
	testutil.WriteFile(t, filepath.Join(dir, "skills", "node_modules", "pkg", "SKILL.md"), "---\nname: pkg\n---\nnot a skill")
	testutil.WriteFile(t, filepath.Join(dir, "skills", "beta", "SKILL.md"), "---\nname: beta\n---\nbeta body")
	testutil.WriteFile(t, filepath.Join(dir, "skills", "beta", "node_modules"), "a file, not a folder\n")
	testutil.WriteFile(t, filepath.Join(dir, "rules", "node_modules", "pkg", "r.md"), "a package rule")
	testutil.WriteFile(t, filepath.Join(dir, "agents", "node_modules", "pkg", "a.md"), "---\nname: a\n---\na package agent")

	b, err := LoadBundle(dir, defaultsForTest())
	if err != nil {
		t.Fatal(err)
	}
	got := map[string][]string{}
	for _, s := range b.Skills {
		got[s.Name] = []string{}
		for _, f := range *s.Assets {
			got[s.Name] = append(got[s.Name], f.Rel)
		}
	}
	want := map[string][]string{"alpha": {"SKILL.md"}, "beta": {"SKILL.md", "node_modules"}}
	if !maps.EqualFunc(got, want, slices.Equal[[]string]) {
		t.Errorf("skills and their files = %v, want %v", got, want)
	}
	if len(b.Rules) != 0 || len(b.Agents) != 0 {
		t.Errorf("specs loaded from installed packages: %d rules, %d agents", len(b.Rules), len(b.Agents))
	}
}
