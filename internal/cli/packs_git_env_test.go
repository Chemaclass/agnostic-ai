package cli

import (
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

// Git gives a hook in a linked worktree an absolute GIT_DIR, and it wins
// over the folder a Git command runs in.
func TestPacks_LeaveTheRepositoryTheGitVariablesNameAlone(t *testing.T) {
	commands := []struct {
		name string
		run  func(t *testing.T, root, pinned string) error
	}{
		{"update of a recorded commit", func(t *testing.T, root, pinned string) error {
			t.Helper()
			writeLock(t, root, packEntry{Name: "p", Source: gitPackSource, Ref: "main", Sha: pinned})
			return runPacksUpdate(t.Context(), root, "", false, io.Discard)
		}},
		{"update to the latest commit", func(t *testing.T, root, pinned string) error {
			t.Helper()
			writeLock(t, root, packEntry{Name: "p", Source: gitPackSource, Ref: "main", Sha: pinned})
			return runPacksUpdate(t.Context(), root, "", true, io.Discard)
		}},
		{"add", func(t *testing.T, root, _ string) error {
			t.Helper()
			return runPacksAdd(t.Context(), root, gitPackSource, "p", io.Discard)
		}},
	}
	for _, command := range commands {
		for _, scenario := range []string{"the project's own linked worktree", "another repository"} {
			t.Run(command.name+"/"+scenario, func(t *testing.T) {
				project, _, linked := disposableWorktree(t)
				remote := newGitPackRemote(t)
				pinned := remote.commit("pack")
				named, gitDir := project, git(t, linked, "rev-parse", "--absolute-git-dir")
				if scenario == "another repository" {
					named = t.TempDir()
					git(t, named, "init", "-q")
					writeFile(t, filepath.Join(named, "kept.txt"), "kept\n")
					git(t, named, "add", "kept.txt")
					git(t, named, "commit", "-q", "-m", "kept")
					gitDir = filepath.Join(named, ".git")
				}
				testutil.Chdir(t, linked)
				before := treeBytes(t, named)
				t.Setenv("GIT_DIR", gitDir)
				if scenario == "another repository" {
					t.Setenv("GIT_WORK_TREE", named)
					t.Setenv("GIT_INDEX_FILE", filepath.Join(gitDir, "index"))
					// A pre-receive hook gets these as well.
					t.Setenv("GIT_OBJECT_DIRECTORY", filepath.Join(gitDir, "objects"))
					t.Setenv("GIT_ALTERNATE_OBJECT_DIRECTORIES", filepath.Join(gitDir, "objects"))
					t.Setenv("GIT_QUARANTINE_PATH", filepath.Join(gitDir, "objects"))
				}

				if err := command.run(t, linked, pinned); err != nil {
					t.Fatal(err)
				}
				if got := installedRule(t, linked); got != "pack" {
					t.Errorf("installed %q, want the pack", got)
				}
				if got := lockedSha(t, linked); got != pinned {
					t.Errorf("locked %s, want the pack's commit %s", got, pinned)
				}
				wantTree(t, treeBytes(t, named), before)
			})
		}
	}
}

func TestPacksAdd_KeepsTheGitConfigAnEnvironmentGives(t *testing.T) {
	remote := newGitPackRemote(t)
	pinned := remote.commit("pack")
	url := "file://" + filepath.ToSlash(remote.dir)
	if !strings.HasPrefix(filepath.ToSlash(remote.dir), "/") {
		url = "file:///" + filepath.ToSlash(remote.dir)
	}
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_CONFIG_COUNT", "1")
	t.Setenv("GIT_CONFIG_KEY_0", "url."+url+".insteadOf")
	t.Setenv("GIT_CONFIG_VALUE_0", "https://"+gitPackSource)

	root := testutil.TempCwd(t)
	if err := runPacksAdd(t.Context(), root, gitPackSource, "p", io.Discard); err != nil {
		t.Fatal(err)
	}
	if got := lockedSha(t, root); got != pinned {
		t.Errorf("locked %s, want %s", got, pinned)
	}
}
