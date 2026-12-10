package cli

import (
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

// isolateGit points git at an empty user config, so a developer's
// core.hooksPath or commit signing cannot leak into a test. It returns
// the user config path.
func isolateGit(t *testing.T) string {
	t.Helper()
	cfg := filepath.Join(t.TempDir(), "gitconfig")
	if err := os.WriteFile(cfg, []byte("[user]\n\tname = test\n\temail = test@example.com\n[commit]\n\tgpgsign = false\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GIT_CONFIG_GLOBAL", cfg)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	return cfg
}

func git(t *testing.T, dir string, args ...string) string {
	t.Helper()
	out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).CombinedOutput()
	if err != nil {
		t.Fatalf("git %s: %v\n%s", strings.Join(args, " "), err, out)
	}
	return strings.TrimSpace(string(out))
}

func setupGitRepo(t *testing.T) string {
	t.Helper()
	isolateGit(t)
	dir := t.TempDir()
	git(t, dir, "init", "-q")
	return dir
}

func readHook(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read hook: %v", err)
	}
	return string(data)
}

func TestInstallHook_CreatesPreCommit(t *testing.T) {
	dir := setupGitRepo(t)

	var buf strings.Builder
	if err := installPreCommitHook(t.Context(), dir, false, &buf, io.Discard); err != nil {
		t.Fatalf("installPreCommitHook: %v", err)
	}

	got := readHook(t, filepath.Join(dir, ".git", "hooks", "pre-commit"))
	for _, want := range []string{"#!/bin/sh\n", "# agnostic-ai install-hook\n", "\"$agnostic_ai_bin\" project --check --against index || exit 1\n"} {
		if !strings.Contains(got, want) {
			t.Errorf("hook missing %q, got:\n%s", want, got)
		}
	}
}

func TestInstallHook_AppendsToExisting(t *testing.T) {
	for name, existing := range map[string]string{
		"plain":                 "#!/bin/sh\necho 'existing hook'\n",
		"env bash":              "#!/usr/bin/env bash\necho 'existing hook'\n",
		"redirecting exec":      "#!/bin/sh\nexec 1>&2\necho 'existing hook'\n",
		"exit in a branch":      "#!/bin/sh\nif false; then\n\texit 1\nfi\n",
		"comment names a check": "#!/bin/sh\n# we used to run agnostic-ai sync --check here\n",
	} {
		t.Run(name, func(t *testing.T) {
			dir := setupGitRepo(t)
			hookPath := filepath.Join(dir, ".git", "hooks", "pre-commit")
			if err := os.WriteFile(hookPath, []byte(existing), 0o755); err != nil {
				t.Fatal(err)
			}

			var out strings.Builder
			if err := installPreCommitHook(t.Context(), dir, false, &out, io.Discard); err != nil {
				t.Fatal(err)
			}

			got := readHook(t, hookPath)
			if !strings.HasPrefix(got, existing) || !strings.HasSuffix(got, projectHook.text()) {
				t.Errorf("want the checks appended after the existing content, got:\n%s", got)
			}
			if !strings.Contains(out.String(), "appended the checks to "+hookPath) {
				t.Errorf("want the append reported, got %q", out.String())
			}
		})
	}
}

func TestInstallHook_RefusesHooksThatNeverReachTheEnd(t *testing.T) {
	for name, existing := range map[string]string{
		"python":        "#!/usr/bin/env python3\nprint('hi')\n",
		"no shebang":    "echo hi\n",
		"exit 0":        "#!/bin/sh\necho hi\nexit 0\n",
		"pre-commit":    "#!/usr/bin/env bash\nif [ -x \"$PY\" ]; then\n    exec \"$PY\" -mpre_commit\nelse\n    exec pre-commit\nfi\n",
		"exec at start": "#!/bin/sh\nexec lefthook run pre-commit\n",
	} {
		t.Run(name, func(t *testing.T) {
			dir := setupGitRepo(t)
			hookPath := filepath.Join(dir, ".git", "hooks", "pre-commit")
			if err := os.WriteFile(hookPath, []byte(existing), 0o755); err != nil {
				t.Fatal(err)
			}

			err := installPreCommitHook(t.Context(), dir, false, io.Discard, io.Discard)
			if err == nil || !strings.Contains(err.Error(), "would never run") || !strings.Contains(err.Error(), projectHook.checks) {
				t.Fatalf("want a refusal naming the lines to add, got %v", err)
			}
			if got := readHook(t, hookPath); got != existing {
				t.Errorf("refused hook changed:\n%s", got)
			}
		})
	}
}

