package cli

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"

	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

const hookTestConfig = "version: 1\ntargets: [claude]\n"

// The commands a hook manager's lines run for a project in packages/web.
const (
	nestedCheckCommand = `agnostic_ai_top="$(pwd -P)"; cd packages/web || exit 1; case "$(pwd -P)/" in "$agnostic_ai_top"/*) agnostic-ai project --check --against index ;; *) echo "agnostic-ai check skipped, packages/web leads outside this worktree" >&2; exit 1 ;; esac`
	nestedSyncCommand  = `agnostic_ai_top="$(pwd -P)"; cd packages/web || exit 0; case "$(pwd -P)/" in "$agnostic_ai_top"/*) agnostic-ai project ;; esac`
)

// subfolderProject is a git repository whose project lives in folder,
// below the root. It enters the project and returns both folders.
func subfolderProject(t *testing.T, folder string) (root, project string) {
	t.Helper()
	root = setupGitRepo(t)
	project = filepath.Join(root, filepath.FromSlash(folder))
	if err := os.MkdirAll(project, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(project, "agnostic-ai.yaml"), []byte(hookTestConfig), 0o644); err != nil {
		t.Fatal(err)
	}
	testutil.Chdir(t, project)
	return root, project
}

// runHookFile runs a written hook the way git does: from the worktree
// root, with the fake agnostic-ai first on PATH.
func runHookFile(t *testing.T, root, bin, hook string, args ...string) (string, error) {
	t.Helper()
	cmd := exec.Command("sh", append([]string{hook}, args...)...)
	cmd.Dir = root
	cmd.Env = append(os.Environ(), "PATH="+bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	out, err := cmd.CombinedOutput()
	return string(out), err
}

func canonicalPath(t *testing.T, path string) string {
	t.Helper()
	real, err := filepath.EvalSymlinks(path)
	if err != nil {
		t.Fatal(err)
	}
	return real
}

// A git hook starts at the worktree root. The hook of a project kept in
// a folder below it ran the check at the root, where there is no config,
// so every commit failed.
func TestInstallHook_SubfolderProjectHookRunsInTheProjectFolder(t *testing.T) {
	// The subtest name lands in the temp paths the fake binary quotes.
	for name, folder := range map[string]string{"plain": "app", "nested": "packages/web", "shell characters": `my "$HOME" \` + "`app`"} {
		t.Run(name, func(t *testing.T) {
			bin, log := fakeAgnosticAI(t)
			root, project := subfolderProject(t, folder)

			if out, err := runInstallHook(); err != nil {
				t.Fatalf("install-hook: %v %s", err, out)
			}
			hook := filepath.Join(root, ".git", "hooks", "pre-commit")
			if out, err := runHookFile(t, root, bin, hook); err != nil {
				t.Fatalf("the hook failed for a clean index: %v %s", err, out)
			}
			calls, _ := os.ReadFile(log)
			if want := "project --check --against index cwd=" + canonicalPath(t, project); strings.TrimSpace(string(calls)) != want {
				t.Errorf("hook calls = %q, want %q", calls, want)
			}

			git(t, root, "add", "-A")
			if out, err := runGitWithFakeCLI(t, root, bin, "commit", "-q", "-m", "one"); err != nil {
				t.Errorf("the commit was refused: %v %s", err, out)
			}
			if out, err := runInstallHook(); err != nil || !strings.Contains(out, "already runs the checks") {
				t.Errorf("rerun: %v %q", err, out)
			}
		})
	}
}

func TestInstallHook_WithoutAConfigWritesNoHook(t *testing.T) {
	for name, args := range map[string][]string{"local": nil, "shared": {"--shared"}, "forced": {"--force"}} {
		t.Run(name, func(t *testing.T) {
			dir := setupGitRepo(t)
			testutil.Chdir(t, dir)

			_, err := runInstallHook(args...)
			if err == nil || !strings.Contains(err.Error(), "AAI-003") || !strings.Contains(err.Error(), "agnostic-ai.yaml") {
				t.Fatalf("want the missing config error, got %v", err)
			}
			for _, path := range []string{filepath.Join(".git", "hooks", "pre-commit"), ".githooks"} {
				if _, err := os.Stat(filepath.Join(dir, path)); !os.IsNotExist(err) {
					t.Errorf("wrote %s without a config: %v", path, err)
				}
			}
			if hooksPath, _ := exec.Command("git", "-C", dir, "config", "core.hooksPath").Output(); len(hooksPath) != 0 {
				t.Errorf("set core.hooksPath without a config: %s", hooksPath)
			}
		})
	}
}

// The sync hooks skip a root with no config, so installing them before
// the project exists keeps working. It warns, since they do nothing yet.
func TestInstallHookPostCheckout_WithoutAConfigWarnsAndInstalls(t *testing.T) {
	dir := setupGitRepo(t)
	testutil.Chdir(t, dir)

	out, err := runInstallHook("--post-checkout")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "warning: no agnostic-ai.yaml at the repository root") || !strings.Contains(out, "do nothing until one is there") {
		t.Errorf("want a warning that the hooks do nothing yet, got %q", out)
	}
	if got := readHook(t, postCheckoutHookPath(dir)); got != "#!/bin/sh\n"+postCheckoutHook.text() {
		t.Errorf("hook differs from the root one:\n%s", got)
	}
}

// From a folder inside a project at the root, the hook still runs at the
// root, as it did before.
func TestInstallHook_FromAFolderInsideARootProjectChecksTheRoot(t *testing.T) {
	dir := hookProjectRepo(t)
	src := filepath.Join(dir, "src")
	if err := os.MkdirAll(src, 0o755); err != nil {
		t.Fatal(err)
	}
	testutil.Chdir(t, src)

	if out, err := runInstallHook(); err != nil {
		t.Fatalf("install-hook: %v %s", err, out)
	}
	if got := readHook(t, filepath.Join(dir, ".git", "hooks", "pre-commit")); got != "#!/bin/sh\n"+projectHook.text() {
		t.Errorf("hook differs from the root one:\n%s", got)
	}
}

// A hook an older version installed from the subfolder runs at the root.
// Installing again with --force points it at the project and keeps the
// rest.
func TestInstallHook_RerunPointsAnInstalledHookAtTheSubfolderProject(t *testing.T) {
	bin, log := fakeAgnosticAI(t)
	root, project := subfolderProject(t, "app")
	hooks := filepath.Join(root, ".git", "hooks")
	old := map[string]string{
		"pre-commit":    "#!/bin/sh\necho mine\n\n" + projectHook.text(),
		"post-merge":    "#!/bin/sh\n" + postMergeHook.text(),
		"post-checkout": "#!/bin/sh\n" + postCheckoutHook.sentinel + "\n" + postCheckoutHook.legacyChecks + "\n",
	}
	for file, content := range old {
		if err := os.WriteFile(filepath.Join(hooks, file), []byte(content), 0o755); err != nil {
			t.Fatal(err)
		}
	}

	// Another worktree may hold its project at the root, so nothing moves
	// without --force.
	for _, args := range [][]string{nil, {"--post-checkout"}} {
		_, err := runInstallHook(args...)
		if err == nil || !strings.Contains(err.Error(), "--force") || !strings.Contains(err.Error(), "one hook runs in one folder") {
			t.Fatalf("install-hook %v: want a refusal naming --force, got %v", args, err)
		}
	}
	for file, content := range old {
		if got := readHook(t, filepath.Join(hooks, file)); got != content {
			t.Fatalf("the refused install changed %s:\n%s", file, got)
		}
	}
	for _, args := range [][]string{{"--force"}, {"--post-checkout", "--force"}} {
		out, err := runInstallHook(args...)
		if err != nil || !strings.Contains(out, "updated the checks in") {
			t.Fatalf("install-hook %v: %v %q", args, err, out)
		}
	}
	rootLine := `root="$(git rev-parse --show-toplevel)/app" || exit 1`
	got := readHook(t, filepath.Join(hooks, "pre-commit"))
	if want := strings.Replace(old["pre-commit"], projectHook.text(), projectHook.forProject("app/", false).text(), 1); got != want {
		t.Errorf("pre-commit:\n%s\nwant:\n%s", got, want)
	}
	for _, file := range []string{"post-merge", "post-checkout", "post-rewrite"} {
		if got := readHook(t, filepath.Join(hooks, file)); !strings.Contains(got, rootLine) || strings.Contains(got, projectHookRootLine) {
			t.Errorf("%s does not run in app:\n%s", file, got)
		}
	}
	if out, err := runHookFile(t, root, bin, filepath.Join(hooks, "post-merge"), "0"); err != nil {
		t.Fatalf("post-merge: %v %s", err, out)
	}
	calls, _ := os.ReadFile(log)
	if want := "project cwd=" + canonicalPath(t, project); strings.TrimSpace(string(calls)) != want {
		t.Errorf("post-merge calls = %q, want %q", calls, want)
	}
	for _, args := range [][]string{nil, {"--post-checkout"}} {
		if out, err := runInstallHook(args...); err != nil || strings.Contains(out, "updated") {
			t.Errorf("rerun of install-hook %v changed the hooks again: %v %q", args, err, out)
		}
	}
}

// One hook runs in one folder. A hook that works for the project at the
// root is not moved to a second project below it without a word.
func TestInstallHook_KeepsAHookInstalledForAnotherProject(t *testing.T) {
	root, _ := subfolderProject(t, "app")
	if err := os.WriteFile(filepath.Join(root, "agnostic-ai.yaml"), []byte(hookTestConfig), 0o644); err != nil {
		t.Fatal(err)
	}
	hook := filepath.Join(root, ".git", "hooks", "pre-commit")
	installed := "#!/bin/sh\n" + projectHook.text()
	if err := os.WriteFile(hook, []byte(installed), 0o755); err != nil {
		t.Fatal(err)
	}

	_, err := runInstallHook()
	if err == nil || !strings.Contains(err.Error(), "another project folder") || !strings.Contains(err.Error(), `--show-toplevel)/app"`) {
		t.Fatalf("want a refusal naming the line to change, got %v", err)
	}
	if got := readHook(t, hook); got != installed {
		t.Errorf("the hook changed:\n%s", got)
	}

	testutil.Chdir(t, root)
	if out, err := runInstallHook(); err != nil || !strings.Contains(out, "already runs the checks") {
		t.Errorf("install-hook at the root: %v %q", err, out)
	}
}

