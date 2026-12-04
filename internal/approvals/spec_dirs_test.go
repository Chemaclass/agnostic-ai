package approvals_test

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/approvals"
	"github.com/chemaclass/agnostic-ai/internal/config"
)

func TestSpecSources_ReadsMovedFolders(t *testing.T) {
	root := t.TempDir()
	settings := filepath.Join(t.TempDir(), "settings")
	writeFile(t, filepath.Join(root, "agnostic-ai.yaml"), "version: 1\nsources:\n  hooks: config/hooks\n  agents: specs/agents\n  skills: config/skills\n")
	writeFile(t, filepath.Join(root, "agnostic-ai.local.yaml"), "sources:\n  settings: "+filepath.ToSlash(settings)+"\n")
	writeFile(t, filepath.Join(root, "agnostic.config.yaml"), "version: 1\nsources:\n  mcps: old/mcps\n")

	got, err := approvals.SpecSources(root)
	if err != nil {
		t.Fatal(err)
	}
	for _, dir := range []string{filepath.Join(root, "config/hooks"), filepath.Join(root, "specs/agents"), filepath.Join(root, "old/mcps"), settings} {
		if !slices.Contains(got, dir) {
			t.Errorf("spec folders %v miss %s", got, dir)
		}
	}
	if slices.Contains(got, filepath.Join(root, "config/skills")) {
		t.Errorf("spec folders %v hold the skills folder", got)
	}
	for _, sub := range []string{".agnostic-ai/agents", ".agnostic-ai/local/hooks", ".agnostic-ai/mcps"} {
		if !slices.Contains(got, filepath.Join(root, sub)) {
			t.Errorf("spec folders %v miss the default %s", got, sub)
		}
	}
}

func TestSpecSources_NestedProjectDefaults(t *testing.T) {
	root := t.TempDir()
	writeFile(t, filepath.Join(root, "agnostic-ai.yaml"), "version: 1\n")
	got, err := approvals.SpecSources(root)
	if err != nil || !slices.Contains(got, filepath.Join(root, ".agnostic-ai", "hooks")) {
		t.Errorf("spec folders = %v, %v; want the default hooks folder", got, err)
	}
}

func TestSpecSources_BrokenConfigIsAnError(t *testing.T) {
	for name, body := range map[string]string{
		"not yaml":       "sources: [",
		"source a list":  "sources:\n  hooks: [a, b]\n",
		"sources a list": "sources: [a]\n",
		"source is root": "sources:\n  hooks: .\n",
		"source above":   "sources:\n  agents: ../x/..\n",
	} {
		t.Run(name, func(t *testing.T) {
			root := t.TempDir()
			writeFile(t, filepath.Join(root, "agnostic-ai.yaml"), body)
			if _, err := approvals.SpecSources(root); err == nil {
				t.Error("want an error, so the gate asks")
			}
		})
	}
	if got, err := approvals.SpecSources(t.TempDir()); err != nil || len(got) != 0 {
		t.Errorf("no config = %v, %v; want nothing", got, err)
	}
}

func TestProjectProtected_ReadsEverySettingsFolder(t *testing.T) {
	root := t.TempDir()
	moved := filepath.Join(t.TempDir(), "settings")
	writeFile(t, filepath.Join(root, "agnostic.config.yaml"), "version: 1\nsources:\n  settings: "+filepath.ToSlash(moved)+"\n")
	writeFile(t, filepath.Join(moved, "a.yaml"), "protected:\n  paths: [generated]\n  decision: deny\n")
	writeFile(t, filepath.Join(root, ".agnostic-ai", "local", "settings", "b.yaml"), "protected:\n  paths: [vendor]\n")
	pack := filepath.Join(t.TempDir(), "pk")
	writeFile(t, filepath.Join(pack, "settings", "c.yaml"), "protected:\n  paths: [dist]\n")
	writeFile(t, filepath.Join(root, ".agnostic-ai", "settings", "stale.yaml"), "protected: [\n")

	got, err := approvals.ProjectProtected(root, []string{pack})
	if err != nil {
		t.Fatal(err)
	}
	var paths []string
	for _, group := range got {
		paths = append(paths, group.Paths...)
	}
	if !slices.Equal(paths, []string{"dist", "generated", "vendor"}) {
		t.Errorf("protected paths = %v, want dist, generated and vendor", paths)
	}
}

func TestProjectProtected_BrokenSourceIsAnError(t *testing.T) {
	root := t.TempDir()
	writeFile(t, filepath.Join(root, "agnostic-ai.yaml"), "version: 1\n")
	for _, local := range []string{"sources:\n  settings: [a]\n", "sources: [a]\n", "sources: ["} {
		writeFile(t, filepath.Join(root, "agnostic-ai.local.yaml"), local)
		if _, err := approvals.ProjectProtected(root, nil); err == nil {
			t.Errorf("local config %q: want an error, so the gate asks", local)
		}
	}
}

// The gate reads the settings specs under the rule sync loads them by,
// so a spec sync refuses is an error here too, and the gate asks.
func TestProjectProtected_RefusesASettingsSpecLinkedOutOfItsLayer(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("file links need privileges on Windows, and Git may check one out as a plain file")
	}
	outside := filepath.Join(t.TempDir(), "protect.yaml")
	writeFile(t, outside, "protected:\n  paths: [secret]\n")
	for name, link := range map[string]string{
		"project":  filepath.Join(".agnostic-ai", "settings", "linked.yaml"),
		"personal": filepath.Join(".agnostic-ai", "local", "settings", "linked.yaml"),
		"pack":     filepath.Join("settings", "linked.yaml"),
	} {
		t.Run(name, func(t *testing.T) {
			root, pack := t.TempDir(), filepath.Join(t.TempDir(), "pk")
			writeFile(t, filepath.Join(root, "agnostic-ai.yaml"), "version: 1\n")
			writeFile(t, filepath.Join(pack, "settings", "c.yaml"), "protected:\n  paths: [dist]\n")
			in := root
			if name == "pack" {
				in = pack
			}
			if err := os.MkdirAll(filepath.Dir(filepath.Join(in, link)), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(outside, filepath.Join(in, link)); err != nil {
				t.Skipf("symlinks unavailable: %v", err)
			}

			_, err := approvals.ProjectProtected(root, []string{pack})
			if _, ok := errors.AsType[*config.LinkRefusal](err); !ok || !strings.Contains(err.Error(), outside) {
				t.Errorf("want a link refusal that names %s, got %v", outside, err)
			}
		})
	}
}

func TestProjectProtected_KeepsASettingsSpecLinkedInsideTheProject(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("file links need privileges on Windows, and Git may check one out as a plain file")
	}
	root := t.TempDir()
	writeFile(t, filepath.Join(root, "agnostic-ai.yaml"), "version: 1\n")
	writeFile(t, filepath.Join(root, "docs", "protect.yaml"), "protected:\n  paths: [vendor]\n")
	link := filepath.Join(root, ".agnostic-ai", "settings", "linked.yaml")
	if err := os.MkdirAll(filepath.Dir(link), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join("..", "..", "docs", "protect.yaml"), link); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}

	got, err := approvals.ProjectProtected(root, nil)
	if err != nil || len(got) != 1 || !slices.Equal(got[0].Paths, []string{"vendor"}) {
		t.Errorf("a settings spec linked inside the project: got %v, %v", got, err)
	}
}
