package cli

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/adapters"
	"github.com/chemaclass/agnostic-ai/internal/errs"
	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

func TestProject_PrefersLocalAndCheckNeverInstalls(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX launcher fixture")
	}
	dir := budgetProject(t, "requires: '0.82.0'\ntargets: [codex]\n")
	writeFile(t, filepath.Join(dir, "package.json"), `{"devDependencies":{"agnostic-ai":"^0.82.0"},"packageManager":"pnpm@10.0.0"}`)
	log := filepath.Join(dir, "calls")
	local := filepath.Join(dir, "node_modules", ".bin", "agnostic-ai")
	writeFile(t, local, "#!/bin/sh\nif [ \"$1\" = --version ]; then echo 'agnostic-ai version 0.82.0'; elif [ \"$2\" = --help ]; then exit 0; else printf '%s\\n' \"$*\" >> '"+log+"'; fi\n")
	if err := os.Chmod(local, 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := runCLI(t, "project", "--check"); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(log)
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != "sync --check\n" {
		t.Errorf("local calls: %s", data)
	}
	writeFile(t, filepath.Join(dir, "agnostic-ai.yaml"), "version: 1\nrequires: '0.83.0'\ntargets: [codex]\n")
	_, err = runCLI(t, "project", "--check")
	if err == nil || !strings.Contains(err.Error(), "0.82.0") || !strings.Contains(err.Error(), "0.83.0") || !strings.Contains(err.Error(), "project --bootstrap") {
		t.Errorf("mismatch: %v", err)
	}
	data, err = os.ReadFile(log)
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != "sync --check\n" {
		t.Errorf("check mutated calls: %s", data)
	}
}

func TestProject_InstallUsesFrozenManagerContract(t *testing.T) {
	for _, tc := range []struct{ manager, lock, want string }{
		{"pnpm@10.0.0", "pnpm-lock.yaml", "install --frozen-lockfile"},
		{"npm@11.0.0", "package-lock.json", "ci"},
		{"", "pnpm-lock.yaml", "install --frozen-lockfile"},
	} {
		t.Run(tc.manager+tc.lock, func(t *testing.T) {
			dir := t.TempDir()
			writeFile(t, filepath.Join(dir, tc.lock), "fixture")
			command, err := projectInstallCommand(dir, projectPackage{PackageManager: tc.manager, DevDependencies: map[string]string{"agnostic-ai": "0.82.0"}})
			if err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(strings.Join(command.Args, " "), tc.want) {
				t.Errorf("install command: %v", command.Args)
			}
		})
	}
	if _, err := projectInstallCommand(t.TempDir(), projectPackage{DevDependencies: map[string]string{"agnostic-ai": "0.82.0"}}); err == nil {
		t.Error("bootstrap without lockfile accepted")
	}
}

func TestProjectMemory_UsesNativeHostDirectoryForVersionContract(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX local launcher fixture")
	}
	for target, variable := range hookProjectDirEnv {
		t.Run(target, func(t *testing.T) {
			project := budgetProject(t, "requires: '0.83.0'\ntargets: ["+target+"]\n")
			local := filepath.Join(project, "node_modules", ".bin", "agnostic-ai")
			writeFile(t, local, "#!/bin/sh\necho 'agnostic-ai version 0.82.0'\n")
			if err := os.Chmod(local, 0o755); err != nil {
				t.Fatal(err)
			}
			t.Setenv(variable, project)
			t.Setenv(adapters.HookTargetEnv, "")
			t.Setenv("PATH", t.TempDir())
			testutil.Chdir(t, t.TempDir())
			_, err := runCLI(t, "project", "--", "hook", "memory", "--target="+target)
			if err == nil || !strings.Contains(err.Error(), "0.82.0") || !strings.Contains(err.Error(), "0.83.0") {
				t.Fatalf("host project contract was not checked: %v", err)
			}
		})
	}
}