func TestInstallHook_SharedFromASubfolderProject(t *testing.T) {
	bin, log := fakeAgnosticAI(t)
	root, project := subfolderProject(t, "app")

	if out, err := runInstallHook("--shared"); err != nil {
		t.Fatalf("install-hook --shared: %v %s", err, out)
	}
	hook := filepath.Join(root, ".githooks", "pre-commit")
	if out, err := runHookFile(t, root, bin, hook); err != nil {
		t.Fatalf("the shared hook failed: %v %s", err, out)
	}
	calls, _ := os.ReadFile(log)
	if !strings.Contains(string(calls), "cwd="+canonicalPath(t, project)) {
		t.Errorf("the shared hook did not run in the project: %q", calls)
	}
}

// The hooks folder belongs to every worktree. A worktree that moved the
// project into a folder must not redirect the hook the main worktree,
// with its project at the root, still uses.
func TestInstallHook_AWorktreeDoesNotRedirectAnotherWorktreesHook(t *testing.T) {
	for name, shared := range map[string]bool{"local": false, "shared": true} {
		t.Run(name, func(t *testing.T) {
			main := hookProjectRepo(t)
			args := []string{}
			hook := filepath.Join(main, ".git", "hooks", "pre-commit")
			if shared {
				args = append(args, "--shared")
				hook = filepath.Join(main, ".githooks", "pre-commit")
			}
			if out, err := runInstallHook(args...); err != nil {
				t.Fatalf("install-hook in the main worktree: %v %s", err, out)
			}
			installed := readHook(t, hook)
			git(t, main, "add", "agnostic-ai.yaml")
			git(t, main, "commit", "-q", "--no-verify", "-m", "root project")

			linked := filepath.Join(t.TempDir(), "feature")
			git(t, main, "worktree", "add", "-q", "-b", "feature", linked)
			if err := os.Remove(filepath.Join(linked, "agnostic-ai.yaml")); err != nil {
				t.Fatal(err)
			}
			app := filepath.Join(linked, "app")
			if err := os.MkdirAll(app, 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(app, "agnostic-ai.yaml"), []byte(hookTestConfig), 0o644); err != nil {
				t.Fatal(err)
			}
			testutil.Chdir(t, app)

			_, err := runInstallHook(args...)
			if err == nil || !strings.Contains(err.Error(), "Every worktree") {
				t.Fatalf("want a refusal that names the other worktrees, got %v", err)
			}
			if got := readHook(t, hook); got != installed {
				t.Errorf("the main worktree's hook changed:\n%s", got)
			}
		})
	}
}