func TestInstallHook_Idempotent(t *testing.T) {
	dir := setupGitRepo(t)

	for i := range 3 {
		if err := installPreCommitHook(t.Context(), dir, false, io.Discard, io.Discard); err != nil {
			t.Fatalf("run %d: %v", i, err)
		}
	}

	got := readHook(t, filepath.Join(dir, ".git", "hooks", "pre-commit"))
	if count := strings.Count(got, "\"$agnostic_ai_bin\" project --check"); count != 1 {
		t.Errorf("expected 1 occurrence of sync --check, got %d:\n%s", count, got)
	}
}

// A hook an older version wrote checked the working tree, which passed
// a commit that left regenerated outputs unstaged (#1592). Installing
// again moves it to the staged state.
func TestInstallHook_UpdatesAHookFromAnOlderVersion(t *testing.T) {
	for _, old := range []string{"agnostic-ai sync --check", "# agnostic-ai install-hook\nagnostic-ai sync --check || exit 1"} {
		dir := setupGitRepo(t)
		hookPath := filepath.Join(dir, ".git", "hooks", "pre-commit")
		if err := os.WriteFile(hookPath, []byte("#!/bin/sh\n"+old+"\n"), 0o755); err != nil {
			t.Fatal(err)
		}

		var out strings.Builder
		if err := installPreCommitHook(t.Context(), dir, false, &out, io.Discard); err != nil {
			t.Fatal(err)
		}
		got := readHook(t, hookPath)
		if !strings.Contains(got, "\"$agnostic_ai_bin\" project --check --against index || exit 1\n") || strings.Count(got, "project --check") != 1 {
			t.Errorf("hook from an older version not updated:\n%s", got)
		}
		if !strings.Contains(out.String(), "updated the checks") {
			t.Errorf("want the update reported, got %q", out.String())
		}
	}
}

func TestInstallHook_Shared_CreatesGithooksDir(t *testing.T) {
	dir := setupGitRepo(t)

	if err := installPreCommitHook(t.Context(), dir, true, io.Discard, io.Discard); err != nil {
		t.Fatalf("shared install: %v", err)
	}

	got := readHook(t, filepath.Join(dir, ".githooks", "pre-commit"))
	if !strings.Contains(got, "\"$agnostic_ai_bin\" project --check") {
		t.Errorf("hook missing sync --check, got:\n%s", got)
	}
	if hooksPath := git(t, dir, "config", "core.hooksPath"); hooksPath != ".githooks" {
		t.Errorf("core.hooksPath = %q, want .githooks", hooksPath)
	}
}

func TestInstallHook_SharedFlag(t *testing.T) {
	dir := hookProjectRepo(t)

	if _, err := runInstallHook("--shared"); err != nil {
		t.Fatalf("install-hook --shared: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, ".githooks", "pre-commit")); err != nil {
		t.Errorf(".githooks/pre-commit not created: %v", err)
	}
	if hooksPath := git(t, dir, "config", "core.hooksPath"); hooksPath != ".githooks" {
		t.Errorf("core.hooksPath = %q, want .githooks", hooksPath)
	}
}

func TestInstallHook_Shared_WritesAtTheWorktreeRoot(t *testing.T) {
	dir := setupGitRepo(t)
	sub := filepath.Join(dir, "pkg", "inner")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}

	if err := installPreCommitHook(t.Context(), sub, true, io.Discard, io.Discard); err != nil {
		t.Fatalf("shared install from a subdirectory: %v", err)
	}

	if _, err := os.Stat(filepath.Join(dir, ".githooks", "pre-commit")); err != nil {
		t.Errorf("want the hook at the worktree root: %v", err)
	}
	if _, err := os.Stat(filepath.Join(sub, ".githooks")); !os.IsNotExist(err) {
		t.Errorf("wrote .githooks in the subdirectory: %v", err)
	}
	if hooksPath := git(t, dir, "config", "core.hooksPath"); hooksPath != ".githooks" {
		t.Errorf("core.hooksPath = %q, want .githooks", hooksPath)
	}
}