func TestProjectMemory_UsesConfiglessGitRootFromNestedDirectory(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX local launcher fixture")
	}
	project := setupGitRepo(t)
	local := filepath.Join(project, "node_modules", ".bin", "agnostic-ai")
	writeFile(t, local, "#!/bin/sh\nif [ \"$1\" = --version ]; then echo 'agnostic-ai version 0.82.0'; else printf '%s\\n' \"$*\"; fi\n")
	if err := os.Chmod(local, 0o755); err != nil {
		t.Fatal(err)
	}
	child := filepath.Join(project, "src")
	if err := os.Mkdir(child, 0o755); err != nil {
		t.Fatal(err)
	}
	testutil.Chdir(t, child)
	silence(t)
	for _, variable := range hookProjectDirEnv {
		t.Setenv(variable, "")
	}
	got, err := runCLI(t, "project", "--", "hook", "memory", "-t", "codex")
	if err != nil || !strings.Contains(got, "hook memory -t codex") {
		t.Fatalf("configless local binary was not used: output=%q error=%v", got, err)
	}
}

// projectFakeBinary installs a project binary that answers the version
// and capability probes, then runs body for any other call.
func projectFakeBinary(t *testing.T, root, body string) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("POSIX launcher fixture")
	}
	local := filepath.Join(root, "node_modules", ".bin", "agnostic-ai")
	writeFile(t, local, "#!/bin/sh\nif [ \"$1\" = --version ]; then echo 'agnostic-ai version 0.82.0'; exit 0; fi\n"+
		"if [ \"$1\" = project ] && [ \"$2\" = --help ]; then exit 0; fi\n"+body+"\n")
	if err := os.Chmod(local, 0o755); err != nil {
		t.Fatal(err)
	}
}

func TestProject_ChildFailureIsNotReportedTwice(t *testing.T) {
	dir := budgetProject(t, "targets: [codex]\n")
	projectFakeBinary(t, dir, "echo boom >&2\nexit 3")
	out, err := runCLI(t, "project", "--check")
	if err == nil {
		t.Fatal("a failing project binary passed")
	}
	if !strings.Contains(out, "boom") || strings.Contains(out, "exit status") {
		t.Errorf("output: %q", out)
	}
	var exit interface{ ExitCode() int }
	if !errors.As(err, &exit) || exit.ExitCode() != 3 {
		t.Errorf("exit code was not passed through: %v", err)
	}
	if text := ErrorText(err); text != "" {
		t.Errorf("the parent adds a line after the child's report: %q", text)
	}
}

func TestProject_StartFailureKeepsItsMessage(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "agnostic-ai")
	err := projectChildError(missing, exec.Command(missing).Run())
	if err == nil || !strings.Contains(ErrorText(err), "project binary "+missing) {
		t.Errorf("a binary that cannot start lost its message: %v", err)
	}
}

// A launcher or shell passes on a signal as an exit code above 128 and
// prints nothing, so the parent keeps its line for those codes.
func TestProject_SignalExitCodeKeepsItsMessage(t *testing.T) {
	dir := budgetProject(t, "targets: [codex]\n")
	projectFakeBinary(t, dir, "exit 137")
	_, err := runCLI(t, "project", "--check")
	if err == nil || !strings.Contains(ErrorText(err), "project binary ") || !strings.Contains(ErrorText(err), "exit status 137") {
		t.Fatalf("a binary that failed without a word got no message: %v", err)
	}
	var exit interface{ ExitCode() int }
	if !errors.As(err, &exit) || exit.ExitCode() != 137 {
		t.Errorf("exit code was not passed through: %v", err)
	}
}

func TestProject_ForwardsCommandWithoutDash(t *testing.T) {
	dir := budgetProject(t, "targets: [codex]\n")
	log := filepath.Join(dir, "calls")
	projectFakeBinary(t, dir, "printf '%s\\n' \"$*\" >> '"+log+"'")
	if _, err := runCLI(t, "project", "sync"); err != nil {
		t.Fatal(err)
	}
	if _, err := runCLI(t, "project", "sync", "--", "--check"); err != nil {
		t.Fatal(err)
	}
	if got := readFile(t, log); got != "sync\nsync --check\n" {
		t.Errorf("calls: %q", got)
	}
	// --check before -- is project's own flag, so it never reaches the child.
	_, err := runCLI(t, "project", "--check", "extra")
	if err == nil || !strings.Contains(err.Error(), "cannot be combined with --check or --bootstrap") {
		t.Errorf("project --check extra: %v", err)
	}
}