// A hand-written line before the block may use the same assignment as
// the block. It is the user's: an install reads and changes only the
// line inside the block, found from the sentinel.
func TestInstallHook_LeavesAMatchingLineOutsideTheBlockAlone(t *testing.T) {
	root, _ := subfolderProject(t, "app")
	hook := filepath.Join(root, ".git", "hooks", "pre-commit")
	preamble := "#!/bin/sh\n" + projectHookRootLine + "\ncd \"$root\" && make lint\n\n"
	appLine := `root="$(git rev-parse --show-toplevel)/app" || exit 1`

	// The block runs at the root: the install is refused, and --force
	// changes the block's line only.
	if err := os.WriteFile(hook, []byte(preamble+projectHook.text()), 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := runInstallHook(); err == nil || !strings.Contains(err.Error(), "--force") {
		t.Fatalf("want a refusal naming --force, got %v", err)
	}
	if got := readHook(t, hook); got != preamble+projectHook.text() {
		t.Fatalf("the refused install changed the hook:\n%s", got)
	}
	if out, err := runInstallHook("--force"); err != nil || !strings.Contains(out, "updated the checks in") {
		t.Fatalf("install-hook --force: %v %q", err, out)
	}
	got := readHook(t, hook)
	if !strings.HasPrefix(got, preamble) {
		t.Errorf("the lines before the block changed:\n%s", got)
	}
	if want := preamble + projectHook.forProject("app/", false).text(); got != want {
		t.Errorf("hook:\n%s\nwant:\n%s", got, want)
	}

	// The preamble's root line does not hide where the block runs.
	if out, err := runInstallHook(); err != nil || !strings.Contains(out, "already runs the checks") {
		t.Errorf("rerun in app: %v %q", err, out)
	}
	if err := os.WriteFile(filepath.Join(root, "agnostic-ai.yaml"), []byte(hookTestConfig), 0o644); err != nil {
		t.Fatal(err)
	}
	testutil.Chdir(t, root)
	if _, err := runInstallHook(); err == nil || !strings.Contains(err.Error(), appLine) {
		t.Errorf("install at the root over a block for app: want a refusal naming its line, got %v", err)
	}
	if after := readHook(t, hook); after != got {
		t.Errorf("the refused install changed the hook:\n%s", after)
	}
}

// A block edited by hand may have lost the line that names its folder.
// --force does not guess where it went.
func TestInstallHook_ForceDoesNotGuessInAnEditedBlock(t *testing.T) {
	root, _ := subfolderProject(t, "app")
	hook := filepath.Join(root, ".git", "hooks", "pre-commit")
	edited := "#!/bin/sh\n" + projectHook.sentinel + "\n# moved by hand\n" + projectHookResolver + "\n\"$agnostic_ai_bin\" project --check --against index || exit 1\n"
	if err := os.WriteFile(hook, []byte(edited), 0o755); err != nil {
		t.Fatal(err)
	}

	_, err := runInstallHook("--force")
	if err == nil || !strings.Contains(err.Error(), "by hand") {
		t.Fatalf("want a refusal asking for a hand edit, got %v", err)
	}
	if got := readHook(t, hook); got != edited {
		t.Errorf("the hook changed:\n%s", got)
	}
}

// Git has switched branches by the time post-checkout runs. On a branch
// without the project folder the hook has nothing to sync, and must not
// report the checkout as failed.
func TestInstallHookPostCheckout_CheckoutOfABranchWithoutTheProjectFolderSucceeds(t *testing.T) {
	bin, log := fakeAgnosticAI(t)
	root, project := subfolderProject(t, "app")
	if err := os.WriteFile(filepath.Join(root, "README.md"), []byte("hi\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	git(t, root, "add", "README.md")
	git(t, root, "commit", "-q", "-m", "before the project")
	git(t, root, "branch", "bare")
	git(t, root, "add", "-A")
	git(t, root, "commit", "-q", "-m", "the project")
	with := git(t, root, "rev-parse", "--abbrev-ref", "HEAD")
	if out, err := runInstallHook("--post-checkout"); err != nil {
		t.Fatalf("install-hook --post-checkout: %v %s", err, out)
	}
	// Git cannot remove the folder the test stands in.
	testutil.Chdir(t, root)

	out, err := runGitWithFakeCLI(t, root, bin, "checkout", "-q", "bare")
	if err != nil {
		t.Fatalf("checkout of the branch without app failed: %v %s", err, out)
	}
	if _, statErr := os.Stat(project); !os.IsNotExist(statErr) {
		t.Fatalf("the fixture kept %s on the bare branch: %v", project, statErr)
	}
	if strings.TrimSpace(out) != "" {
		t.Errorf("the hook was not quiet: %q", out)
	}
	if calls, _ := os.ReadFile(log); len(calls) != 0 {
		t.Errorf("synced with no project: %s", calls)
	}
	for _, hook := range [][]string{{"post-merge", "0"}, {"post-rewrite", "rebase"}} {
		if out, err := runHookFile(t, root, bin, filepath.Join(root, ".git", "hooks", hook[0]), hook[1:]...); err != nil || out != "" {
			t.Errorf("%s without the project folder: %v %q", hook[0], err, out)
		}
	}

	if out, err := runGitWithFakeCLI(t, root, bin, "checkout", "-q", with); err != nil {
		t.Fatalf("checkout back: %v %s", err, out)
	}
	calls, _ := os.ReadFile(log)
	if want := "project cwd=" + canonicalPath(t, project); strings.TrimSpace(string(calls)) != want {
		t.Errorf("calls after checking out the project branch = %q, want %q", calls, want)
	}
}

// An installed sync hook tests for the config after its cd, by one name.
// Installing again moves the test first and adds the legacy name, inside
// the block only: the same guard in the user's part survives byte for
// byte.
func TestInstallHookPostCheckout_MovesTheConfigTestBeforeTheCd(t *testing.T) {
	dir := hookProjectRepo(t)
	oldOrder := projectHookEnter + "\n" + projectSyncHookConfigV1
	preamble := "#!/bin/sh\n" + oldOrder + "\n\n"
	// The user's own guard after the block stays too.
	trailer := "\n" + projectSyncHookConfigV1 + "\necho mine\n"
	for _, block := range syncHookBlocks {
		old := strings.Replace(block.text(), projectSyncHookConfig+"\n"+projectHookEnter, oldOrder, 1)
		if old == block.text() {
			t.Fatalf("fixture for %s is not the old order", block.file)
		}
		if err := os.WriteFile(filepath.Join(dir, ".git", "hooks", block.file), []byte(preamble+old+trailer), 0o755); err != nil {
			t.Fatal(err)
		}
	}

	out, err := runInstallHook("--post-checkout")
	if err != nil || strings.Count(out, "updated") != 3 {
		t.Fatalf("install-hook --post-checkout: %v %q", err, out)
	}
	for _, block := range syncHookBlocks {
		got := readHook(t, filepath.Join(dir, ".git", "hooks", block.file))
		// The same guard and cd before the block are the user's.
		if !strings.HasPrefix(got, preamble) {
			t.Errorf("%s: the lines before the block changed:\n%s", block.file, got)
		}
		if got != preamble+block.text()+trailer {
			t.Errorf("%s:\n%s\nwant:\n%s", block.file, got, preamble+block.text()+trailer)
		}
	}
	if out, err := runInstallHook("--post-checkout"); err != nil || strings.Contains(out, "updated") {
		t.Errorf("rerun changed the hooks again: %v %q", err, out)
	}
}

// A hook manager starts its commands at the worktree root. For a project
// below it, the printed lines name the folder; for one at the root they
// are the lines printed before.
func TestInstallHook_HookManagerSnippetNamesTheProjectFolder(t *testing.T) {
	cases := map[string]struct {
		file              string
		dir               bool
		wantCheck, wantIn []string
	}{
		"lefthook": {
			file:      "lefthook.yml",
			wantCheck: []string{"    agnostic-ai-check:\n      run: '" + nestedCheckCommand + "'\n"},
			wantIn: []string{
				`run: '[ "{3}" = 1 ] || exit 0; [ -f packages/web/agnostic-ai.yaml ] || [ -f packages/web/agnostic.config.yaml ] || exit 0; ` + nestedSyncCommand + `'`,
				`run: '[ -f packages/web/agnostic-ai.yaml ] || [ -f packages/web/agnostic.config.yaml ] || exit 0; ` + nestedSyncCommand + `'`,
				`run: '[ "{1}" = rebase ] || exit 0; [ -f packages/web/agnostic-ai.yaml ] || [ -f packages/web/agnostic.config.yaml ] || exit 0; ` + nestedSyncCommand + `'`,
			},
		},
		"husky": {
			file:      ".husky",
			dir:       true,
			wantCheck: []string{"# .husky/pre-commit\n" + nestedCheckCommand + "\n"},
			wantIn: []string{
				"# .husky/post-checkout\n[ \"$3\" = 1 ] || exit 0\n[ -f packages/web/agnostic-ai.yaml ] || [ -f packages/web/agnostic.config.yaml ] || exit 0\n" + nestedSyncCommand + "\n",
				"# .husky/post-merge\n[ -f packages/web/agnostic-ai.yaml ] || [ -f packages/web/agnostic.config.yaml ] || exit 0\n" + nestedSyncCommand + "\n",
				"# .husky/post-rewrite\n[ \"$1\" = rebase ] || exit 0\n[ -f packages/web/agnostic-ai.yaml ] || [ -f packages/web/agnostic.config.yaml ] || exit 0\n" + nestedSyncCommand + "\n",
			},
		},
		"pre-commit": {
			file:      ".pre-commit-config.yaml",
			wantCheck: []string{"entry: sh -c '" + nestedCheckCommand + "'\n"},
			wantIn:    []string{"= rebase ] || exit 0; [ -f packages/web/agnostic-ai.yaml ] || [ -f packages/web/agnostic.config.yaml ] || exit 0; " + nestedSyncCommand + "'\n"},
		},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			root, _ := subfolderProject(t, "packages/web")
			marker := filepath.Join(root, tc.file)
			if tc.dir {
				if err := os.Mkdir(marker, 0o755); err != nil {
					t.Fatal(err)
				}
			} else if err := os.WriteFile(marker, nil, 0o644); err != nil {
				t.Fatal(err)
			}
			manager, _, ok := detectHookManager(root)
			if !ok {
				t.Fatal("no hook manager detected")
			}

			check, err := runInstallHook()
			if err != nil {
				t.Fatal(err)
			}
			for _, want := range tc.wantCheck {
				if !strings.Contains(check, want) {
					t.Errorf("pre-commit lines lack %q:\n%s", want, check)
				}
			}
			sync, err := runInstallHook("--post-checkout")
			if err != nil {
				t.Fatal(err)
			}
			for _, want := range tc.wantIn {
				if !strings.Contains(sync, want) {
					t.Errorf("sync lines lack %q:\n%s", want, sync)
				}
			}
			if strings.Contains(check+sync, hookFolderMark) {
				t.Errorf("a folder mark was left in the lines:\n%s%s", check, sync)
			}
			if entries, _ := os.ReadDir(filepath.Join(root, ".git", "hooks")); hasHook(entries) {
				t.Errorf("a hook was written despite the manager")
			}

			// A project at the root prints what it printed before.
			if err := os.WriteFile(filepath.Join(root, "agnostic-ai.yaml"), []byte(hookTestConfig), 0o644); err != nil {
				t.Fatal(err)
			}
			testutil.Chdir(t, root)
			for _, sync := range []bool{false, true} {
				args, lines, use := []string{}, manager.preCommit, "check staged outputs before each commit"
				if sync {
					args, lines, use = []string{"--post-checkout"}, manager.sync, "sync after each branch checkout, merge and rebase"
				}
				got, err := runInstallHook(args...)
				if err != nil {
					t.Fatal(err)
				}
				want := manager.name + " manages this repository's git hooks (" + tc.file + "), so install-hook wrote nothing: " + manager.name + " would replace or skip a hook in .git/hooks.\nTo " + use + ", add this to its config, then run " + manager.install + ":\n\n" + lines + "\n\nRun install-hook --force to write the plain git hooks anyway.\n"
				if got != want {
					t.Errorf("root project output changed:\n%s\nwant:\n%s", got, want)
				}
			}
		})
	}
}

func hasHook(entries []os.DirEntry) bool {
	for _, entry := range entries {
		if !strings.HasSuffix(entry.Name(), ".sample") {
			return true
		}
	}
	return false
}

// A folder name that needs quoting differs between sh, YAML and each
// manager's templates. The lines then stay as they are, with a sentence
// that says where they have to run.
func TestInstallHook_HookManagerSnippetFlagsAFolderItCannotName(t *testing.T) {
	root, _ := subfolderProject(t, "my app")
	if err := os.WriteFile(filepath.Join(root, "lefthook.yml"), nil, 0o644); err != nil {
		t.Fatal(err)
	}

	out, err := runInstallHook()
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, `This project is in the folder "my app"`) || !strings.Contains(out, "      run: agnostic-ai project --check --against index\n") {
		t.Errorf("want the root lines and a sentence naming the folder, got:\n%s", out)
	}
}

