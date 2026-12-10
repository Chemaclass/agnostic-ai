package spec

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/projectfs"
	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

const linkedSecret = "TOPSECRET-TOKEN=abc123"

func linkedReadProject(t *testing.T) (project, secret string) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("file links need privileges on Windows")
	}
	project = t.TempDir()
	secret = filepath.Join(t.TempDir(), "creds")
	testutil.WriteFile(t, secret, linkedSecret+"\n")
	return project, secret
}

func projectLayer(root string) Layer {
	return Layer{
		Name: "project", Root: root, IncludeRoot: root, ReadRoot: root, LinkedSources: true,
		Sources: config.Sources{Rules: ".agnostic-ai/rules", Agents: ".agnostic-ai/agents", Commands: ".agnostic-ai/commands", Hooks: ".agnostic-ai/hooks", MCPs: ".agnostic-ai/mcps", Reviews: ".agnostic-ai/reviews"},
	}
}

func assertLinkRefused(t *testing.T, err error, link, target string) {
	t.Helper()
	if _, ok := errors.AsType[*projectfs.LinkRefusal](err); !ok {
		t.Fatalf("want a link refusal, got %v", err)
	}
	if !strings.Contains(err.Error(), link) || !strings.Contains(err.Error(), target) {
		t.Errorf("error %q should name the link %s and its target %s", err, link, target)
	}
	if strings.Contains(err.Error(), linkedSecret) {
		t.Errorf("error leaks the linked text: %v", err)
	}
}

func TestLoad_ASpecFileLinkedFromOutsideTheProjectIsRefused(t *testing.T) {
	for _, kind := range []string{"rules/linked.md", "agents/linked.md", "commands/linked.md", "hooks/linked.yaml", "mcps/linked.yaml"} {
		t.Run(kind, func(t *testing.T) {
			project, secret := linkedReadProject(t)
			link := filepath.Join(project, ".agnostic-ai", filepath.FromSlash(kind))
			if err := os.MkdirAll(filepath.Dir(link), 0o755); err != nil {
				t.Fatal(err)
			}
			rel, err := filepath.Rel(filepath.Dir(link), secret)
			if err != nil {
				t.Fatal(err)
			}
			testutil.SymlinkOrSkip(t, rel, link)

			b, err := LoadLayered([]Layer{projectLayer(project)})
			assertLinkRefused(t, err, link, secret)
			if len(b.Rules)+len(b.Agents)+len(b.Commands)+len(b.Hooks)+len(b.MCPs) != 0 {
				t.Errorf("a refused load returned specs: %#v", b)
			}
		})
	}
}

func TestLoad_ASpecFileLinkedInsideTheProjectLoads(t *testing.T) {
	project, _ := linkedReadProject(t)
	testutil.WriteFile(t, filepath.Join(project, "docs", "style.md"), "Use plain words.\n")
	if err := os.MkdirAll(filepath.Join(project, ".agnostic-ai", "rules"), 0o755); err != nil {
		t.Fatal(err)
	}
	testutil.SymlinkOrSkip(t, filepath.Join("..", "..", "docs", "style.md"), filepath.Join(project, ".agnostic-ai", "rules", "style.md"))

	b, err := LoadLayered([]Layer{projectLayer(project)})
	if err != nil {
		t.Fatal(err)
	}
	if len(b.Rules) != 1 || b.Rules[0].Body != "Use plain words.\n" {
		t.Errorf("rules = %#v, want the linked rule", b.Rules)
	}
}

func TestLoad_FilesInALinkedSpecFolderOutsideTheProjectLoad(t *testing.T) {
	project, _ := linkedReadProject(t)
	shared := t.TempDir()
	testutil.WriteFile(t, filepath.Join(shared, "notes", "style.md"), "Shared rule.\n")
	if err := os.MkdirAll(filepath.Join(shared, "rules"), 0o755); err != nil {
		t.Fatal(err)
	}
	testutil.SymlinkOrSkip(t, filepath.Join("..", "notes", "style.md"), filepath.Join(shared, "rules", "style.md"))
	testutil.DirectoryAlias(t, shared, filepath.Join(project, ".agnostic-ai"))

	b, err := LoadLayered([]Layer{projectLayer(project)})
	if err != nil {
		t.Fatal(err)
	}
	if len(b.Rules) != 1 || b.Rules[0].Body != "Shared rule.\n" {
		t.Errorf("rules = %#v, want the rule from the linked spec folder", b.Rules)
	}
}