func TestInstallHook_Shared_RefusesAnotherHooksPath(t *testing.T) {
	dir := setupGitRepo(t)
	git(t, dir, "config", "core.hooksPath", ".husky")

	err := installPreCommitHook(t.Context(), dir, true, io.Discard, io.Discard)
	if err == nil || !strings.Contains(err.Error(), "core.hooksPath is already .husky (set in .git/config)") {
		t.Fatalf("want the hooksPath refusal, got %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, ".githooks")); !os.IsNotExist(err) {
		t.Errorf("refused install wrote .githooks: %v", err)
	}
	if hooksPath := git(t, dir, "config", "core.hooksPath"); hooksPath != ".husky" {
		t.Errorf("core.hooksPath = %q, want .husky kept", hooksPath)
	}
}

func TestInstallHook_Shared_WarnsAboutHooksThatStopRunning(t *testing.T) {
	dir := setupGitRepo(t)
	commitMsg := filepath.Join(dir, ".git", "hooks", "commit-msg")
	if err := os.WriteFile(commitMsg, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}

	var warn strings.Builder
	if err := installPreCommitHook(t.Context(), dir, true, io.Discard, &warn); err != nil {
		t.Fatal(err)
	}
	got := warn.String()
	// Git reports the long path where t.TempDir may hold an 8.3 short name (Windows).
	from := filepath.Join(filepath.Base(dir), ".git", "hooks") + ","
	if !strings.Contains(got, "git no longer runs these hooks") || !strings.Contains(got, from) || !strings.Contains(got, "\n  commit-msg\n") {
		t.Errorf("want a warning naming commit-msg on its own line under %s, got %q", from, got)
	}
	if strings.Contains(got, "install-hook") {
		t.Errorf("the warning names an install-hook command for a hook that is not ours: %q", got)
	}
	if strings.Contains(got, ".sample") {
		t.Errorf("warning lists sample hooks: %q", got)
	}

	warn.Reset()
	if err := installPreCommitHook(t.Context(), dir, true, io.Discard, &warn); err != nil {
		t.Fatal(err)
	}
	if warn.Len() != 0 {
		t.Errorf("rerun warns again: %q", warn.String())
	}
}

func TestInstallHook_Shared_OutsideGitWritesNothing(t *testing.T) {
	isolateGit(t)
	dir := t.TempDir()

	err := installPreCommitHook(t.Context(), dir, true, io.Discard, io.Discard)
	if err == nil || !strings.Contains(err.Error(), "is not inside a git work tree") {
		t.Fatalf("want the git refusal, got %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, ".githooks")); !os.IsNotExist(err) {
		t.Errorf("wrote .githooks outside git: %v", err)
	}
}

// hookProjectRepo is a git repository holding a project config, entered.
func hookProjectRepo(t *testing.T) string {
	t.Helper()
	dir := setupGitRepo(t)
	if err := os.WriteFile(filepath.Join(dir, "agnostic-ai.yaml"), []byte("version: 1\ntargets: [claude]\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	testutil.Chdir(t, dir)
	return dir
}

func TestInstallHook_RejectsPositionalArguments(t *testing.T) {
	dir := hookProjectRepo(t)

	for _, arg := range []string{"extra", "post-checkout"} {
		_, err := runInstallHook(arg)
		if err == nil || !strings.Contains(err.Error(), `unknown command "`+arg+`" for "agnostic-ai install-hook"`) {
			t.Errorf("install-hook %s: want the unknown command error, got %v", arg, err)
		}
	}
	for _, file := range []string{"pre-commit", "post-checkout"} {
		if _, err := os.Stat(filepath.Join(dir, ".git", "hooks", file)); !os.IsNotExist(err) {
			t.Errorf("wrote %s despite the error: %v", file, err)
		}
	}
}

func TestInstallHook_HelpIsWrappedAndPostCheckoutTakesNoValue(t *testing.T) {
	out, err := runInstallHook("--help")
	if err != nil {
		t.Fatal(err)
	}
	usage, _, _ := strings.Cut(out, "\nUsage:")
	if strings.Count(usage, "\n\n") < 4 {
		t.Errorf("the description is not split into paragraphs:\n%s", usage)
	}
	for _, line := range strings.Split(usage, "\n") {
		if len(line) > 100 {
			t.Errorf("description line longer than 100 columns: %q", line)
		}
	}
	for _, flag := range []string{"--post-checkout", "--shared", "--force"} {
		var found bool
		_, flags, _ := strings.Cut(out, "\nFlags:")
		for _, line := range strings.Split(flags, "\n") {
			fields := strings.Fields(line)
			if len(fields) < 2 || fields[0] != flag {
				continue
			}
			found = true
			if fields[1] != "Write" {
				t.Errorf("%s shows a value name: %q", flag, line)
			}
			if len(line) > 100 {
				t.Errorf("%s line longer than 100 columns: %q", flag, line)
			}
		}
		if !found {
			t.Errorf("no help line for %s:\n%s", flag, out)
		}
	}
}

func TestInstallHook_QuietPrintsNothingOnSuccess(t *testing.T) {
	dir := hookProjectRepo(t)
	prev := verbosity
	t.Cleanup(func() { verbosity = prev })

	for _, args := range [][]string{{"-q"}, {"-q"}, {"-q", "--post-checkout"}} {
		out, err := runInstallHook(args...)
		if err != nil {
			t.Fatalf("install-hook %v: %v", args, err)
		}
		if out != "" {
			t.Errorf("install-hook %v printed %q, want nothing", args, out)
		}
	}
	for _, file := range []string{"pre-commit", "post-checkout"} {
		if _, err := os.Stat(filepath.Join(dir, ".git", "hooks", file)); err != nil {
			t.Errorf("-q did not install %s: %v", file, err)
		}
	}
}

func TestInstallHook_QuietKeepsTheSharedWarning(t *testing.T) {
	dir := hookProjectRepo(t)
	prev := verbosity
	t.Cleanup(func() { verbosity = prev })
	if err := os.WriteFile(filepath.Join(dir, ".git", "hooks", "commit-msg"), []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}

	out, err := runInstallHook("-q", "--shared")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "warning: git no longer runs these hooks") || strings.Contains(out, "installed") {
		t.Errorf("want only the warning under -q, got %q", out)
	}
}

func TestWriteHookAt_LeavesTheHookExecutable(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("no execute bit on Windows")
	}
	for name, tc := range map[string]struct {
		existing string
		mode     os.FileMode
		want     hookWrite
		wantMode os.FileMode
	}{
		"appended":           {"#!/bin/sh\necho mine\n", 0o644, hookAppended, 0o755},
		"created over empty": {"", 0o644, hookCreated, 0o755},
		"unchanged":          {"#!/bin/sh\n" + projectHook.text(), 0o644, hookUnchanged, 0o755},
		"updated":            {"#!/bin/sh\nagnostic-ai sync --check\n", 0o600, hookUpdated, 0o700},
		"already executable": {"#!/bin/sh\necho mine\n", 0o700, hookAppended, 0o700},
	} {
		t.Run(name, func(t *testing.T) {
			dir := setupGitRepo(t)
			hooksDir := filepath.Join(dir, ".git", "hooks")
			path := filepath.Join(hooksDir, "pre-commit")
			if err := os.WriteFile(path, []byte(tc.existing), tc.mode); err != nil {
				t.Fatal(err)
			}
			if err := os.Chmod(path, tc.mode); err != nil {
				t.Fatal(err)
			}

			written, err := writeHookAt(hooksDir, projectHook)
			if err != nil {
				t.Fatal(err)
			}
			if written != tc.want {
				t.Errorf("written = %v, want %v", written, tc.want)
			}
			info, err := os.Stat(path)
			if err != nil {
				t.Fatal(err)
			}
			if info.Mode().Perm()&0o111 == 0 || info.Mode().Perm() != tc.wantMode {
				t.Errorf("mode = %v, want %v", info.Mode().Perm(), tc.wantMode)
			}
		})
	}
}

// A hook that is a link leading out of the repository names a file that
// is not this repository's. Nothing is written through it: not the
// lines, and not the mode.
func TestWriteHookAt_RefusesAHookLinkedOutOfTheRepositoryUntouched(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("no execute bit on Windows")
	}
	const mine = "#!/bin/sh\necho mine\n"
	for name, mode := range map[string]os.FileMode{"not executable": 0o644, "executable": 0o755} {
		t.Run(name, func(t *testing.T) {
			dir := setupGitRepo(t)
			outside := filepath.Join(t.TempDir(), "mine.sh")
			if err := os.WriteFile(outside, []byte(mine), mode); err != nil {
				t.Fatal(err)
			}
			hooksDir := filepath.Join(dir, ".git", "hooks")
			if err := os.Symlink(outside, filepath.Join(hooksDir, "pre-commit")); err != nil {
				t.Skipf("symlinks unavailable: %v", err)
			}

			_, err := writeHookAt(hooksDir, projectHook)
			if err == nil || !strings.Contains(err.Error(), "is a link") || !strings.Contains(err.Error(), projectHook.sentinel) {
				t.Fatalf("want a refusal naming the link and the lines to add, got %v", err)
			}
			if got := readHook(t, outside); got != mine {
				t.Errorf("wrote through the link:\n%s", got)
			}
			info, statErr := os.Stat(outside)
			if statErr != nil {
				t.Fatal(statErr)
			}
			if info.Mode().Perm() != mode {
				t.Errorf("mode = %v, want %v kept", info.Mode().Perm(), mode)
			}
		})
	}
}

// --post-checkout writes three hooks. A refusal for the last one comes
// before the first is written.
func TestInstallHookPostCheckout_ChecksEveryHookBeforeWritingOne(t *testing.T) {
	const mine = "#!/bin/sh\necho mine\n"
	dir := hookProjectRepo(t)
	outside := filepath.Join(t.TempDir(), "mine.sh")
	if err := os.WriteFile(outside, []byte(mine), 0o755); err != nil {
		t.Fatal(err)
	}
	hooksDir := filepath.Join(dir, ".git", "hooks")
	if err := os.Symlink(outside, filepath.Join(hooksDir, "post-rewrite")); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}

	if _, err := runInstallHook("--post-checkout"); err == nil || !strings.Contains(err.Error(), "is a link") {
		t.Fatalf("want the link refusal, got %v", err)
	}
	for _, file := range []string{"post-checkout", "post-merge"} {
		if _, err := os.Stat(filepath.Join(hooksDir, file)); !os.IsNotExist(err) {
			t.Errorf("wrote %s before the refusal: %v", file, err)
		}
	}
	if got := readHook(t, outside); got != mine {
		t.Errorf("wrote through the link:\n%s", got)
	}
}