// A comment or a blank line under the sentinel moves the line that names
// the folder. The block still changes into that folder, so an install
// for the root must not report it as installed.
func TestInstallHook_RootInstallRefusesABlockThatStillRunsInASubfolder(t *testing.T) {
	appBlock := projectHook.forProject("app/", false)
	for name, extra := range map[string]string{"comment": "# checks the web app\n", "blank line": "\n"} {
		for _, force := range []bool{false, true} {
			t.Run(name, func(t *testing.T) {
				dir := hookProjectRepo(t)
				hook := filepath.Join(dir, ".git", "hooks", "pre-commit")
				edited := "#!/bin/sh\n" + appBlock.sentinel + "\n" + extra + appBlock.checks + "\n"
				if err := os.WriteFile(hook, []byte(edited), 0o755); err != nil {
					t.Fatal(err)
				}
				args := []string{}
				if force {
					args = append(args, "--force")
				}

				out, err := runInstallHook(args...)
				if err == nil || !strings.Contains(err.Error(), "replace them by hand") {
					t.Fatalf("install-hook %v: want the manual repair error, got %v %q", args, err, out)
				}
				if got := readHook(t, hook); got != edited {
					t.Errorf("the hook changed:\n%s", got)
				}
			})
		}
	}
}

// The same edit in a block that runs at the root changes nothing about
// where it runs, so it stays installed, as before.
func TestInstallHook_RootInstallKeepsAnEditedRootBlock(t *testing.T) {
	dir := hookProjectRepo(t)
	hook := filepath.Join(dir, ".git", "hooks", "pre-commit")
	for name, content := range map[string]string{
		"comment under the sentinel": "#!/bin/sh\n" + projectHook.sentinel + "\n# our check\n" + projectHook.checks + "\n",
		"block from before the line": "#!/bin/sh\n" + projectHook.sentinel + "\nagnostic-ai project --check --against index || exit 1\n",
	} {
		if err := os.WriteFile(hook, []byte(content), 0o755); err != nil {
			t.Fatal(err)
		}
		out, err := runInstallHook()
		if err != nil || !strings.Contains(out, "already runs the checks") {
			t.Errorf("%s: %v %q", name, err, out)
		}
		if got := readHook(t, hook); got != content {
			t.Errorf("%s: the hook changed:\n%s", name, got)
		}
	}
}

