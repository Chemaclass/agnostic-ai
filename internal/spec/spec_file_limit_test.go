package spec

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/projectfs"
	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

// specFileKinds lists one spec file of each kind the loader parses, by
// path under the spec folder and whether it is markdown or YAML.
var specFileKinds = []struct {
	name, rel string
	markdown  bool
}{
	{"agent", "agents/x.md", true},
	{"skill", "skills/x/SKILL.md", true},
	{"flat skill", "skills/y.md", true},
	{"rule", "rules/x.md", true},
	{"command", "commands/x.md", true},
	{"review", "reviews/x.md", true},
	{"ignore", "ignore/x.md", true},
	{"hook", "hooks/x.yaml", false},
	{"mcp", "mcps/x.yaml", false},
	{"setting", "settings/x.yaml", false},
	{"environment", "environments/x.yaml", false},
}

func allSourcesLayer(root string) Layer {
	return Layer{
		Name: "project", Root: root, IncludeRoot: root, ReadRoot: root, LinkedSources: true,
		Sources: config.Sources{
			Agents: ".agnostic-ai/agents", Skills: ".agnostic-ai/skills", Rules: ".agnostic-ai/rules",
			Hooks: ".agnostic-ai/hooks", MCPs: ".agnostic-ai/mcps", Commands: ".agnostic-ai/commands",
			Settings: ".agnostic-ai/settings", Reviews: ".agnostic-ai/reviews",
			Environments: ".agnostic-ai/environments", Ignore: ".agnostic-ai/ignore",
		},
	}
}

// specFileOfSize is a valid spec file of exactly size bytes.
func specFileOfSize(markdown bool, size int) string {
	head, pad := "---\nname: x\ndescription: d\n---\n", "a"
	if !markdown {
		head, pad = "name: x\n# ", "a"
	}
	return head + strings.Repeat(pad, size-len(head))
}

func writeSpecFile(t *testing.T, root, rel, content string) string {
	t.Helper()
	path := filepath.Join(root, ".agnostic-ai", filepath.FromSlash(rel))
	testutil.WriteFile(t, path, content)
	return path
}

func TestLoad_ASpecFileAtTheCapLoadsAndOneByteOverIsRefused(t *testing.T) {
	for _, kind := range specFileKinds {
		t.Run(kind.name, func(t *testing.T) {
			root := t.TempDir()
			writeSpecFile(t, root, kind.rel, specFileOfSize(kind.markdown, MaxFileBytes))
			if _, err := LoadLayered([]Layer{allSourcesLayer(root)}); err != nil {
				t.Fatalf("a file of exactly the cap must load: %v", err)
			}

			root = t.TempDir()
			path := writeSpecFile(t, root, kind.rel, specFileOfSize(kind.markdown, MaxFileBytes+1))
			_, err := LoadLayered([]Layer{allSourcesLayer(root)})
			if err == nil {
				t.Fatal("a file one byte over the cap must be refused")
			}
			for _, want := range []string{path, "8388609", "8388608"} {
				if !strings.Contains(err.Error(), want) {
					t.Errorf("error %q should name %q", err, want)
				}
			}
		})
	}
}

func TestLoad_ASparseFileFarOverTheCapIsRefusedWithoutReadingIt(t *testing.T) {
	root := t.TempDir()
	path := writeSpecFile(t, root, "skills/f/SKILL.md", "---\nname: f\ndescription: d\n---\n")
	f, err := os.OpenFile(path, os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.Truncate(300 << 20); err != nil {
		t.Skipf("no sparse files here: %v", err)
	}
	_ = f.Close()
	_, err = LoadLayered([]Layer{allSourcesLayer(root)})
	if err == nil || !strings.Contains(err.Error(), "314572800") || !strings.Contains(err.Error(), path) {
		t.Fatalf("want a refusal naming the file and its size, got %v", err)
	}
}

func TestLoad_AnIncludedFileOverTheCapIsRefused(t *testing.T) {
	root := t.TempDir()
	writeSpecFile(t, root, "reviews/r.md", "---\nname: r\ndescription: d\n---\n@big.md\n")
	testutil.WriteFile(t, filepath.Join(root, "big.md"), strings.Repeat("a", MaxFileBytes+1))
	_, err := LoadLayered([]Layer{allSourcesLayer(root)})
	if err == nil || !strings.Contains(err.Error(), "big.md") || !strings.Contains(err.Error(), "8388608") {
		t.Fatalf("want a refusal naming the include and the cap, got %v", err)
	}
}

func TestLoad_SpecsOfNormalSizeLoadAsBefore(t *testing.T) {
	root := t.TempDir()
	for _, kind := range specFileKinds {
		writeSpecFile(t, root, kind.rel, specFileOfSize(kind.markdown, 400))
	}
	b, err := LoadLayered([]Layer{allSourcesLayer(root)})
	if err != nil {
		t.Fatal(err)
	}
	if len(b.Rules) != 1 || len(b.Hooks) != 1 || len(b.MCPs) != 1 {
		t.Fatalf("want every spec loaded, got %d rules, %d hooks, %d mcps", len(b.Rules), len(b.Hooks), len(b.MCPs))
	}
}

func TestLoad_ALinkedSpecFileOverTheCapIsRefused(t *testing.T) {
	root := t.TempDir()
	big := filepath.Join(root, "big.md")
	testutil.WriteFile(t, big, specFileOfSize(true, MaxFileBytes+1))
	link := filepath.Join(root, ".agnostic-ai", "rules", "l.md")
	if err := os.MkdirAll(filepath.Dir(link), 0o755); err != nil {
		t.Fatal(err)
	}
	testutil.SymlinkOrSkip(t, big, link)
	_, err := LoadLayered([]Layer{allSourcesLayer(root)})
	if err == nil || !strings.Contains(err.Error(), "8388608") {
		t.Fatalf("want a size refusal, got %v", err)
	}
	if _, ok := errors.AsType[*projectfs.LinkRefusal](err); ok {
		t.Fatalf("a link inside the project is valid; the size is the refusal: %v", err)
	}
}