func TestProject_PassesVerbosityToChild(t *testing.T) {
	for _, tc := range []struct {
		args []string
		want string
	}{
		{[]string{"project"}, "sync --keep-edits --quiet"},
		{[]string{"project", "-q"}, "sync --keep-edits --quiet"},
		{[]string{"project", "-v"}, "-v sync --keep-edits"},
		{[]string{"project", "-vv"}, "--verbose=2 sync --keep-edits"},
		{[]string{"project", "--verbose=1000000"}, "--verbose=1000000 sync --keep-edits"},
		{[]string{"project", "--check"}, "sync --check"},
		{[]string{"project", "--check", "-q"}, "sync --check"},
		{[]string{"project", "--check", "-v"}, "-v sync --check"},
		{[]string{"project", "-q", "--", "doctor", "--", "x"}, "-q doctor -- x"},
		{[]string{"project", "-v", "--", "doctor"}, "-v doctor"},
		{[]string{"project", "--", "doctor"}, "doctor"},
	} {
		t.Run(strings.Join(tc.args, " "), func(t *testing.T) {
			dir := budgetProject(t, "targets: [codex]\n")
			log := filepath.Join(dir, "calls")
			projectFakeBinary(t, dir, "printf '%s\\n' \"$*\" >> '"+log+"'")
			if _, err := runCLI(t, tc.args...); err != nil {
				t.Fatal(err)
			}
			if got := readFile(t, log); got != tc.want+"\n" {
				t.Errorf("child arguments: got %q, want %q", got, tc.want)
			}
		})
	}
}

func TestProject_AgainstWithoutConfigNamesTheRepository(t *testing.T) {
	repo := setupGitRepo(t)
	writeFile(t, filepath.Join(repo, "README.md"), "fixture\n")
	git(t, repo, "add", "README.md")
	git(t, repo, "commit", "-q", "-m", "init")
	nested := filepath.Join(repo, "src")
	if err := os.Mkdir(nested, 0o755); err != nil {
		t.Fatal(err)
	}
	silence(t)
	for _, tc := range []struct{ name, dir, ref, want string }{
		{"index", repo, againstIndex, "not staged"},
		{"HEAD", repo, againstHEAD, "not committed"},
		{"nested folder", nested, againstIndex, "not staged"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			testutil.Chdir(t, tc.dir)
			_, err := runCLI(t, "project", "--check", "--against", tc.ref)
			if err == nil {
				t.Fatal("a repository without a config passed")
			}
			text := ErrorText(err)
			if !strings.Contains(text, canonicalDir(repo)+" at "+tc.ref) || strings.Contains(text, "agnostic-ai-against-") || !strings.Contains(text, tc.want) {
				t.Errorf("error: %s", text)
			}
			if errs.CodeOf(err) != errs.CodeConfigMissing {
				t.Errorf("code: %q", errs.CodeOf(err))
			}
		})
	}
}

// worktreeWithoutConfig returns a checkout with a config and a linked
// worktree inside it, on a branch from before the config.
func worktreeWithoutConfig(t *testing.T) (outer, linked string) {
	t.Helper()
	outer = setupGitRepo(t)
	writeFile(t, filepath.Join(outer, "README.md"), "fixture\n")
	git(t, outer, "add", "README.md")
	git(t, outer, "commit", "-q", "-m", "no config")
	git(t, outer, "branch", "old")
	writeFile(t, filepath.Join(outer, "agnostic-ai.yaml"), "version: 1\ntargets: [codex]\nbuiltins: []\n")
	git(t, outer, "add", "agnostic-ai.yaml")
	git(t, outer, "commit", "-q", "-m", "config")
	linked = filepath.Join(outer, ".wt", "old")
	git(t, outer, "worktree", "add", "-q", linked, "old")
	return outer, linked
}