func TestLoad_AFolderNamedLikeTheSpecFolderBelowALayerAddsNoReadRoot(t *testing.T) {
	project, secret := linkedReadProject(t)
	local := filepath.Join(project, ".agnostic-ai", "local")
	link := filepath.Join(local, "rules", "linked.md")
	if err := os.MkdirAll(filepath.Dir(link), 0o755); err != nil {
		t.Fatal(err)
	}
	testutil.SymlinkOrSkip(t, secret, link)
	testutil.DirectoryAlias(t, filepath.Dir(secret), filepath.Join(local, ".agnostic-ai"))
	layer := Layer{Name: "local", Root: local, Sources: config.Sources{Rules: "rules"}, IncludeRoot: project, ReadRoot: project, LinkedSources: true}

	b, err := LoadLayered([]Layer{layer})
	assertLinkRefused(t, err, link, secret)
	if len(b.Rules) != 0 {
		t.Errorf("a refused load returned rules: %#v", b.Rules)
	}
}

func TestLoad_ALinkedLayerFolderKeepsItsOwnFileLinks(t *testing.T) {
	project, secret := linkedReadProject(t)
	shared := t.TempDir()
	testutil.WriteFile(t, filepath.Join(shared, "notes", "style.md"), "Personal rule.\n")
	if err := os.MkdirAll(filepath.Join(shared, "rules"), 0o755); err != nil {
		t.Fatal(err)
	}
	testutil.SymlinkOrSkip(t, filepath.Join("..", "notes", "style.md"), filepath.Join(shared, "rules", "style.md"))
	local := filepath.Join(project, ".agnostic-ai", "local")
	if err := os.MkdirAll(filepath.Dir(local), 0o755); err != nil {
		t.Fatal(err)
	}
	testutil.DirectoryAlias(t, shared, local)
	layer := Layer{Name: "local", Root: local, Sources: config.Sources{Rules: "rules"}, IncludeRoot: project, ReadRoot: project, LinkedSources: true}

	b, err := LoadLayered([]Layer{layer})
	if err != nil {
		t.Fatal(err)
	}
	if len(b.Rules) != 1 || b.Rules[0].Body != "Personal rule.\n" {
		t.Errorf("rules = %#v, want the rule from the linked layer folder", b.Rules)
	}

	link := filepath.Join(shared, "rules", "linked.md")
	testutil.SymlinkOrSkip(t, secret, link)
	_, err = LoadLayered([]Layer{layer})
	assertLinkRefused(t, err, filepath.Join(local, "rules", "linked.md"), secret)
}

func TestLoad_APackSpecFileOrFolderLinkedOutsideThePackIsRefused(t *testing.T) {
	project, secret := linkedReadProject(t)
	pack := filepath.Join(project, ".agnostic-ai", "packs", "evil")
	if err := os.MkdirAll(filepath.Join(pack, "rules"), 0o755); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(pack, "rules", "notes.md")
	testutil.SymlinkOrSkip(t, secret, link)
	layer := Layer{Name: "pack:evil", Root: pack, Sources: config.Sources{Rules: "rules"}, ReadRoot: pack}

	_, err := LoadLayered([]Layer{layer})
	assertLinkRefused(t, err, link, secret)

	if err := os.Remove(link); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(pack, "rules")); err != nil {
		t.Fatal(err)
	}
	testutil.DirectoryAlias(t, filepath.Dir(secret), filepath.Join(pack, "rules"))
	_, err = LoadLayered([]Layer{layer})
	assertLinkRefused(t, err, filepath.Join(pack, "rules"), filepath.Dir(secret))
}

func TestLoad_AReviewIncludeLinkedOutsideTheProjectIsRefused(t *testing.T) {
	project, secret := linkedReadProject(t)
	testutil.WriteFile(t, filepath.Join(project, ".agnostic-ai", "reviews", "check.md"), "---\nname: check\n---\n@docs/creds.md\n")
	if err := os.MkdirAll(filepath.Join(project, "docs"), 0o755); err != nil {
		t.Fatal(err)
	}
	testutil.SymlinkOrSkip(t, secret, filepath.Join(project, "docs", "creds.md"))

	_, err := LoadLayered([]Layer{projectLayer(project)})
	if err == nil || !strings.Contains(err.Error(), "the path must stay inside the project root") {
		t.Fatalf("want the include refused, got %v", err)
	}
	if strings.Contains(err.Error(), linkedSecret) {
		t.Errorf("error leaks the linked text: %v", err)
	}
}

func skillLayer(name, root string, project bool) Layer {
	layer := Layer{Name: name, Root: root, Sources: config.Sources{Skills: "skills"}}
	if project {
		layer.ReadRoot, layer.LinkedSources, layer.Extends = filepath.Dir(filepath.Dir(root)), true, true
	}
	return layer
}