// A shared hooks folder that is a link leading out of the repository is
// refused before core.hooksPath changes.
func TestInstallHook_SharedRefusesAHooksFolderLinkedOutOfTheRepository(t *testing.T) {
	dir := hookProjectRepo(t)
	outside := t.TempDir()
	if err := os.Symlink(outside, filepath.Join(dir, ".githooks")); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}

	if _, err := runInstallHook("--shared"); err == nil || !strings.Contains(err.Error(), "is a link") {
		t.Fatalf("want the link refusal, got %v", err)
	}
	if entries, err := os.ReadDir(outside); err != nil || len(entries) != 0 {
		t.Errorf("wrote outside the repository: %v %v", entries, err)
	}
	if hooksPath, _ := exec.Command("git", "-C", dir, "config", "core.hooksPath").Output(); len(hooksPath) != 0 {
		t.Errorf("set core.hooksPath despite the refusal: %s", hooksPath)
	}
}

func TestWriteHookAt_MakesAHookLinkedInsideTheHooksFolderExecutable(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("no execute bit on Windows")
	}
	dir := setupGitRepo(t)
	hooksDir := filepath.Join(dir, ".git", "hooks")
	target := filepath.Join(hooksDir, "shared.sh")
	if err := os.WriteFile(target, []byte("#!/bin/sh\necho mine\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("shared.sh", filepath.Join(hooksDir, "pre-commit")); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}

	if _, err := writeHookAt(hooksDir, projectHook); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(target)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o755 {
		t.Errorf("mode = %v, want 0755", info.Mode().Perm())
	}
}

func TestInstallHook_SharedOutputUsesRelativePathsAndOneHookPerLine(t *testing.T) {
	dir := hookProjectRepo(t)
	if out, err := runInstallHook("--post-checkout"); err != nil {
		t.Fatalf("install-hook --post-checkout: %v %s", err, out)
	}

	out, err := runInstallHook("--shared")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out, filepath.Base(dir)) {
		t.Errorf("the output holds an absolute path: %q", out)
	}
	for _, want := range []string{
		"✓ installed " + filepath.Join(".githooks", "pre-commit") + " (core.hooksPath → .githooks)\n",
		"warning: git no longer runs these hooks from " + filepath.Join(".git", "hooks") + ", since core.hooksPath is now .githooks:\n",
		"\n  post-checkout\n",
		"\n  post-merge\n",
		"\n  post-rewrite\n",
		"copy the ones you still need into .githooks\n",
		"run agnostic-ai install-hook --post-checkout --shared\n",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("output missing %q, got:\n%s", want, out)
		}
	}

	out, err = runInstallHook("--post-checkout", "--shared")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out, "warning") || strings.Count(out, "✓ installed .githooks") != 3 {
		t.Errorf("want three relative installs and no warning, got:\n%s", out)
	}
	out, err = runInstallHook("--post-checkout", "--shared")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Count(out, "already installed (core.hooksPath") != 3 || strings.Contains(out, "runs the checks") {
		t.Errorf("want a sync hook reported as already installed, got:\n%s", out)
	}
	if out, err := runInstallHook("--shared"); err != nil || !strings.Contains(out, "pre-commit already runs the checks") {
		t.Errorf("pre-commit rerun: %v %q", err, out)
	}
}

