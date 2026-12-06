package cli

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

// cleanup and revert take the project lock in their real runs, so a
// lock path that is not a file stops the dry run with the same words (#4870).
func TestCleanupAndRevert_DryRunRefusesAFolderAtTheLockPathAsTheRealRunDoes(t *testing.T) {
	for _, command := range []string{"cleanup", "revert"} {
		t.Run(command, func(t *testing.T) {
			var errs [2]error
			for i, args := range [][]string{{command, "--dry-run"}, {command}} {
				dir := setupFixture(t)
				testutil.Chdir(t, dir)
				silence(t)
				mkdirAll(t, filepath.Join(dir, ".agnostic-ai", projectLockName))
				_, errs[i] = runCLI(t, args...)
			}
			requireSameLockPathError(t, errs)
		})
	}
}

func requireSameLockPathError(t *testing.T, errs [2]error) {
	t.Helper()
	for i, err := range errs {
		if err == nil {
			t.Fatalf("run %d succeeded, want a lock path refusal", i)
		}
	}
	if errs[0].Error() != errs[1].Error() {
		t.Errorf("the dry run ends with %q, the real run with %q", errs[0], errs[1])
	}
}

// The real run cannot make the spec folder where its name holds a link
// to nothing or a file, so the dry run stops with the same words (#4875).
func TestDryRuns_RefuseASpecFolderNameThatIsNoFolderAsTheRealRunDoes(t *testing.T) {
	for name, place := range map[string]func(t *testing.T, at string){
		"link to nothing": func(t *testing.T, at string) {
			t.Helper()
			testutil.SymlinkOrSkip(t, "nowhere", at)
		},
		"file": func(t *testing.T, at string) {
			t.Helper()
			writeFile(t, at, "not a folder\n")
		},
		"link to a file": func(t *testing.T, at string) {
			t.Helper()
			writeFile(t, filepath.Join(filepath.Dir(at), "notes.txt"), "not a folder\n")
			testutil.SymlinkOrSkip(t, "notes.txt", at)
		},
	} {
		for _, command := range []string{"cleanup", "revert", "init"} {
			t.Run(name+"/"+command, func(t *testing.T) {
				var errs [2]error
				for i, args := range [][]string{{command, "--dry-run"}, {command}} {
					dir := t.TempDir()
					testutil.Chdir(t, dir)
					silence(t)
					if command != "init" {
						writeFile(t, filepath.Join(dir, "agnostic-ai.yaml"), "version: 1\ntargets: [claude]\n")
					}
					place(t, filepath.Join(dir, defaultBaseDir))
					_, errs[i] = runCLI(t, args...)
				}
				requireSameLockPathError(t, errs)
			})
		}
	}
}

func TestInit_DryRunPassesWithoutASpecFolder(t *testing.T) {
	testutil.Chdir(t, t.TempDir())
	silence(t)
	if _, err := runCLI(t, "init", "--dry-run"); err != nil {
		t.Fatalf("init --dry-run without a spec folder: %v", err)
	}
	if pathEntryExists(defaultBaseDir) {
		t.Error("init --dry-run made the spec folder")
	}
}

func runInitWithInput(t *testing.T, in string, args ...string) (string, error) {
	t.Helper()
	var err error
	out := captureStdout(t, func() {
		root := NewRootCmd("test")
		root.SetIn(strings.NewReader(in))
		root.SetErr(&strings.Builder{})
		root.SetArgs(append([]string{"init"}, args...))
		err = root.Execute()
	})
	return out, err
}

// The real init reads a piped target list before it takes the lock, so
// the dry run rejects a bad name first too.
func TestInit_DryRunReadsPipedTargetsBeforeTheLockPathAsTheRealRunDoes(t *testing.T) {
	var errs [2]error
	for i, args := range [][]string{{"--dry-run"}, {}} {
		dir := t.TempDir()
		testutil.Chdir(t, dir)
		captureLogOut(t)
		testutil.SymlinkOrSkip(t, "nowhere", filepath.Join(dir, defaultBaseDir))
		_, errs[i] = runInitWithInput(t, "bogus\n", args...)
	}
	requireSameLockPathError(t, errs)
	if !strings.Contains(errs[0].Error(), `"bogus"`) {
		t.Errorf("want the unknown target named, got %q", errs[0])
	}
}

// A folder that is already a project stops the dry run as it stops the
// real run, in the same order around the lock path checks (#4880).
func TestInit_DryRunRefusesAnExistingProjectAsTheRealRunDoes(t *testing.T) {
	for name, place := range map[string]func(t *testing.T, dir string){
		"project": func(*testing.T, string) {},
		"folder at the lock path": func(t *testing.T, dir string) {
			t.Helper()
			mkdirAll(t, filepath.Join(dir, defaultBaseDir, projectLockName))
		},
		"spec folder link to none": func(t *testing.T, dir string) {
			t.Helper()
			testutil.SymlinkOrSkip(t, "nowhere", filepath.Join(dir, defaultBaseDir))
		},
	} {
		for _, in := range []struct{ name, stdin, flag string }{{"all", "", "--all"}, {"piped", "claude\n", ""}} {
			t.Run(name+"/"+in.name, func(t *testing.T) {
				var errs [2]error
				for i, dry := range []bool{true, false} {
					dir := t.TempDir()
					testutil.Chdir(t, dir)
					captureLogOut(t)
					writeFile(t, filepath.Join(dir, "agnostic-ai.yaml"), "version: 1\ntargets: [claude]\n")
					place(t, dir)
					var args []string
					if in.flag != "" {
						args = append(args, in.flag)
					}
					if dry {
						args = append(args, "--dry-run")
					}
					var out string
					out, errs[i] = runInitWithInput(t, in.stdin, args...)
					if strings.Contains(out, "create:") {
						t.Errorf("init %v lists files to create in a project:\n%s", args, out)
					}
				}
				requireSameLockPathError(t, errs)
			})
		}
	}
}

// A preview neither locks nor writes a lock file it can open (#4881).
func TestCleanupAndRevert_DryRunLeavesALockFileAsItWas(t *testing.T) {
	for _, command := range []string{"cleanup", "revert"} {
		t.Run(command, func(t *testing.T) {
			dir := setupFixture(t)
			testutil.Chdir(t, dir)
			silence(t)
			lockPath := filepath.Join(dir, defaultBaseDir, projectLockName)
			writeFile(t, lockPath, " sync (pid 1)\n")
			if _, err := runCLI(t, command, "--dry-run"); err != nil {
				t.Fatalf("%s --dry-run: %v", command, err)
			}
			if got := readFile(t, lockPath); got != " sync (pid 1)\n" {
				t.Errorf("the dry run changed the lock file to %q", got)
			}
		})
	}
}
