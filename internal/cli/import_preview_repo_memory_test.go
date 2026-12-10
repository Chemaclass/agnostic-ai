package cli

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

const fencedDemoSkill = "---\nname: demo\ndescription: Demo skill.\n---\n\n# demo\n\n::target claude\n\nClaude only line.\n\n::end\n\nShared line.\n"

const previewProjectConfig = "version: 1\ntargets: [claude, cursor]\nbuiltins: [memory]\ngitignore:\n  enabled: true\n"

func gitIn(t *testing.T, dir string, args ...string) {
	t.Helper()
	full := append([]string{"-C", dir, "-c", "user.name=t", "-c", "user.email=t@example.com", "-c", "commit.gpgsign=false", "-c", "core.autocrlf=false"}, args...)
	if out, err := exec.Command("git", full...).CombinedOutput(); err != nil {
		t.Fatalf("git %s: %v\n%s", strings.Join(args, " "), err, out)
	}
}

// previewProject leaves the working directory in a synced project that
// holds a fenced skill. layout names where the project sits: its own
// repository (checkout, repo), a folder of one (subdir), or a linked
// worktree whose main checkout holds the local config (worktree,
// worktree-subdir). It returns the Git dirs whose index the preview must
// leave alone.
func previewProject(t *testing.T, layout string) []string {
	t.Helper()
	home, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("AGNOSTIC_AI_HOME", home)
	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	main := filepath.Join(base, "main")
	sub := ""
	if strings.HasSuffix(layout, "subdir") || layout == "subdir" {
		sub = "sub"
	}
	project := filepath.Join(main, sub)
	for _, dir := range []string{main, project} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	gitIn(t, main, "init", "-q")
	silence(t)
	testutil.Chdir(t, project)
	writeFile(t, "agnostic-ai.yaml", previewProjectConfig)
	writeFile(t, ".agnostic-ai/skills/demo/SKILL.md", fencedDemoSkill)
	local := "memory:\n  personal: repo\n"
	if layout != "checkout" && !strings.HasPrefix(layout, "worktree") {
		writeFile(t, "agnostic-ai.local.yaml", local)
	}
	gitDirs := []string{filepath.Join(main, ".git")}
	if strings.HasPrefix(layout, "worktree") {
		gitIn(t, main, "add", "-A")
		gitIn(t, main, "commit", "-q", "-m", "init")
		wt := filepath.Join(base, "wt")
		gitIn(t, main, "worktree", "add", "-q", wt)
		gitDirs = append(gitDirs, filepath.Join(main, ".git", "worktrees", "wt"))
		writeFile(t, filepath.Join(project, "agnostic-ai.local.yaml"), local)
		testutil.Chdir(t, filepath.Join(wt, sub))
	}
	if err := runSync(t); err != nil {
		t.Fatal(err)
	}
	return gitDirs
}

func readIndexes(t *testing.T, gitDirs []string) map[string]string {
	t.Helper()
	out := map[string]string{}
	for _, dir := range gitDirs {
		data, err := os.ReadFile(filepath.Join(dir, "index"))
		if err != nil && !os.IsNotExist(err) {
			t.Fatal(err)
		}
		out[dir] = string(data)
	}
	return out
}

// With memory.personal: repo the preview ran in a copy without .git, so
// the repo store did not resolve there and the preview stopped seeing the
// generated skill files as sync output (#2181).
func TestImport_DryRunMatchesImportWithRepoMemory(t *testing.T) {
	for _, layout := range []string{"checkout", "repo", "subdir", "worktree", "worktree-subdir"} {
		t.Run(layout, func(t *testing.T) {
			gitDirs := previewProject(t, layout)
			indexes, env := readIndexes(t, gitDirs), os.Environ()

			var previewErr error
			out := captureStdout(t, func() {
				_, previewErr = runCLI(t, "import", "cursor", "--dry-run", "--diff")
			})
			if previewErr != nil {
				t.Errorf("import --dry-run --diff: %v", previewErr)
			}
			if strings.Contains(out, "  change ") || strings.Contains(out, "::target claude") {
				t.Errorf("preview reports changes the import does not make:\n%s", out)
			}
			if !strings.Contains(out, "unchanged .agnostic-ai/skills/demo/SKILL.md") {
				t.Errorf("preview does not list the skill as unchanged:\n%s", out)
			}
			for dir, index := range readIndexes(t, gitDirs) {
				if index != indexes[dir] {
					t.Errorf("preview changed %s/index", dir)
				}
			}
			if after := os.Environ(); !slices.Equal(after, env) {
				t.Errorf("preview changed the environment:\nbefore %v\nafter  %v", env, after)
			}

			if out, err := runCLI(t, "import", "cursor"); err != nil {
				t.Fatalf("import cursor: %v\n%s", err, out)
			}
			if got := readFile(t, ".agnostic-ai/skills/demo/SKILL.md"); got != fencedDemoSkill {
				t.Errorf("import rewrote the skill:\n%s", got)
			}
		})
	}
}