// managerSyncCommands returns the sh command each manager's sync lines
// run after a merge, for the project in folder.
func managerSyncCommands(t *testing.T, folder string) map[string]string {
	t.Helper()
	commands := map[string]string{}
	for _, manager := range hookManagers {
		lines, _ := manager.snippet(true, folder)
		var pattern string
		switch manager.name {
		case "lefthook":
			pattern = `(?s)post-merge:.*?run: '([^\n]*)'\n`
		case "husky":
			pattern = `(?s)# \.husky/post-merge\n(.*?)\n\n`
		default:
			pattern = `entry: sh -c '([^\n]*)'\n`
		}
		match := regexp.MustCompile(pattern).FindStringSubmatch(lines)
		if match == nil {
			t.Fatalf("no post-merge command in the %s lines:\n%s", manager.name, lines)
		}
		commands[manager.name] = match[1]
	}
	return commands
}

// A branch may keep the project folder and have a config only at the
// root. project run in the folder would then sync the project above it.
// The manager lines test for a config in the folder, as the git hooks do.
func TestInstallHook_HookManagerSyncLinesNeedAConfigInTheFolder(t *testing.T) {
	bin, log := fakeAgnosticAI(t)
	root, project := subfolderProject(t, "app")
	if err := os.WriteFile(filepath.Join(project, "keep.txt"), []byte("kept\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	git(t, root, "add", "-A")
	git(t, root, "commit", "-q", "-m", "the nested project")
	nested := git(t, root, "rev-parse", "--abbrev-ref", "HEAD")
	git(t, root, "checkout", "-q", "-b", "root-only")
	git(t, root, "mv", filepath.Join("app", "agnostic-ai.yaml"), "agnostic-ai.yaml")
	git(t, root, "commit", "-q", "-m", "the project at the root")
	testutil.Chdir(t, root)
	run := func(command string) (string, error) {
		cmd := exec.Command("sh", "-c", command)
		cmd.Dir = root
		cmd.Env = append(os.Environ(), "PATH="+bin+string(os.PathListSeparator)+os.Getenv("PATH"))
		out, err := cmd.CombinedOutput()
		return string(out), err
	}

	for name, command := range managerSyncCommands(t, "app") {
		if _, err := os.Stat(filepath.Join(project, "keep.txt")); err != nil {
			t.Fatalf("the fixture lost the folder on the root-only branch: %v", err)
		}
		if out, err := run(command); err != nil || out != "" {
			t.Errorf("%s on the branch with a config only at the root: %v %q", name, err, out)
		}
		if calls, _ := os.ReadFile(log); len(calls) != 0 {
			t.Errorf("%s synced with no config in the folder: %s", name, calls)
		}
	}

	git(t, root, "checkout", "-q", nested)
	for name, command := range managerSyncCommands(t, "app") {
		if err := os.Remove(log); err != nil && !os.IsNotExist(err) {
			t.Fatal(err)
		}
		if out, err := run(command); err != nil {
			t.Errorf("%s on the branch with the nested project: %v %q", name, err, out)
		}
		calls, _ := os.ReadFile(log)
		if want := "project cwd=" + canonicalPath(t, project); strings.TrimSpace(string(calls)) != want {
			t.Errorf("%s calls = %q, want %q", name, calls, want)
		}
	}
}

// --shared moves core.hooksPath, which stops the hook git runs today.
// When that hook is install-hook's own for another project, the move is
// a retarget: it is refused before anything is written, unless --force.
func TestInstallHook_SharedDoesNotSilentlyStopAnotherProjectsHook(t *testing.T) {
	for name, args := range map[string][]string{"pre-commit": nil, "sync hooks": {"--post-checkout"}} {
		t.Run(name, func(t *testing.T) {
			root, _ := subfolderProject(t, "a")
			if out, err := runInstallHook(args...); err != nil {
				t.Fatalf("install-hook %v in a: %v %s", args, err, out)
			}
			b := filepath.Join(root, "b")
			if err := os.MkdirAll(b, 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(b, "agnostic-ai.yaml"), []byte(hookTestConfig), 0o644); err != nil {
				t.Fatal(err)
			}
			testutil.Chdir(t, b)
			shared := append([]string{"--shared"}, args...)

			_, err := runInstallHook(shared...)
			if err == nil || !strings.Contains(err.Error(), "another project folder") || !strings.Contains(err.Error(), "--force") {
				t.Fatalf("install-hook %v in b: want the other folder refusal, got %v", shared, err)
			}
			if hooksPath, _ := exec.Command("git", "-C", root, "config", "core.hooksPath").Output(); len(hooksPath) != 0 {
				t.Errorf("core.hooksPath set despite the refusal: %s", hooksPath)
			}
			if _, err := os.Stat(filepath.Join(root, ".githooks")); !os.IsNotExist(err) {
				t.Errorf(".githooks written despite the refusal: %v", err)
			}

			out, err := runInstallHook(append(shared, "--force")...)
			if err != nil {
				t.Fatalf("install-hook %v --force: %v %s", shared, err, out)
			}
			if got := git(t, root, "config", "core.hooksPath"); got != ".githooks" {
				t.Errorf("core.hooksPath = %q, want .githooks", got)
			}
			entries, err := os.ReadDir(filepath.Join(root, ".githooks"))
			if err != nil || len(entries) == 0 {
				t.Fatalf("no shared hook after --force: %v", err)
			}
			for _, entry := range entries {
				if got := readHook(t, filepath.Join(root, ".githooks", entry.Name())); !strings.Contains(got, `--show-toplevel)/b"`) {
					t.Errorf("%s does not run in b:\n%s", entry.Name(), got)
				}
			}
		})
	}
}

// A hook that is not install-hook's, or one for the same project, does
// not stop --shared, as before.
func TestInstallHook_SharedOverAnUnmanagedOrSameProjectHookGoesThrough(t *testing.T) {
	root, _ := subfolderProject(t, "a")
	hook := filepath.Join(root, ".git", "hooks", "pre-commit")
	if err := os.WriteFile(hook, []byte("#!/bin/sh\n"+projectHookRootLine+"\necho mine\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if out, err := runInstallHook("--shared"); err != nil {
		t.Fatalf("--shared over a hook that is not ours: %v %s", err, out)
	}
	git(t, root, "config", "--unset", "core.hooksPath")
	if err := os.RemoveAll(filepath.Join(root, ".githooks")); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(hook); err != nil {
		t.Fatal(err)
	}
	if out, err := runInstallHook(); err != nil {
		t.Fatalf("install-hook in a: %v %s", err, out)
	}
	if out, err := runInstallHook("--shared"); err != nil {
		t.Fatalf("--shared for the same project: %v %s", err, out)
	}
}

// A folder name may start or end with a space. With a sibling of the
// trimmed name beside it, the hook must run in the folder it was
// installed from, and a manager's lines must never name the sibling.
func TestInstallHook_KeepsWhiteSpaceInTheProjectFolderName(t *testing.T) {
	for name, folder := range map[string]string{"leading space": " app", "trailing space": "app "} {
		t.Run(name, func(t *testing.T) {
			bin, log := fakeAgnosticAI(t)
			root, project := subfolderProject(t, folder)
			sibling := filepath.Join(root, "app")
			if err := os.MkdirAll(sibling, 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(sibling, "agnostic-ai.yaml"), []byte(hookTestConfig), 0o644); err != nil {
				t.Fatal(err)
			}

			for _, args := range [][]string{nil, {"--post-checkout"}} {
				if out, err := runInstallHook(args...); err != nil {
					t.Fatalf("install-hook %v: %v %s", args, err, out)
				}
			}
			hooks := filepath.Join(root, ".git", "hooks")
			if got := readHook(t, filepath.Join(hooks, "pre-commit")); !strings.Contains(got, `--show-toplevel)/`+folder+`" || exit 1`) {
				t.Errorf("the hook does not name %q:\n%s", folder, got)
			}
			for _, hook := range [][]string{{"pre-commit"}, {"post-merge", "0"}} {
				if out, err := runHookFile(t, root, bin, filepath.Join(hooks, hook[0]), hook[1:]...); err != nil {
					t.Fatalf("%s: %v %s", hook[0], err, out)
				}
			}
			calls, _ := os.ReadFile(log)
			if strings.Count(string(calls), "cwd="+canonicalPath(t, project)+"\n") != 2 || strings.Contains(string(calls), "cwd="+canonicalPath(t, sibling)+"\n") {
				t.Errorf("the hooks did not run in %q only: %q", folder, calls)
			}

			if err := os.WriteFile(filepath.Join(root, "lefthook.yml"), nil, 0o644); err != nil {
				t.Fatal(err)
			}
			for _, args := range [][]string{nil, {"--post-checkout"}} {
				out, err := runInstallHook(args...)
				if err != nil {
					t.Fatal(err)
				}
				if !strings.Contains(out, "This project is in the folder \""+folder+"\"") {
					t.Errorf("the lines do not say they cannot name %q:\n%s", folder, out)
				}
				if strings.Contains(out, "root: app") || strings.Contains(out, "cd app ") {
					t.Errorf("the lines name the sibling app:\n%s", out)
				}
			}
		})
	}
}

// At a root with no config the sync hooks still install, for the root.
// Working hooks installed for a project below it are not replaced or
// stopped without --force.
func TestInstallHookPostCheckout_ConfiglessRootDoesNotReplaceAnotherProjectsHooks(t *testing.T) {
	for name, shared := range map[string]bool{"local": false, "shared": true} {
		t.Run(name, func(t *testing.T) {
			root, _ := subfolderProject(t, "app")
			if out, err := runInstallHook("--post-checkout"); err != nil {
				t.Fatalf("install-hook --post-checkout in app: %v %s", err, out)
			}
			hook := postCheckoutHookPath(root)
			installed := readHook(t, hook)
			testutil.Chdir(t, root)
			args := []string{"--post-checkout"}
			if shared {
				args = append(args, "--shared")
			}

			_, err := runInstallHook(args...)
			if err == nil || !strings.Contains(err.Error(), "another project folder") || !strings.Contains(err.Error(), "--force") {
				t.Fatalf("install-hook %v at the root: want the other folder refusal, got %v", args, err)
			}
			if got := readHook(t, hook); got != installed {
				t.Errorf("the hook for app changed:\n%s", got)
			}
			if hooksPath, _ := exec.Command("git", "-C", root, "config", "core.hooksPath").Output(); len(hooksPath) != 0 {
				t.Errorf("core.hooksPath set despite the refusal: %s", hooksPath)
			}
			if _, err := os.Stat(filepath.Join(root, ".githooks")); !os.IsNotExist(err) {
				t.Errorf(".githooks written despite the refusal: %v", err)
			}

			if out, err := runInstallHook(append(args, "--force")...); err != nil {
				t.Fatalf("install-hook %v --force: %v %s", args, err, out)
			}
			if shared {
				if got := git(t, root, "config", "core.hooksPath"); got != ".githooks" {
					t.Errorf("core.hooksPath = %q, want .githooks", got)
				}
			}
		})
	}
}

// The lines printed for a nested project are pasted into a YAML file.
// They must load as YAML and keep the command whole, also for a folder
// with "@", which may not start a plain YAML value.
func TestInstallHook_ManagerLinesForANestedProjectAreValidYAML(t *testing.T) {
	for _, folder := range []string{"packages/web", "@scope/app"} {
		check := strings.ReplaceAll(nestedCheckCommand, "packages/web", folder)
		sync := strings.ReplaceAll(nestedSyncCommand, "packages/web", folder)
		for _, manager := range hookManagers {
			checkLines, _ := manager.snippet(false, folder)
			syncLines, _ := manager.snippet(true, folder)
			switch manager.name {
			case "lefthook":
				var parsed map[string]struct {
					Commands map[string]map[string]string `yaml:"commands"`
				}
				if err := yaml.Unmarshal([]byte(checkLines), &parsed); err != nil {
					t.Fatalf("lefthook check lines for %s are not valid YAML: %v\n%s", folder, err, checkLines)
				}
				command := parsed["pre-commit"].Commands["agnostic-ai-check"]
				if command["run"] != check {
					t.Errorf("lefthook check run for %s = %q, want %q", folder, command["run"], check)
				}
				if _, ok := command["root"]; ok {
					t.Errorf("lefthook check for %s still sets root:\n%s", folder, checkLines)
				}
				if err := yaml.Unmarshal([]byte(syncLines), &parsed); err != nil {
					t.Fatalf("lefthook sync lines for %s are not valid YAML: %v\n%s", folder, err, syncLines)
				}
				if got := parsed["post-merge"].Commands["agnostic-ai-sync"]["run"]; !strings.HasSuffix(got, sync) {
					t.Errorf("lefthook post-merge run for %s = %q", folder, got)
				}
			case "pre-commit":
				var parsed struct {
					Repos []struct {
						Hooks []struct {
							Entry string `yaml:"entry"`
						} `yaml:"hooks"`
					} `yaml:"repos"`
				}
				if err := yaml.Unmarshal([]byte(checkLines), &parsed); err != nil {
					t.Fatalf("pre-commit check lines for %s are not valid YAML: %v\n%s", folder, err, checkLines)
				}
				if got := parsed.Repos[0].Hooks[0].Entry; got != "sh -c '"+check+"'" {
					t.Errorf("pre-commit check entry for %s = %q", folder, got)
				}
				if err := yaml.Unmarshal([]byte(syncLines), &parsed); err != nil {
					t.Fatalf("pre-commit sync lines for %s are not valid YAML: %v\n%s", folder, err, syncLines)
				}
				if got := parsed.Repos[0].Hooks[0].Entry; !strings.HasSuffix(got, sync+"'") {
					t.Errorf("pre-commit sync entry for %s = %q", folder, got)
				}
			}
		}
	}
}

// managerCheckCommands returns the sh command each manager's check
// lines run before a commit, for the project in folder.
func managerCheckCommands(t *testing.T, folder string) map[string]string {
	t.Helper()
	commands := map[string]string{}
	for _, manager := range hookManagers {
		lines, _ := manager.snippet(false, folder)
		var pattern string
		switch manager.name {
		case "lefthook":
			pattern = `run: '([^\n]*)'$`
		case "husky":
			pattern = `# \.husky/pre-commit\n([^\n]*)$`
		default:
			pattern = `entry: sh -c '([^\n]*)'\n`
		}
		match := regexp.MustCompile(pattern).FindStringSubmatch(lines)
		if match == nil {
			t.Fatalf("no check command in the %s lines:\n%s", manager.name, lines)
		}
		commands[manager.name] = match[1]
	}
	return commands
}

// Every manager's check starts at the worktree root and enters the
// folder itself, so it can tell a folder that a branch replaced with a
// link to another checkout, and fails there with one line.
func TestInstallHook_ManagerCheckLinesStayInsideTheWorktree(t *testing.T) {
	bin, log := writingFakeAgnosticAI(t)
	root, project := subfolderProject(t, "app")
	testutil.Chdir(t, root)
	run := func(command string) (string, error) {
		cmd := exec.Command("sh", "-c", command)
		cmd.Dir = root
		cmd.Env = append(os.Environ(), "PATH="+bin+string(os.PathListSeparator)+os.Getenv("PATH"))
		out, err := cmd.CombinedOutput()
		return string(out), err
	}
	for name, command := range managerCheckCommands(t, "app") {
		if err := os.Remove(log); err != nil && !os.IsNotExist(err) {
			t.Fatal(err)
		}
		if out, err := run(command); err != nil {
			t.Errorf("%s check in the real folder: %v %q", name, err, out)
		}
		calls, _ := os.ReadFile(log)
		if want := "project --check --against index cwd=" + canonicalPath(t, project); strings.TrimSpace(string(calls)) != want {
			t.Errorf("%s calls = %q, want %q", name, calls, want)
		}
	}

	other := t.TempDir()
	if err := os.WriteFile(filepath.Join(other, "agnostic-ai.yaml"), []byte(hookTestConfig), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.RemoveAll(project); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(other, project); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	if err := os.Remove(log); err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	for name, command := range managerCheckCommands(t, "app") {
		out, err := run(command)
		if err == nil || !strings.Contains(out, "leads outside this worktree") || strings.Count(strings.TrimSpace(out), "\n") != 0 {
			t.Errorf("%s check with the link: want one line and a failure, got %v %q", name, err, out)
		}
		if _, statErr := os.Stat(filepath.Join(other, "synced-by-hook")); !os.IsNotExist(statErr) {
			t.Errorf("%s check ran in the other checkout: %v", name, statErr)
		}
	}
	if calls, _ := os.ReadFile(log); len(calls) != 0 {
		t.Errorf("agnostic-ai ran with the link in place: %s", calls)
	}
}

// writingFakeAgnosticAI is fakeAgnosticAI that also leaves a file in the
// folder it runs in, as a sync would.
func writingFakeAgnosticAI(t *testing.T) (bin, log string) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("the fake agnostic-ai is a sh script")
	}
	bin = t.TempDir()
	log = filepath.Join(t.TempDir(), "calls.log")
	fake := "#!/bin/sh\nif [ \"$2\" = --help ]; then exit 0; fi\n: > synced-by-hook\n" + `echo "$* cwd=$(pwd -P)" >> "` + log + "\"\nexit 0\n"
	if err := os.WriteFile(filepath.Join(bin, "agnostic-ai"), []byte(fake), 0o755); err != nil {
		t.Fatal(err)
	}
	return bin, log
}

// The hook enters the project folder by name. A branch that replaces the
// folder with a link to another checkout must not make the hooks sync or
// check that checkout.
func TestInstallHook_AFolderReplacedByALinkOutOfTheWorktreeIsNotSyncedOrChecked(t *testing.T) {
	bin, log := writingFakeAgnosticAI(t)
	root, project := subfolderProject(t, "app")
	other := t.TempDir()
	git(t, other, "init", "-q")
	if err := os.WriteFile(filepath.Join(other, "agnostic-ai.yaml"), []byte(hookTestConfig), 0o644); err != nil {
		t.Fatal(err)
	}
	// The branches come first: a hook installed now would run, with
	// whatever agnostic-ai the machine has, while the fixture is built.
	testutil.Chdir(t, root)
	git(t, root, "add", "-A")
	git(t, root, "commit", "-q", "--no-verify", "-m", "the nested project")
	nested := git(t, root, "rev-parse", "--abbrev-ref", "HEAD")
	git(t, root, "checkout", "-q", "-b", "linked")
	git(t, root, "rm", "-r", "-q", "app")
	if err := os.RemoveAll(project); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(other, project); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	git(t, root, "add", "app")
	git(t, root, "commit", "-q", "--no-verify", "-m", "app is a link to another checkout")
	git(t, root, "checkout", "-q", nested)
	testutil.Chdir(t, project)
	for _, args := range [][]string{nil, {"--post-checkout"}} {
		if out, err := runInstallHook(args...); err != nil {
			t.Fatalf("install-hook %v: %v %s", args, err, out)
		}
	}
	testutil.Chdir(t, root)
	untouched := func(step string) {
		t.Helper()
		if _, err := os.Stat(filepath.Join(other, "synced-by-hook")); !os.IsNotExist(err) {
			t.Fatalf("%s wrote into the other checkout: %v", step, err)
		}
		if calls, _ := os.ReadFile(log); strings.Contains(string(calls), "cwd="+canonicalPath(t, other)) {
			t.Fatalf("%s ran agnostic-ai in the other checkout: %s", step, calls)
		}
	}

	// A real branch switch: post-checkout runs with app a link out.
	out, err := runGitWithFakeCLI(t, root, bin, "checkout", "-q", "linked")
	if err != nil || strings.TrimSpace(out) != "" {
		t.Errorf("checkout of the branch with the link: %v %q", err, out)
	}
	if target, err := os.Readlink(project); err != nil || target != other {
		t.Fatalf("the fixture's app is not the link: %q %v", target, err)
	}
	untouched("post-checkout")
	hooks := filepath.Join(root, ".git", "hooks")
	for _, hook := range [][]string{{"post-merge", "0"}, {"post-rewrite", "rebase"}} {
		if out, err := runHookFile(t, root, bin, filepath.Join(hooks, hook[0]), hook[1:]...); err != nil || out != "" {
			t.Errorf("%s with the link: %v %q", hook[0], err, out)
		}
		untouched(hook[0])
	}
	out, err = runHookFile(t, root, bin, filepath.Join(hooks, "pre-commit"))
	if err == nil || !strings.Contains(out, "leads outside this worktree") || strings.Count(strings.TrimSpace(out), "\n") != 0 {
		t.Errorf("pre-commit with the link: want one line and a failure, got %v %q", err, out)
	}
	untouched("pre-commit")
	for name, command := range managerSyncCommands(t, "app") {
		cmd := exec.Command("sh", "-c", command)
		cmd.Dir = root
		cmd.Env = append(os.Environ(), "PATH="+bin+string(os.PathListSeparator)+os.Getenv("PATH"))
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Errorf("%s lines with the link: %v %s", name, err, out)
		}
		untouched(name + " lines")
	}
	if calls, _ := os.ReadFile(log); len(calls) != 0 {
		t.Errorf("agnostic-ai ran with the link in place: %s", calls)
	}

	// Back on the branch with the real folder the hook syncs it.
	if out, err := runGitWithFakeCLI(t, root, bin, "checkout", "-q", nested); err != nil {
		t.Fatalf("checkout back: %v %s", err, out)
	}
	calls, _ := os.ReadFile(log)
	if want := "project cwd=" + canonicalPath(t, project); strings.TrimSpace(string(calls)) != want {
		t.Errorf("calls after checking out the real folder = %q, want %q", calls, want)
	}
	if _, err := os.Stat(filepath.Join(project, "synced-by-hook")); err != nil {
		t.Errorf("the real folder was not synced: %v", err)
	}
}

// A hook moved from the root with --force, or written before the guard,
// still has the plain cd. Installing for the nested project adds the
// guard, in the block only.
func TestInstallHook_NestedInstallAddsTheWorktreeGuardToAnInstalledBlock(t *testing.T) {
	root, _ := subfolderProject(t, "app")
	hooks := filepath.Join(root, ".git", "hooks")
	preamble := "#!/bin/sh\n" + projectHookCd + "\n\n"
	nestedCheck := projectHook.forProject("app/", false)
	nestedSync := postMergeHook.forProject("app/", false)
	earlier := map[string]string{
		"pre-commit": preamble + strings.Replace(nestedCheck.text(), projectHookGuardedCd+"\n"+projectHookCheckGuard, projectHookCd, 1),
		"post-merge": preamble + strings.Replace(nestedSync.text(), projectHookGuardedCd+"\n"+projectHookSyncGuard, projectHookCd, 1),
	}
	for file, content := range earlier {
		if strings.Contains(content, "agnostic_ai_top") {
			t.Fatalf("fixture for %s already has the guard", file)
		}
		if err := os.WriteFile(filepath.Join(hooks, file), []byte(content), 0o755); err != nil {
			t.Fatal(err)
		}
	}

	for _, args := range [][]string{nil, {"--post-checkout"}} {
		if out, err := runInstallHook(args...); err != nil || !strings.Contains(out, "updated the checks in") {
			t.Fatalf("install-hook %v: %v %q", args, err, out)
		}
	}
	if got := readHook(t, filepath.Join(hooks, "pre-commit")); got != preamble+nestedCheck.text() {
		t.Errorf("pre-commit:\n%s\nwant:\n%s", got, preamble+nestedCheck.text())
	}
	if got := readHook(t, filepath.Join(hooks, "post-merge")); got != preamble+nestedSync.text() {
		t.Errorf("post-merge:\n%s\nwant:\n%s", got, preamble+nestedSync.text())
	}
	for _, args := range [][]string{nil, {"--post-checkout"}} {
		if out, err := runInstallHook(args...); err != nil || strings.Contains(out, "updated") {
			t.Errorf("rerun of install-hook %v changed the hooks again: %v %q", args, err, out)
		}
	}
}

// A project at the root keeps the hook main writes, byte for byte.
func TestInstallHook_RootProjectHookHasNoWorktreeGuard(t *testing.T) {
	dir := hookProjectRepo(t)
	if out, err := runInstallHook(); err != nil {
		t.Fatalf("install-hook: %v %s", err, out)
	}
	got := readHook(t, filepath.Join(dir, ".git", "hooks", "pre-commit"))
	if got != "#!/bin/sh\n"+projectHook.text() || strings.Contains(got, "agnostic_ai_top") {
		t.Errorf("the root hook changed:\n%s", got)
	}
}

// Moving core.hooksPath stops every hook in .git/hooks, not only the
// ones of the names being installed. A shared install for project B
// must not stop a hook of another name that checks or syncs project A.
func TestInstallHook_SharedDoesNotStopAnotherProjectsHookOfAnotherName(t *testing.T) {
	cases := map[string]struct {
		forA, forB []string
		stopped    string
	}{
		"local pre-commit for A, shared sync for B": {nil, []string{"--post-checkout", "--shared"}, "pre-commit"},
		"local sync for A, shared pre-commit for B": {[]string{"--post-checkout"}, []string{"--shared"}, "post-checkout"},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			root, _ := subfolderProject(t, "a")
			if out, err := runInstallHook(tc.forA...); err != nil {
				t.Fatalf("install-hook %v in a: %v %s", tc.forA, err, out)
			}
			active := filepath.Join(root, ".git", "hooks", tc.stopped)
			installed := readHook(t, active)
			b := filepath.Join(root, "b")
			if err := os.MkdirAll(b, 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(b, "agnostic-ai.yaml"), []byte(hookTestConfig), 0o644); err != nil {
				t.Fatal(err)
			}
			testutil.Chdir(t, b)

			_, err := runInstallHook(tc.forB...)
			if err == nil || !strings.Contains(err.Error(), "another project folder") || !strings.Contains(err.Error(), "--force") {
				t.Fatalf("install-hook %v in b: want the other folder refusal, got %v", tc.forB, err)
			}
			if !strings.Contains(err.Error(), filepath.Join("hooks", tc.stopped)+" is installed") {
				t.Errorf("the refusal does not name the %s hook: %v", tc.stopped, err)
			}
			if hooksPath, _ := exec.Command("git", "-C", root, "config", "core.hooksPath").Output(); len(hooksPath) != 0 {
				t.Errorf("core.hooksPath set despite the refusal: %s", hooksPath)
			}
			if _, err := os.Stat(filepath.Join(root, ".githooks")); !os.IsNotExist(err) {
				t.Errorf(".githooks written despite the refusal: %v", err)
			}
			if got := readHook(t, active); got != installed {
				t.Errorf("the hook for a changed:\n%s", got)
			}

			if out, err := runInstallHook(append(tc.forB, "--force")...); err != nil {
				t.Fatalf("install-hook %v --force: %v %s", tc.forB, err, out)
			}
			if got := git(t, root, "config", "core.hooksPath"); got != ".githooks" {
				t.Errorf("core.hooksPath = %q, want .githooks", got)
			}
		})
	}
}