func TestProject_LinkedWorktreeWithoutConfigDoesNotUseTheOuterCheckout(t *testing.T) {
	outer, linked := worktreeWithoutConfig(t)
	synced := filepath.Join(outer, "AGENTS.md")
	if runtime.GOOS != "windows" {
		projectFakeBinary(t, outer, "echo synced > '"+synced+"'")
	}
	deep := filepath.Join(linked, "sub", "deep")
	if err := os.MkdirAll(deep, 0o755); err != nil {
		t.Fatal(err)
	}
	silence(t)
	for _, variable := range hookProjectDirEnv {
		t.Setenv(variable, "")
	}
	for _, tc := range []struct{ name, cwd, target, hostDir string }{
		{"worktree", linked, "", ""},
		{"worktree subfolder", deep, "", ""},
		{"host project directory", t.TempDir(), "cursor", linked},
	} {
		for _, args := range [][]string{{"project"}, {"project", "--bootstrap"}} {
			t.Run(tc.name+"/"+strings.Join(args, " "), func(t *testing.T) {
				testutil.Chdir(t, tc.cwd)
				t.Setenv(adapters.HookTargetEnv, tc.target)
				if tc.target != "" {
					t.Setenv(hookProjectDirEnv[tc.target], tc.hostDir)
				}
				_, err := runCLI(t, args...)
				if _, statErr := os.Stat(synced); !os.IsNotExist(statErr) {
					t.Errorf("outer checkout was synced: %v", statErr)
					_ = os.Remove(synced)
				}
				if errs.CodeOf(err) != errs.CodeConfigMissing {
					t.Fatalf("want a missing config error, got %v", err)
				}
				text := ErrorText(err)
				if !strings.Contains(text, filepath.Join(".wt", "old")+"\n") {
					t.Errorf("error does not name the worktree: %s", text)
				}
				if strings.Contains(text, "inside the agnostic-ai project") {
					t.Errorf("error sends the user to the outer checkout: %s", text)
				}
			})
		}
	}
}

func TestProject_ConfigSearchDoesNotLeaveTheStartingCheckout(t *testing.T) {
	const config = "version: 1\ntargets: [codex]\nbuiltins: []\n"
	type layout struct{ start, want, configDir string }
	for _, tc := range []struct {
		name    string
		outGit  bool
		build   func(t *testing.T, base string) layout
		refused bool
	}{
		{"nested clone", true, func(t *testing.T, base string) layout {
			t.Helper()
			outer := initRepo(t, filepath.Join(base, "a"))
			writeFile(t, filepath.Join(outer, "agnostic-ai.yaml"), config)
			lib := initRepo(t, filepath.Join(outer, "vendor", "lib"))
			return layout{mustMkdir(t, filepath.Join(lib, "src")), lib, outer}
		}, true},
		{"submodule", true, func(t *testing.T, base string) layout {
			t.Helper()
			outer := initRepo(t, filepath.Join(base, "a"))
			writeFile(t, filepath.Join(outer, "agnostic-ai.yaml"), config)
			lib := mustMkdir(t, filepath.Join(outer, "vendor", "lib"))
			writeFile(t, filepath.Join(lib, ".git"), "gitdir: ../../.git/modules/lib\n")
			return layout{mustMkdir(t, filepath.Join(lib, "src")), lib, outer}
		}, true},
		{"config in a subfolder of the outer checkout", true, func(t *testing.T, base string) layout {
			t.Helper()
			outer := initRepo(t, filepath.Join(base, "a"))
			app := mustMkdir(t, filepath.Join(outer, "app"))
			writeFile(t, filepath.Join(app, "agnostic-ai.yaml"), config)
			nested := initRepo(t, filepath.Join(app, "x"))
			return layout{nested, nested, app}
		}, true},
		{"workspace outside Git", false, func(t *testing.T, base string) layout {
			t.Helper()
			ws := mustMkdir(t, filepath.Join(base, "ws"))
			writeFile(t, filepath.Join(ws, "agnostic-ai.yaml"), config)
			repo := initRepo(t, filepath.Join(ws, "repo-a"))
			return layout{mustMkdir(t, filepath.Join(repo, "src")), ws, ws}
		}, false},
		{"workspace inside another checkout", true, func(t *testing.T, base string) layout {
			t.Helper()
			home := initRepo(t, filepath.Join(base, "home"))
			ws := mustMkdir(t, filepath.Join(home, "ws"))
			writeFile(t, filepath.Join(ws, "agnostic-ai.yaml"), config)
			repo := initRepo(t, filepath.Join(ws, "repo-a"))
			return layout{mustMkdir(t, filepath.Join(repo, "src")), repo, ws}
		}, true},
		{"monorepo subfolder", true, func(t *testing.T, base string) layout {
			t.Helper()
			repo := initRepo(t, filepath.Join(base, "repo"))
			writeFile(t, filepath.Join(repo, "agnostic-ai.yaml"), config)
			return layout{mustMkdir(t, filepath.Join(repo, "src", "pkg")), repo, repo}
		}, false},
		{"nested project with its own config", true, func(t *testing.T, base string) layout {
			t.Helper()
			outer := initRepo(t, filepath.Join(base, "a"))
			writeFile(t, filepath.Join(outer, "agnostic-ai.yaml"), config)
			inner := initRepo(t, filepath.Join(outer, "inner"))
			writeFile(t, filepath.Join(inner, "agnostic-ai.yaml"), config)
			return layout{mustMkdir(t, filepath.Join(inner, "src")), inner, inner}
		}, false},
		{"no Git", false, func(t *testing.T, base string) layout {
			t.Helper()
			p := mustMkdir(t, filepath.Join(base, "p"))
			writeFile(t, filepath.Join(p, "agnostic-ai.yaml"), config)
			return layout{mustMkdir(t, filepath.Join(p, "x", "y")), p, p}
		}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			base := t.TempDir()
			if !tc.outGit && inGitCheckout(base) {
				t.Skip("the temporary folder is inside a Git checkout, so a config there counts as in Git")
			}
			isolateGit(t)
			silence(t)
			t.Setenv(adapters.HookTargetEnv, "")
			l := tc.build(t, base)
			synced := filepath.Join(l.configDir, "synced")
			if runtime.GOOS != "windows" {
				projectFakeBinary(t, l.configDir, "echo synced > '"+synced+"'")
			}
			testutil.Chdir(t, l.start)
			if got, err := projectRoot(); err != nil || canonicalDir(got) != canonicalDir(l.want) {
				t.Errorf("project root: got %s %v, want %s", got, err, l.want)
			}
			if runtime.GOOS == "windows" && !tc.refused {
				return
			}
			_, err := runCLI(t, "project")
			_, statErr := os.Stat(synced)
			if tc.refused {
				if statErr == nil {
					t.Errorf("synced %s from %s", l.configDir, l.start)
				}
				if errs.CodeOf(err) != errs.CodeConfigMissing || !strings.Contains(ErrorText(err), l.want+"\n") {
					t.Errorf("want a missing config error naming %s, got %v", l.want, err)
				}
				return
			}
			if err != nil || statErr != nil {
				t.Errorf("want a sync in %s, got %v, marker %v", l.configDir, err, statErr)
			}
		})
	}
}