func TestImport_DryRunFailsLikeImportWhenTheMainCheckoutConfigDoesNotLoad(t *testing.T) {
	gitDirs := previewProject(t, "worktree")
	writeFile(t, filepath.Join(filepath.Dir(gitDirs[0]), "agnostic-ai.local.yaml"), "memory:\n  personal: bogus\n")

	_, importErr := runCLI(t, "import", "cursor")
	_, previewErr := runCLI(t, "import", "cursor", "--dry-run")

	if importErr == nil || !strings.Contains(importErr.Error(), "[AAI-004]") {
		t.Fatalf("import error = %v, want AAI-004", importErr)
	}
	if previewErr == nil || !strings.Contains(previewErr.Error(), "[AAI-004]") {
		t.Errorf("dry run error = %v, want the import's AAI-004", previewErr)
	}
}

// The plan names the repository memory store the real run creates, the
// one store every worktree of the repository shares. The preview of a
// new tool also renders what each tool reads, then drops it. That render
// asks Git about the copy without the project's answer; the plan, the
// streams and the exit stay those of the real run, also with the
// temporary folder inside another repository.
func TestUseDryRun_MatchesTheRealRunWithRepoMemory(t *testing.T) {
	for _, layout := range []string{"repo", "worktree"} {
		for _, tool := range []string{"codex", "gemini"} {
			for _, tmp := range []string{"plain", "tmp-in-repo"} {
				t.Run(layout+"/"+tool+"/"+tmp, func(t *testing.T) {
					previewProject(t, layout)
					stores := filepath.Join(os.Getenv("AGNOSTIC_AI_HOME"), "local", "memory")
					if entries, err := os.ReadDir(stores); err != nil || len(entries) != 1 {
						t.Fatalf("the sync made stores %v, %v; want one", entries, err)
					}
					if err := os.RemoveAll(stores); err != nil {
						t.Fatal(err)
					}
					if tmp == "tmp-in-repo" {
						outer := filepath.Join(t.TempDir(), "outer")
						if err := os.MkdirAll(filepath.Join(outer, "tmp"), 0o755); err != nil {
							t.Fatal(err)
						}
						gitIn(t, outer, "init", "-q")
						t.Setenv("TMPDIR", filepath.Join(outer, "tmp"))
					}
					dir, err := os.Getwd()
					if err != nil {
						t.Fatal(err)
					}
					var runErr error
					var stdout string
					stderr := captureStderr(t, func() {
						stdout = captureStdout(t, func() {
							root := NewRootCmd("test")
							root.SetIn(strings.NewReader(""))
							root.SetOut(os.Stdout)
							root.SetErr(os.Stderr)
							root.SetArgs([]string{"use", "--dry-run", tool})
							runErr = root.Execute()
						})
					})
					if runErr != nil || stderr != "" {
						t.Fatalf("use --dry-run %s: %v\nstderr:\n%s", tool, runErr, stderr)
					}
					assertDryRunMatchesRealRun(t, dir, tool)

					realStores, err := filepath.EvalSymlinks(stores)
					if err != nil {
						t.Fatalf("the real run made no store: %v", err)
					}
					var planned []string
					for _, path := range slices.DeleteFunc(plannedPaths(stdout), func(path string) bool { return !filepath.IsAbs(filepath.FromSlash(path)) }) {
						real, err := filepath.EvalSymlinks(filepath.FromSlash(path))
						if err != nil {
							t.Fatalf("the plan names %s, which the real run did not make: %v", path, err)
						}
						rel, err := filepath.Rel(realStores, real)
						if err != nil {
							t.Fatal(err)
						}
						planned = append(planned, filepath.ToSlash(rel))
					}
					var made []string
					entries, err := os.ReadDir(realStores)
					if err != nil {
						t.Fatal(err)
					}
					for _, e := range entries {
						made = append(made, e.Name())
					}
					if len(made) != 1 || !slices.Equal(planned, made) {
						t.Errorf("the plan names stores %v, the real run made %v:\n%s", planned, made, stdout)
					}
				})
			}
		}
	}
}