func TestInstallHook_SharedSyncInstallNamesTheStoppedPreCommitCheck(t *testing.T) {
	hookProjectRepo(t)
	if out, err := runInstallHook(); err != nil {
		t.Fatalf("install-hook: %v %s", err, out)
	}

	out, err := runInstallHook("--post-checkout", "--shared")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "\n  pre-commit\n") || !strings.Contains(out, "run agnostic-ai install-hook --shared\n") || strings.Contains(out, "--post-checkout --shared") {
		t.Errorf("want the pre-commit next step only, got:\n%s", out)
	}
}

func TestInstallHook_SharedFromASubfolderPrintsARelativePath(t *testing.T) {
	root := hookProjectRepo(t)
	src := filepath.Join(root, "src")
	if err := os.MkdirAll(src, 0o755); err != nil {
		t.Fatal(err)
	}
	testutil.Chdir(t, src)

	out, err := runInstallHook("--shared")
	if err != nil {
		t.Fatal(err)
	}
	if want := "✓ installed " + filepath.Join("..", ".githooks", "pre-commit") + " (core.hooksPath"; !strings.Contains(out, want) {
		t.Errorf("want %q, got %q", want, out)
	}
}

func TestInstallHook_HelpSaysHowToUndoAnInstall(t *testing.T) {
	out, err := runInstallHook("--help")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"To undo an install", projectHook.sentinel, "git config --unset core.hooksPath"} {
		if !strings.Contains(out, want) {
			t.Errorf("help missing %q:\n%s", want, out)
		}
	}
	for _, block := range append([]hookBlock{projectHook, userLevelHook}, syncHookBlocks...) {
		if !strings.HasPrefix(block.sentinel, projectHook.sentinel) {
			t.Errorf("the comment the help names does not start the %s block: %q", block.file, block.sentinel)
		}
	}
}