func TestProjectRoot_FindsCheckoutConfigFromHostProjectDirectory(t *testing.T) {
	repo := setupGitRepo(t)
	writeFile(t, filepath.Join(repo, "agnostic-ai.yaml"), "version: 1\ntargets: [cursor]\n")
	child := mustMkdir(t, filepath.Join(repo, "src"))
	testutil.Chdir(t, t.TempDir())
	t.Setenv(adapters.HookTargetEnv, "cursor")
	for _, dir := range []string{repo, child} {
		t.Setenv(hookProjectDirEnv["cursor"], dir)
		got, err := projectRoot()
		if err != nil {
			t.Fatal(err)
		}
		if canonicalDir(got) != canonicalDir(repo) {
			t.Errorf("project root from %s: got %s, want %s", dir, got, repo)
		}
	}
}

func initRepo(t *testing.T, dir string) string {
	t.Helper()
	mustMkdir(t, dir)
	git(t, dir, "init", "-q")
	return dir
}

func TestProject_HelpIsWrappedAndExamplesAreCommented(t *testing.T) {
	out, err := runCLI(t, "project", "--help")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(out, "Run the agnostic-ai version this project pins") {
		t.Errorf("help does not start with the purpose: %q", out)
	}
	// The global flags belong to the root command.
	local, _, _ := strings.Cut(out, "Global Flags:")
	for _, line := range strings.Split(local, "\n") {
		if len(line) > 100 {
			t.Errorf("line over 100 columns: %q", line)
		}
	}
	_, examples, _ := strings.Cut(local, "Examples:")
	examples, _, _ = strings.Cut(examples, "Flags:")
	previous, commands := "", 0
	for _, line := range strings.Split(examples, "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "agnostic-ai ") {
			commands++
			if !strings.HasPrefix(previous, "# ") {
				t.Errorf("example without a comment: %q", line)
			}
		}
		previous = line
	}
	if commands < 3 {
		t.Errorf("examples: %q", examples)
	}
	if !strings.Contains(out, "staged files (index) or the last commit (HEAD)") {
		t.Errorf("--against does not name its values: %q", out)
	}
}

func TestProjectCheck_IsRecognizedAsProjectGate(t *testing.T) {
	if !hasProjectCheck(projectHook.text()) {
		t.Error("new project gate was not recognized")
	}
}

