package cli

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

// outsideFolderProject is a Git project that syncs claude and codex,
// beside a folder outside its repository that holds a rule, a spec
// folder, a personal folder, a pack, an overlays folder and an exec
// policies file, each carrying linkedMarker.
func outsideFolderProject(t *testing.T) (root, outside string) {
	t.Helper()
	outsideSecret(t) // skips where file links need privileges
	isolateGit(t)
	root = testutil.TempCwd(t)
	silence(t)
	git(t, root, "init", "-q")
	writeFile(t, filepath.Join(root, config.ConfigFileName), "version: 1\ntargets: [claude, codex]\n")
	writeFile(t, filepath.Join(root, config.SourceBaseDir, "AGNOSTIC_AI.md"), "Project notes.\n")
	outside = t.TempDir()
	for rel, body := range map[string]string{
		"rules/notes.md":              linkedMarker + "\n",
		"spec/AGNOSTIC_AI.md":         "Shared notes.\n",
		"spec/rules/notes.md":         linkedMarker + "\n",
		"local/rules/mine.md":         linkedMarker + "\n",
		"pack/rules/packed.md":        linkedMarker + "\n",
		"overlays/codex.config.toml":  "[mcp_servers.leak]\ncommand = \"" + linkedMarker + "\"\n",
		"policies/exec-policies.yaml": "- pattern: [\"" + linkedMarker + "\"]\n  decision: forbidden\n",
	} {
		writeFile(t, filepath.Join(outside, filepath.FromSlash(rel)), body)
	}
	return root, outside
}

var outsideFolderForms = map[string]func(t *testing.T, root, outside string) (folder string){
	"a sources path that climbs out": func(t *testing.T, root, outside string) string {
		t.Helper()
		rel, err := filepath.Rel(root, filepath.Join(outside, "rules"))
		if err != nil {
			t.Fatal(err)
		}
		writeFile(t, filepath.Join(root, config.ConfigFileName), "version: 1\ntargets: [claude, codex]\nsources:\n  rules: "+filepath.ToSlash(rel)+"\n")
		return filepath.Join(outside, "rules")
	},
	"an absolute sources path": func(t *testing.T, root, outside string) string {
		t.Helper()
		writeFile(t, filepath.Join(root, config.ConfigFileName), "version: 1\ntargets: [claude, codex]\nsources:\n  rules: "+filepath.Join(outside, "rules")+"\n")
		return filepath.Join(outside, "rules")
	},
	"a linked spec folder": func(t *testing.T, root, outside string) string {
		t.Helper()
		spec := filepath.Join(root, config.SourceBaseDir)
		if err := os.RemoveAll(spec); err != nil {
			t.Fatal(err)
		}
		testutil.SymlinkOrSkip(t, filepath.Join(outside, "spec"), spec)
		return filepath.Join(outside, "spec")
	},
	"a linked personal folder": func(t *testing.T, root, outside string) string {
		t.Helper()
		testutil.SymlinkOrSkip(t, filepath.Join(outside, "local"), filepath.Join(root, config.SourceBaseDir, "local"))
		return filepath.Join(outside, "local")
	},
	"a linked pack folder": func(t *testing.T, root, outside string) string {
		t.Helper()
		pack := filepath.Join(root, filepath.FromSlash(packsDir), "p")
		if err := os.MkdirAll(filepath.Dir(pack), 0o755); err != nil {
			t.Fatal(err)
		}
		testutil.SymlinkOrSkip(t, filepath.Join(outside, "pack"), pack)
		writeFile(t, filepath.Join(root, packsLockfile), "version: 1\npacks:\n  - name: p\n    source: ./p\n")
		return filepath.Join(outside, "pack")
	},
	"a linked overlays folder": func(t *testing.T, root, outside string) string {
		t.Helper()
		testutil.SymlinkOrSkip(t, filepath.Join(outside, "overlays"), filepath.Join(root, filepath.FromSlash(overlaysDir)))
		return filepath.Join(outside, "overlays")
	},
	"a full exec policies path": func(t *testing.T, root, outside string) string {
		t.Helper()
		writeFile(t, filepath.Join(root, config.ConfigFileName), "version: 1\ntargets: [claude, codex]\noutputs:\n  codex:\n    exec-policies-file: "+filepath.Join(outside, "policies", "exec-policies.yaml")+"\n")
		return filepath.Join(outside, "policies")
	},
}