// A hook in .git/hooks that is a link to a script tracked in the
// worktree stays inside the repository, so the lines go into the script.
func TestWriteHookAt_FollowsAHookLinkedIntoTheWorktree(t *testing.T) {
	dir := setupGitRepo(t)
	if err := os.MkdirAll(filepath.Join(dir, "scripts"), 0o755); err != nil {
		t.Fatal(err)
	}
	script := filepath.Join(dir, "scripts", "pre-commit")
	if err := os.WriteFile(script, []byte("#!/bin/sh\necho mine\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	hooksDir := filepath.Join(dir, ".git", "hooks")
	if err := os.Symlink(filepath.Join("..", "..", "scripts", "pre-commit"), filepath.Join(hooksDir, "pre-commit")); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}

	written, err := writeHookAt(hooksDir, projectHook)
	if err != nil || written != hookAppended {
		t.Fatalf("writeHookAt = %v, %v, want an append", written, err)
	}
	if got := readHook(t, script); got != "#!/bin/sh\necho mine\n\n"+projectHook.text() {
		t.Errorf("script:\n%s", got)
	}
}

func TestWriteHookAt_KeepsTheHookWhenTheWriteFails(t *testing.T) {
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("needs permission checks")
	}
	const mine = "#!/bin/sh\necho mine\n"
	for name, tc := range map[string]struct {
		hookMode, dirMode os.FileMode
	}{
		"read-only hooks folder": {0o755, 0o555},
	} {
		t.Run(name, func(t *testing.T) {
			dir := setupGitRepo(t)
			hooksDir := filepath.Join(dir, ".git", "hooks")
			path := filepath.Join(hooksDir, "pre-commit")
			if err := os.WriteFile(path, []byte(mine), 0o644); err != nil {
				t.Fatal(err)
			}
			if err := os.Chmod(path, tc.hookMode); err != nil {
				t.Fatal(err)
			}
			if err := os.Chmod(hooksDir, tc.dirMode); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = os.Chmod(hooksDir, 0o755) })

			if _, err := writeHookAt(hooksDir, projectHook); err == nil {
				t.Fatal("want an error")
			} else if strings.Count(err.Error(), path) != 1 {
				t.Errorf("want the path named once, got %v", err)
			}
			if got := readHook(t, path); got != mine {
				t.Errorf("hook changed:\n%s", got)
			}
			info, err := os.Stat(path)
			if err != nil {
				t.Fatal(err)
			}
			if info.Mode().Perm() != tc.hookMode {
				t.Errorf("mode = %v, want %v", info.Mode().Perm(), tc.hookMode)
			}
			entries, err := os.ReadDir(hooksDir)
			if err != nil {
				t.Fatal(err)
			}
			for _, e := range entries {
				if strings.HasSuffix(e.Name(), ".tmp") {
					t.Errorf("left %s behind", e.Name())
				}
			}
		})
	}
}