func projectWithGlobalBinary(t *testing.T, requires, script string) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("POSIX launcher fixture")
	}
	budgetProject(t, "requires: '"+requires+"'\ntargets: [codex]\n")
	bin := t.TempDir()
	writeFile(t, filepath.Join(bin, "agnostic-ai"), "#!/bin/sh\n"+script+"\n")
	if err := os.Chmod(filepath.Join(bin, "agnostic-ai"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin)
}

const projectVersionScript = `if [ "$1" = --version ]; then echo 'agnostic-ai version 0.82.0'; fi`

func TestProjectBootstrap_NamesVersionMismatchBeforeMissingDependency(t *testing.T) {
	for _, requires := range []string{">=99.0.0", "<0.50.0", "0.83.0"} {
		t.Run(requires, func(t *testing.T) {
			projectWithGlobalBinary(t, requires, projectVersionScript)
			_, err := runCLI(t, "project", "--bootstrap")
			if err == nil {
				t.Fatal("bootstrap accepted a mismatched binary")
			}
			msg := err.Error()
			mismatch := strings.Index(msg, "is 0.82.0, but requires "+requires)
			reason := strings.Index(msg, "package.json must declare agnostic-ai")
			if mismatch < 0 || reason < mismatch || strings.Count(msg, "but requires") != 1 {
				t.Errorf("order or repetition: %v", err)
			}
			if _, ok := errors.AsType[*exec.ExitError](err); ok {
				t.Errorf("error carries an exit status: %v", err)
			}
		})
	}
}

func TestProjectBootstrap_KeepsInstallErrorWhenBinaryFailsToReportVersion(t *testing.T) {
	projectWithGlobalBinary(t, ">=99.0.0", `echo boom >&2; exit 3`)
	_, err := runCLI(t, "project", "--bootstrap")
	if err == nil || err.Error() != "project bootstrap: package.json must declare agnostic-ai before bootstrap can install it" {
		t.Fatalf("error: %v", err)
	}
	if _, ok := errors.AsType[*exec.ExitError](err); ok {
		t.Errorf("error carries an exit status: %v", err)
	}
}

func TestProjectBootstrap_NestedCallPrintsMismatchOnce(t *testing.T) {
	projectWithGlobalBinary(t, ">=99.0.0", projectVersionScript)
	t.Setenv(projectBootstrapEnv, "1")
	_, err := runCLI(t, "project", "--bootstrap")
	if err == nil || strings.Count(err.Error(), "but requires") != 1 || strings.Contains(err.Error(), "package.json must declare") {
		t.Errorf("nested bootstrap: %v", err)
	}
}

func TestProject_AsksToReplaceBinaryWhenPackageDeclaresNoDependency(t *testing.T) {
	for _, requires := range []string{">=99.0.0", "<0.50.0"} {
		t.Run(requires, func(t *testing.T) {
			projectWithGlobalBinary(t, requires, projectVersionScript)
			_, err := runCLI(t, "project")
			if err == nil || !strings.Contains(err.Error(), "is 0.82.0, but requires "+requires+"; replace it with a version that satisfies requires") {
				t.Fatalf("mismatch: %v", err)
			}
			if strings.Contains(err.Error(), "--bootstrap") {
				t.Errorf("advice: %v", err)
			}
		})
	}
}

func TestProject_MismatchKeepsBootstrapAdviceWhenPackageDeclaresDependency(t *testing.T) {
	for _, field := range []string{"dependencies", "devDependencies"} {
		t.Run(field, func(t *testing.T) {
			projectWithGlobalBinary(t, ">=99.0.0", projectVersionScript)
			writeFile(t, "package.json", `{"`+field+`":{"agnostic-ai":"^0.82.0"}}`)
			local := filepath.Join("node_modules", ".bin", "agnostic-ai")
			writeFile(t, local, "#!/bin/sh\n"+projectVersionScript+"\n")
			if err := os.Chmod(local, 0o755); err != nil {
				t.Fatal(err)
			}
			_, err := runCLI(t, "project")
			if err == nil || !strings.Contains(err.Error(), "is 0.82.0, but requires >=99.0.0; run `agnostic-ai project --bootstrap` (the lockfile must satisfy requires)") {
				t.Errorf("mismatch: %v", err)
			}
		})
	}
}
