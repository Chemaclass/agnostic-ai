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
	"github.com/chemaclass/agnostic-ai/internal/projectfs"
	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

func TestProjectProtected_ReadsEverySettingsFolder(t *testing.T) {
	root := t.TempDir()
	moved := filepath.Join(t.TempDir(), "settings")
	writeFile(t, filepath.Join(root, "agnostic.config.yaml"), "version: 1\nsources:\n  settings: "+filepath.ToSlash(moved)+"\n")
	writeFile(t, filepath.Join(moved, "a.yaml"), "protected:\n  paths: [generated]\n  decision: deny\n")
	writeFile(t, filepath.Join(root, ".agnostic-ai", "local", "settings", "b.yaml"), "protected:\n  paths: [vendor]\n")
	testutil.AllowInUserConfig(t, moved)
	pack := filepath.Join(root, ".agnostic-ai", "packs", "pk")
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
			root := t.TempDir()
			pack := filepath.Join(root, ".agnostic-ai", "packs", "pk")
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
			if _, ok := errors.AsType[*projectfs.LinkRefusal](err); !ok || !strings.Contains(err.Error(), outside) {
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
