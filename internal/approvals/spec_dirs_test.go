package approvals_test

import (
	"path/filepath"
	"slices"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/approvals"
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
	writeFile(t, filepath.Join(root, ".agnostic-ai", "settings", "stale.yaml"), "protected: [\n")

	got, err := approvals.ProjectProtected(root)
	if err != nil {
		t.Fatal(err)
	}
	var paths []string
	for _, group := range got {
		paths = append(paths, group.Paths...)
	}
	if !slices.Equal(paths, []string{"generated", "vendor"}) {
		t.Errorf("protected paths = %v, want generated and vendor", paths)
	}
}

func TestProjectProtected_BrokenSourceIsAnError(t *testing.T) {
	root := t.TempDir()
	writeFile(t, filepath.Join(root, "agnostic-ai.yaml"), "version: 1\n")
	writeFile(t, filepath.Join(root, "agnostic-ai.local.yaml"), "sources:\n  settings: [a]\n")
	if _, err := approvals.ProjectProtected(root); err == nil {
		t.Error("want an error, so the gate asks")
	}
}
