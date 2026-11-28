package spec

import (
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

func loadExtending(t *testing.T, base, local string) Bundle {
	t.Helper()
	src := defaultsForTest().Sources
	src.MCPs, src.Settings = "mcps", "settings"
	b, err := LoadLayered([]Layer{
		{Name: "project", Root: base, Sources: src},
		{Name: "local", Root: local, Sources: src, Extends: true},
	})
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestLoadLayered_LocalLayerOverridesOneFieldAndExtendsTheBody(t *testing.T) {
	t.Parallel()
	base, local := t.TempDir(), t.TempDir()
	testutil.WriteFile(t, filepath.Join(base, "skills", "custom", "SKILL.md"),
		"---\nname: custom\ndescription: Shared skill\nmodel:\n  claude: sonnet\n  codex: gpt\n---\nfoo for\n")
	testutil.WriteFile(t, filepath.Join(local, "skills", "custom", "SKILL.md"),
		"---\nname: custom\nmodel:\n  claude: opus\n---\n::parent\nbar baz\n")

	got := loadExtending(t, base, local).Skills[0]
	if want := map[string]any{"claude": "opus", "codex": "gpt"}; !reflect.DeepEqual(got.Meta["model"], want) {
		t.Errorf("model = %v, want %v", got.Meta["model"], want)
	}
	if got.Meta["description"] != "Shared skill" {
		t.Errorf("description = %v, want the shared one", got.Meta["description"])
	}
	if got.Body != "foo for\nbar baz\n" {
		t.Errorf("body = %q, want the shared body then the local lines", got.Body)
	}
	if got.Layer != "local" {
		t.Errorf("layer = %q, want local", got.Layer)
	}
}

func TestLoadLayered_LocalLayerKeepsTheSharedBodyWhenItsOwnIsEmpty(t *testing.T) {
	t.Parallel()
	base, local := t.TempDir(), t.TempDir()
	testutil.WriteFile(t, filepath.Join(base, "agents", "reviewer.md"), "---\nname: reviewer\nmodel: sonnet\n---\nReview carefully.\n")
	testutil.WriteFile(t, filepath.Join(local, "agents", "reviewer.md"), "---\nname: reviewer\nmodel: opus\n---\n")

	got := loadExtending(t, base, local).Agents[0]
	if got.Meta["model"] != "opus" || got.Body != "Review carefully.\n" {
		t.Errorf("got model %v body %q", got.Meta["model"], got.Body)
	}
}

func TestLoadLayered_LocalLayerBodyWithoutParentReplacesTheSharedOne(t *testing.T) {
	t.Parallel()
	base, local := t.TempDir(), t.TempDir()
	testutil.WriteFile(t, filepath.Join(base, "rules", "style.md"), "---\nname: style\n---\nShared.\n")
	testutil.WriteFile(t, filepath.Join(local, "rules", "style.md"), "---\nname: style\n---\nMine.\n")

	if got := loadExtending(t, base, local).Rules[0].Body; got != "Mine.\n" {
		t.Errorf("body = %q, want the local body", got)
	}
}

func TestLoadLayered_LocalLayerParentCanWrapTheSharedBody(t *testing.T) {
	t.Parallel()
	base, local := t.TempDir(), t.TempDir()
	testutil.WriteFile(t, filepath.Join(base, "rules", "style.md"), "---\nname: style\n---\nShared.\n")
	testutil.WriteFile(t, filepath.Join(local, "rules", "style.md"), "---\nname: style\n---\nBefore.\n::parent\nAfter.\n")

	if got := loadExtending(t, base, local).Rules[0].Body; got != "Before.\nShared.\nAfter.\n" {
		t.Errorf("body = %q", got)
	}
}

func TestLoadLayered_LocalLayerNullDeletesAField(t *testing.T) {
	t.Parallel()
	base, local := t.TempDir(), t.TempDir()
	testutil.WriteFile(t, filepath.Join(base, "agents", "reviewer.md"), "---\nname: reviewer\ntools: [Read, Bash]\nmodel: sonnet\n---\nBody.\n")
	testutil.WriteFile(t, filepath.Join(local, "agents", "reviewer.md"), "---\nname: reviewer\ntools: null\n---\n")

	got := loadExtending(t, base, local).Agents[0]
	if _, ok := got.Meta["tools"]; ok {
		t.Errorf("tools kept: %v", got.Meta["tools"])
	}
	for _, k := range got.MetaKeys {
		if k == "tools" {
			t.Errorf("tools kept in key order: %v", got.MetaKeys)
		}
	}
	if got.Meta["model"] != "sonnet" {
		t.Errorf("model = %v, want the shared one", got.Meta["model"])
	}
}

func TestLoadLayered_LocalLayerMergesMapsAndReplacesLists(t *testing.T) {
	t.Parallel()
	base, local := t.TempDir(), t.TempDir()
	testutil.WriteFile(t, filepath.Join(base, "mcps", "docs.yaml"), "name: docs\ncommand: npx\nargs: [a, b]\nenv:\n  A: \"1\"\n  B: \"2\"\n")
	testutil.WriteFile(t, filepath.Join(local, "mcps", "docs.yaml"), "name: docs\nargs: [c]\nenv:\n  B: \"3\"\n  C: \"4\"\n")

	got := loadExtending(t, base, local).MCPs[0]
	if !reflect.DeepEqual(got.Meta["args"], []any{"c"}) {
		t.Errorf("args = %v, want the local list", got.Meta["args"])
	}
	if want := map[string]any{"A": "1", "B": "3", "C": "4"}; !reflect.DeepEqual(got.Meta["env"], want) {
		t.Errorf("env = %v, want %v", got.Meta["env"], want)
	}
	if got.Meta["command"] != "npx" {
		t.Errorf("command = %v, want the shared one", got.Meta["command"])
	}
	if want := []string{"name", "command", "args", "env"}; !reflect.DeepEqual(got.MetaKeys, want) {
		t.Errorf("key order = %v, want %v", got.MetaKeys, want)
	}
}

func TestLoadLayered_LocalLayerNewNameDropsAStrayParentMarker(t *testing.T) {
	t.Parallel()
	base, local := t.TempDir(), t.TempDir()
	testutil.WriteFile(t, filepath.Join(local, "rules", "mine.md"), "---\nname: mine\n---\n::parent\nOnly mine.\n")

	if got := loadExtending(t, base, local).Rules[0].Body; got != "Only mine.\n" {
		t.Errorf("body = %q", got)
	}
}

func TestLoadLayered_LocalSkillKeepsSharedAssetsUnlessItShipsItsOwn(t *testing.T) {
	t.Parallel()
	base, local := t.TempDir(), t.TempDir()
	baseSkill := filepath.Join(base, "skills", "lint", "SKILL.md")
	testutil.WriteFile(t, baseSkill, "---\nname: lint\n---\nLint.\n")
	testutil.WriteFile(t, filepath.Join(base, "skills", "lint", "check.sh"), "echo shared\n")
	testutil.WriteFile(t, filepath.Join(local, "skills", "lint", "SKILL.md"), "---\nname: lint\ndescription: Mine\n---\n")

	localSkill := filepath.Join(local, "skills", "lint", "SKILL.md")
	got := loadExtending(t, base, local).Skills[0]
	if got.Path != localSkill {
		t.Errorf("path = %q, want the local file the author edits", got.Path)
	}
	if got.SkillAssetDir() != filepath.Dir(baseSkill) {
		t.Errorf("asset dir = %q, want the shared folder", got.SkillAssetDir())
	}

	testutil.WriteFile(t, filepath.Join(local, "skills", "lint", "check.sh"), "echo mine\n")
	if got := loadExtending(t, base, local).Skills[0].SkillAssetDir(); got != filepath.Dir(localSkill) {
		t.Errorf("asset dir = %q, want the local folder once it ships assets", got)
	}
}

func TestLoadLayered_NonExtendingLayerStillReplacesTheWholeEntry(t *testing.T) {
	t.Parallel()
	base, over := t.TempDir(), t.TempDir()
	testutil.WriteFile(t, filepath.Join(base, "agents", "reviewer.md"), "---\nname: reviewer\nmodel: sonnet\n---\nShared.\n")
	testutil.WriteFile(t, filepath.Join(over, "agents", "reviewer.md"), "---\nname: reviewer\n---\n")

	src := defaultsForTest().Sources
	b, err := LoadLayered([]Layer{{Name: "pack:x", Root: base, Sources: src}, {Name: "project", Root: over, Sources: src}})
	if err != nil {
		t.Fatal(err)
	}
	if got := b.Agents[0]; got.Meta["model"] != nil || got.Body != "" {
		t.Errorf("project over a pack must replace whole, got model %v body %q", got.Meta["model"], got.Body)
	}
}

// Two local files with one name are an authoring mistake that lint
// reports; sync still extends the shared spec exactly once, with the
// winner, so inherited fields stay and ::parent never leaks.
func TestLoadLayered_LocalDuplicateStillExtendsTheSharedSpec(t *testing.T) {
	t.Parallel()
	base, local := t.TempDir(), t.TempDir()
	testutil.WriteFile(t, filepath.Join(base, "rules", "style.md"), "---\nname: style\ndescription: Shared\n---\nShared.\n")
	testutil.WriteFile(t, filepath.Join(local, "rules", "a.md"), "---\nname: style\n---\nFirst.\n")
	testutil.WriteFile(t, filepath.Join(local, "rules", "b.md"), "---\nname: style\n---\n::parent\nSecond.\n")

	b := loadExtending(t, base, local)
	got := b.Rules[0]
	if got.Body != "Shared.\nSecond.\n" || got.Meta["description"] != "Shared" {
		t.Errorf("got description %v body %q", got.Meta["description"], got.Body)
	}
	if len(b.Shadowed) != 1 || filepath.Base(b.Shadowed[0].Path) != "a.md" {
		t.Errorf("shadowed = %+v, want a.md", b.Shadowed)
	}
}

// Where the local file sits decides its scope, root included, so a local
// override can move a scoped rule to the whole project and back.
func TestLoadLayered_LocalFileLocationDecidesTheScope(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ shared, local, want string }{
		{"rules/backend/style.md", "rules/style.md", ""},
		{"rules/style.md", "rules/backend/style.md", "backend"},
	} {
		base, local := t.TempDir(), t.TempDir()
		testutil.WriteFile(t, filepath.Join(base, tc.shared), "---\nname: style\n---\nShared.\n")
		testutil.WriteFile(t, filepath.Join(local, tc.local), "---\nname: style\n---\n")
		if got := loadExtending(t, base, local).Rules[0].Scope; got != tc.want {
			t.Errorf("shared %s, local %s: scope = %q, want %q", tc.shared, tc.local, got, tc.want)
		}
	}
}

// A shared body may end inside an open ::target fence. Text the local
// spec adds after ::parent must still reach every target.
func TestLoadLayered_ParentClosesAnOpenFenceBeforeLocalText(t *testing.T) {
	t.Parallel()
	base, local := t.TempDir(), t.TempDir()
	testutil.WriteFile(t, filepath.Join(base, "rules", "style.md"), "---\nname: style\n---\nShared.\n::target claude\nClaude only.\n")
	testutil.WriteFile(t, filepath.Join(local, "rules", "style.md"), "---\nname: style\n---\n::parent\nFor everyone.\n")

	got := loadExtending(t, base, local).Rules[0]
	codex := got.BodyFor("codex")
	if !strings.Contains(codex, "For everyone.") || strings.Contains(codex, "Claude only.") {
		t.Errorf("codex body = %q", codex)
	}
	if claude := got.BodyFor("claude"); !strings.Contains(claude, "Claude only.") || !strings.Contains(claude, "For everyone.") {
		t.Errorf("claude body = %q", claude)
	}
}

// Inside x-<target>, null is a delete marker for the target resolver,
// not a merge instruction: it must survive the merge.
func TestLoadLayered_LocalKeepsATargetDeleteMarker(t *testing.T) {
	t.Parallel()
	base, local := t.TempDir(), t.TempDir()
	testutil.WriteFile(t, filepath.Join(base, "agents", "reviewer.md"), "---\nname: reviewer\nmodel: sonnet\nx-codex:\n  effort: high\n---\nBody.\n")
	testutil.WriteFile(t, filepath.Join(local, "agents", "reviewer.md"), "---\nname: reviewer\nx-codex:\n  model: null\n---\n")

	got := loadExtending(t, base, local).Agents[0]
	x, _ := got.Meta["x-codex"].(map[string]any)
	if v, ok := x["model"]; !ok || v != nil {
		t.Errorf("x-codex = %v, want model: null kept beside effort", x)
	}
	if x["effort"] != "high" {
		t.Errorf("x-codex = %v, want the shared effort kept", x)
	}
}

// Only direct children of x-<target> are resolver markers; deeper nulls
// delete like anywhere else.
func TestLoadLayered_NestedNullUnderATargetMapStillDeletes(t *testing.T) {
	t.Parallel()
	base, local := t.TempDir(), t.TempDir()
	testutil.WriteFile(t, filepath.Join(base, "skills", "lint", "SKILL.md"), "---\nname: lint\nx-codex:\n  interface:\n    icon: star\n    color: blue\n---\nBody.\n")
	testutil.WriteFile(t, filepath.Join(local, "skills", "lint", "SKILL.md"), "---\nname: lint\nx-codex:\n  interface:\n    icon: null\n---\n")

	x, _ := loadExtending(t, base, local).Skills[0].Meta["x-codex"].(map[string]any)
	iface, _ := x["interface"].(map[string]any)
	if _, ok := iface["icon"]; ok || iface["color"] != "blue" {
		t.Errorf("interface = %v, want icon removed and color kept", iface)
	}
}

// A local skill folder that cannot be read must fail the load, not fall
// back to the shared assets.
func TestLoadLayered_UnreadableLocalSkillFolderFails(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("chmod 0o000 does not deny directory reads on windows")
	}
	if os.Geteuid() == 0 {
		t.Skip("root reads any directory")
	}
	base, local := t.TempDir(), t.TempDir()
	testutil.WriteFile(t, filepath.Join(base, "skills", "lint", "SKILL.md"), "---\nname: lint\n---\nShared.\n")
	testutil.WriteFile(t, filepath.Join(base, "skills", "lint", "check.sh"), "echo shared\n")
	testutil.WriteFile(t, filepath.Join(local, "skills", "lint", "SKILL.md"), "---\nname: lint\n---\n")
	locked := filepath.Join(local, "skills", "lint", "scripts")
	testutil.WriteFile(t, filepath.Join(locked, "check.sh"), "echo mine\n")
	if err := os.Chmod(locked, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(locked, 0o755) })

	src := defaultsForTest().Sources
	_, err := LoadLayered([]Layer{
		{Name: "project", Root: base, Sources: src},
		{Name: "local", Root: local, Sources: src, Extends: true},
	})
	if err == nil || !strings.Contains(err.Error(), "scripts") {
		t.Fatalf("err = %v, want a failure naming the unreadable folder", err)
	}
}