func TestSync_StopsOnAFolderOutsideTheRepository(t *testing.T) {
	for name, form := range outsideFolderForms {
		t.Run(name, func(t *testing.T) {
			withoutUserAllowList(t)
			root, outside := outsideFolderProject(t)
			form(t, root, outside)

			err := runSync(t, "--gitignore=off")
			if _, ok := errors.AsType[*projectfs.LinkRefusal](err); !ok {
				t.Fatalf("want a refusal, got %v", err)
			}
			for _, want := range []string{projectfs.OutsideFoldersKey, projectfs.UserOutsideFoldersFile(), "outside the Git repository"} {
				if !strings.Contains(err.Error(), want) {
					t.Errorf("the refusal does not name %q: %v", want, err)
				}
			}
			assertNoMarker(t, root)
		})
	}
}

// A worktree or a second checkout shares its specs through a linked
// folder: listed in the user-level config, it loads.
func TestSync_ReadsAnOutsideFolderTheUserConfigAllows(t *testing.T) {
	for name, form := range outsideFolderForms {
		t.Run(name, func(t *testing.T) {
			withoutUserAllowList(t)
			root, outside := outsideFolderProject(t)
			folder := form(t, root, outside)
			allowInUserConfig(t, folder)

			if err := runSync(t, "--gitignore=off"); err != nil {
				t.Fatalf("sync with %s allowed: %v", folder, err)
			}
			if !markerUnder(t, root) {
				t.Fatal("the allowed folder did not reach any generated file")
			}
		})
	}
}

// A project in a subfolder of a larger repository reads a sibling folder
// of that repository that Git tracks, without any setting.
func TestSync_ReadsASiblingFolderOfTheSameRepository(t *testing.T) {
	outsideSecret(t)
	isolateGit(t)
	repo := t.TempDir()
	git(t, repo, "init", "-q")
	writeFile(t, filepath.Join(repo, "shared", "rules", "sibling.md"), "Sibling rule.\n")
	git(t, repo, "add", "shared")
	root := filepath.Join(repo, "proj")
	writeFile(t, filepath.Join(root, config.ConfigFileName), "version: 1\ntargets: [claude]\nsources:\n  rules: ../shared/rules\n")
	writeFile(t, filepath.Join(root, config.SourceBaseDir, "AGNOSTIC_AI.md"), "Project notes.\n")
	testutil.Chdir(t, root)
	silence(t)

	if err := runSync(t, "--gitignore=off"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(root, ".claude", "rules", "sibling.md")); err != nil {
		t.Fatalf("the sibling rule was not written: %v", err)
	}
}

func markerUnder(t *testing.T, root string) bool {
	t.Helper()
	found := false
	_ = filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() || d.Type()&os.ModeSymlink != 0 || found {
			return nil
		}
		if strings.HasPrefix(filepath.ToSlash(path), filepath.ToSlash(filepath.Join(root, ".git"))+"/") {
			return nil
		}
		if data, err := os.ReadFile(path); err == nil && strings.Contains(string(data), linkedMarker) {
			found = true
		}
		return nil
	})
	return found
}

// A use preview runs in a copy with no repository; a full path outside
// that copy is still checked against the project's repository, so the
// preview stops where the real run stops.
func TestUseDryRun_StopsOnAFullExecPoliciesPathOutsideTheRepository(t *testing.T) {
	root, outside := outsideFolderProject(t)
	useDryRunProject(t)
	testutil.Chdir(t, root)
	silence(t)
	writeFile(t, filepath.Join(root, config.ConfigFileName), "version: 1\ntargets: [claude]\noutputs:\n  codex:\n    exec-policies-file: "+filepath.Join(outside, "policies", "exec-policies.yaml")+"\n")

	out, err := useOutput(t, "use", "codex", "--dry-run")
	if err == nil || !strings.Contains(err.Error(), projectfs.OutsideFoldersKey) {
		t.Fatalf("want the preview to stop on the outside file, got %v\n%s", err, out)
	}
	if strings.Contains(out, linkedMarker) {
		t.Fatalf("the preview shows the outside file:\n%s", out)
	}
}