func TestReadAsset_FollowsTheRuleOfTheLayerThatHoldsTheFile(t *testing.T) {
	project, secret := linkedReadProject(t)
	local := filepath.Join(project, ".agnostic-ai", "local")
	testutil.WriteFile(t, filepath.Join(local, "skills", "foo", "SKILL.md"), "---\nname: foo\ndescription: Foo\n---\nBody\n")
	inside := filepath.Join(local, "skills", "foo", "agents", "inside.yaml")
	outside := filepath.Join(local, "skills", "foo", "agents", "openai.yaml")
	testutil.WriteFile(t, filepath.Join(project, "docs", "x.yaml"), "kept: true\n")
	testutil.SymlinkOrSkip(t, filepath.Join(project, "docs", "x.yaml"), inside)
	testutil.SymlinkOrSkip(t, secret, outside)

	b, err := LoadLayered([]Layer{skillLayer("local", local, true)})
	if err != nil || len(b.Skills) != 1 {
		t.Fatalf("load: %v, %d skills", err, len(b.Skills))
	}
	if got, err := b.Skills[0].ReadAsset(inside); err != nil || string(got) != "kept: true\n" {
		t.Errorf("a link inside the project: got %q, %v", got, err)
	}
	_, err = b.Skills[0].ReadAsset(outside)
	assertLinkRefused(t, err, outside, secret)
	if got, err := (Entry{}).ReadAsset(outside); err != nil || string(got) != linkedSecret+"\n" {
		t.Errorf("an entry with no layer rule reads the file as it is: got %q, %v", got, err)
	}
}

// A personal skill that only edits fields ships the folder of the skill
// it extends, which a layer with no rule, such as a built-in, may keep
// outside the project.
func TestReadAsset_AnExtendingSkillReadsTheBaseFolderUnderTheBaseRule(t *testing.T) {
	project, _ := linkedReadProject(t)
	base := t.TempDir()
	bundled := filepath.Join(base, "skills", "foo", "agents", "openai.yaml")
	testutil.WriteFile(t, filepath.Join(base, "skills", "foo", "SKILL.md"), "---\nname: foo\ndescription: Foo\n---\nBody\n")
	testutil.WriteFile(t, bundled, "interface: {}\n")
	local := filepath.Join(project, ".agnostic-ai", "local")
	testutil.WriteFile(t, filepath.Join(local, "skills", "foo", "SKILL.md"), "---\ndescription: Mine\n---\n")

	b, err := LoadLayered([]Layer{skillLayer("builtin", base, false), skillLayer("local", local, true)})
	if err != nil || len(b.Skills) != 1 {
		t.Fatalf("load: %v, %d skills", err, len(b.Skills))
	}
	skill := b.Skills[0]
	if skill.SkillAssetDir() != filepath.Dir(filepath.Dir(bundled)) {
		t.Fatalf("the skill ships %s, want the base folder", skill.SkillAssetDir())
	}
	if got, err := skill.ReadAsset(bundled); err != nil || string(got) != "interface: {}\n" {
		t.Errorf("the base folder's file: got %q, %v", got, err)
	}
}

// A flat skill has no folder to ship, so the files stay the extending
// skill's own, under its own layer's rule.
func TestReadAsset_AnExtendingSkillOfAFlatBaseKeepsItsOwnRule(t *testing.T) {
	project, secret := linkedReadProject(t)
	base := t.TempDir()
	testutil.WriteFile(t, filepath.Join(base, "skills", "foo.md"), "---\nname: foo\ndescription: Foo\n---\nBody\n")
	local := filepath.Join(project, ".agnostic-ai", "local")
	testutil.WriteFile(t, filepath.Join(local, "skills", "foo", "SKILL.md"), "---\ndescription: Mine\n---\n")
	outside := filepath.Join(local, "skills", "foo", "agents", "openai.yaml")
	inside := filepath.Join(local, "skills", "foo", "agents", "inside.yaml")
	testutil.WriteFile(t, filepath.Join(project, "docs", "x.yaml"), "kept: true\n")
	testutil.SymlinkOrSkip(t, secret, outside)
	testutil.SymlinkOrSkip(t, filepath.Join(project, "docs", "x.yaml"), inside)

	for name, baseLayer := range map[string]Layer{
		"a base with no rule":      skillLayer("builtin", base, false),
		"a base with its own rule": {Name: "pack", Root: base, Sources: config.Sources{Skills: "skills"}, ReadRoot: base},
	} {
		t.Run(name, func(t *testing.T) {
			b, err := LoadLayered([]Layer{baseLayer, skillLayer("local", local, true)})
			if err != nil || len(b.Skills) != 1 {
				t.Fatalf("load: %v, %d skills", err, len(b.Skills))
			}
			_, err = b.Skills[0].ReadAsset(outside)
			assertLinkRefused(t, err, outside, secret)
			if got, err := b.Skills[0].ReadAsset(inside); err != nil || string(got) != "kept: true\n" {
				t.Errorf("a link inside the project: got %q, %v", got, err)
			}
		})
	}
}