func TestLoadLayered_LocalLayerRecordsTheSharedSpecAndItsOwnKeys(t *testing.T) {
	t.Parallel()
	base, local := t.TempDir(), t.TempDir()
	shared := filepath.Join(base, "settings", "defaults.yaml")
	testutil.WriteFile(t, shared, "name: defaults\ndescription: Shared\nmodel: sonnet\neffort: high\n")
	testutil.WriteFile(t, filepath.Join(local, "settings", "defaults.yaml"), "name: defaults\nmodel: opus\n")

	got := loadExtending(t, base, local).Settings[0]
	if got.Base == nil || got.Base.Path != shared || got.Base.Meta["model"] != "sonnet" {
		t.Fatalf("base = %+v, want the shared spec", got.Base)
	}
	if want := map[string]any{"name": "defaults", "model": "opus"}; !reflect.DeepEqual(got.LocalMeta, want) {
		t.Errorf("local keys = %v, want %v", got.LocalMeta, want)
	}
	if got.Meta["effort"] != "high" || got.Meta["model"] != "opus" {
		t.Errorf("merged meta = %v", got.Meta)
	}
}

func TestLoadLayered_LocalPerToolMapKeepsTheSharedSettingsValueAsDefault(t *testing.T) {
	t.Parallel()
	base, local := t.TempDir(), t.TempDir()
	testutil.WriteFile(t, filepath.Join(base, "settings", "defaults.yaml"), "name: defaults\nmodel: sonnet\neffort: high\n")
	testutil.WriteFile(t, filepath.Join(local, "settings", "defaults.yaml"), "name: defaults\nmodel:\n  codex: gpt-5.5\neffort:\n  default: low\n  codex: medium\n")

	got := loadExtending(t, base, local).Settings[0]
	if want := map[string]any{"default": "sonnet", "codex": "gpt-5.5"}; !reflect.DeepEqual(got.Meta["model"], want) {
		t.Errorf("model = %v, want %v", got.Meta["model"], want)
	}
	if want := map[string]any{"default": "low", "codex": "medium"}; !reflect.DeepEqual(got.Meta["effort"], want) {
		t.Errorf("effort = %v, want the personal default to win", got.Meta["effort"])
	}
	if got.Base.Meta["model"] != "sonnet" {
		t.Errorf("base model = %v, want the shared value as written", got.Base.Meta["model"])
	}
}

func TestLoadLayered_LocalMapStillReplacesASharedAgentModel(t *testing.T) {
	t.Parallel()
	base, local := t.TempDir(), t.TempDir()
	testutil.WriteFile(t, filepath.Join(base, "agents", "reviewer.md"), "---\nname: reviewer\nmodel: sonnet\n---\nReview.\n")
	testutil.WriteFile(t, filepath.Join(local, "agents", "reviewer.md"), "---\nname: reviewer\nmodel:\n  codex: gpt-5.5\n---\n")

	got := loadExtending(t, base, local).Agents[0]
	if want := map[string]any{"codex": "gpt-5.5"}; !reflect.DeepEqual(got.Meta["model"], want) {
		t.Errorf("model = %v, want %v", got.Meta["model"], want)
	}
}