func TestWriteHookAt_AppendsThroughALinkInsideTheRepository(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("no execute bit on Windows")
	}
	dir := setupGitRepo(t)
	hooksDir := filepath.Join(dir, ".git", "hooks")
	target := filepath.Join(dir, "scripts", "pre-commit.sh")
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(target, []byte("#!/bin/sh\necho mine\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(hooksDir, "pre-commit")
	if err := os.Symlink(filepath.Join("..", "..", "scripts", "pre-commit.sh"), link); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}

	if _, err := writeHookAt(hooksDir, projectHook); err != nil {
		t.Fatal(err)
	}
	info, err := os.Lstat(link)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode()&os.ModeSymlink == 0 {
		t.Error("the hook is no longer a link")
	}
	if got := readHook(t, target); !strings.Contains(got, "echo mine") || !strings.Contains(got, projectHook.sentinel) {
		t.Errorf("linked file lacks the old lines or the block:\n%s", got)
	}
}

func TestWriteHookAt_LeavesTheOtherNameOfAHardLinkedHookAlone(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("no execute bit on Windows")
	}
	const mine = "#!/bin/sh\necho mine\n"
	dir := setupGitRepo(t)
	hooksDir := filepath.Join(dir, ".git", "hooks")
	script := filepath.Join(dir, "pc.sh")
	if err := os.WriteFile(script, []byte(mine), 0o755); err != nil {
		t.Fatal(err)
	}
	hook := filepath.Join(hooksDir, "pre-commit")
	if err := os.Link(script, hook); err != nil {
		t.Skipf("hard links unavailable: %v", err)
	}

	if _, err := writeHookAt(hooksDir, projectHook); err != nil {
		t.Fatal(err)
	}
	if got := readHook(t, script); got != mine {
		t.Errorf("the other name changed:\n%s", got)
	}
	if got := readHook(t, hook); !strings.Contains(got, "echo mine") || !strings.Contains(got, projectHook.sentinel) {
		t.Errorf("hook lacks the old lines or the block:\n%s", got)
	}
}
