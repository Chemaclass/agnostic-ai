package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/errs"
	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

// [dir] is written into sources: and joined under the project root, so
// a base that is absolute, leaves the project or names the config file
// pointed the config at folders init never created.
func TestInitCmd_RefusesADirOutsideTheProject(t *testing.T) {
	for _, base := range []string{"/abs/dir", "../x", "sub/../../x", "agnostic-ai.yaml", "agnostic.config.yaml"} {
		for _, flags := range [][]string{{"--all"}, {"--all", "--dry-run"}} {
			t.Run(base+" "+strings.Join(flags, " "), func(t *testing.T) {
				dir := filepath.Join(t.TempDir(), "project")
				if err := os.Mkdir(dir, 0o755); err != nil {
					t.Fatal(err)
				}
				testutil.Chdir(t, dir)
				out, err := runRoot(t, append([]string{"init", base}, flags...)...)
				if err == nil {
					t.Fatalf("init %s must be refused:\n%s", base, out)
				}
				if !strings.Contains(err.Error(), "[dir]") || !strings.Contains(err.Error(), base) {
					t.Errorf("error should name the [dir] argument and its value, got: %v", err)
				}
				if entries, _ := os.ReadDir(dir); len(entries) != 0 {
					t.Errorf("a refused init left files behind: %v", entries)
				}
				if entries, _ := os.ReadDir(filepath.Dir(dir)); len(entries) != 1 {
					t.Errorf("a refused init wrote outside the project: %v", entries)
				}
			})
		}
	}
}

// The piped list was parsed under the project lock, and taking the lock
// creates the specs folder and the managed .gitignore block.
func TestInitCmd_RejectedPipedTargetWritesNothing(t *testing.T) {
	dir := t.TempDir()
	gitInit(t, dir)
	testutil.Chdir(t, dir)

	_, err := runRootWithInput(t, "claude,bogus\n", "init")
	if err == nil || !strings.Contains(err.Error(), "bogus") {
		t.Fatalf("err = %v, want the unknown target named", err)
	}
	for _, p := range []string{".gitignore", ".agnostic-ai", "agnostic-ai.yaml"} {
		if _, statErr := os.Lstat(p); !os.IsNotExist(statErr) {
			t.Errorf("a refused init left %s behind (%v)", p, statErr)
		}
	}
}

// The source was first checked by the import, after the scaffold, so
// the corrected run met a project that already existed.
func TestInitCmd_UnknownFromSourceWritesNothing(t *testing.T) {
	dir := testutil.TempCwd(t)
	for _, flags := range [][]string{nil, {"--dry-run"}} {
		_, err := runInitCapturingStdout(t, append([]string{"--from", "bogus"}, flags...)...)
		if err == nil || errs.CodeOf(err) != errs.CodeImportFileUnknown || !strings.Contains(err.Error(), `unknown source: "bogus"`) {
			t.Errorf("init --from bogus %v: err = %v, want the AAI-202 unknown source error", flags, err)
		}
		if entries, _ := os.ReadDir(dir); len(entries) != 0 {
			t.Errorf("init --from bogus %v left files behind: %v", flags, entries)
		}
	}
}

// The scaffold summary suggested the import that --from was about to
// run, and the import then printed a second next steps block.
func TestInitCmd_FromPrintsNextStepsOnce(t *testing.T) {
	testutil.TempCwd(t)
	out := captureLogOut(t)
	writeFile(t, "CLAUDE.md", "# Hi\n")
	writeFile(t, ".claude/rules/x.md", "Use tabs.\n")

	if _, err := runInitCapturingStdout(t, "--from", "claude"); err != nil {
		t.Fatalf("init --from claude: %v", err)
	}
	got := out.String()
	if n := strings.Count(got, "next steps:"); n != 1 {
		t.Errorf("next steps printed %d times, want once:\n%s", n, got)
	}
	for _, unwanted := range []string{"agnostic-ai import claude", "agnostic-ai import <target>", "detected existing config"} {
		if strings.Contains(got, unwanted) {
			t.Errorf("output should not suggest the import this run does (%q):\n%s", unwanted, got)
		}
	}
	for _, want := range []string{"✓ initialized agnostic-ai project at .agnostic-ai/", "enabled: claude"} {
		if !strings.Contains(got, want) {
			t.Errorf("output should contain %q:\n%s", want, got)
		}
	}
}

// The default layout creates each source folder on first use, and the
// --gitignore line named its default three times.
func TestInitCmd_HelpMatchesWhatInitCreates(t *testing.T) {
	out, err := runRoot(t, "init", "--help")
	if err != nil {
		t.Fatalf("init --help: %v", err)
	}
	if strings.Contains(out, "Creates agnostic-ai.yaml, source folders") {
		t.Errorf("help should not claim source folders for the default layout:\n%s", out)
	}
	if !strings.Contains(out, "created on first use") {
		t.Errorf("help should say the default layout creates folders on first use:\n%s", out)
	}
	for _, line := range strings.Split(out, "\n") {
		if !strings.Contains(line, "--gitignore on|off") {
			continue
		}
		if n := strings.Count(strings.ToLower(line), "default"); n != 1 {
			t.Errorf("--gitignore line names the default %d times, want once:\n%s", n, line)
		}
		return
	}
	t.Errorf("help has no --gitignore flag line:\n%s", out)
}

func TestInitCmd_SecondRunNamesTheNextStep(t *testing.T) {
	testutil.TempCwd(t)
	captureLogOut(t)
	if _, err := runRoot(t, "init", "--all"); err != nil {
		t.Fatalf("first init: %v", err)
	}
	_, err := runRoot(t, "init", "--all")
	if err == nil {
		t.Fatal("a second init must be refused")
	}
	for _, want := range []string{"agnostic-ai.yaml already exists", "agnostic-ai use <tool>", "agnostic-ai sync"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error should contain %q, got: %v", want, err)
		}
	}
}

// --memory printed the same output as a plain init.
func TestInitCmd_MemoryIsConfirmedInTheOutput(t *testing.T) {
	const line = "enabled shared memory"
	const repoMode = "repo mode, set in agnostic-ai.local.yaml"

	t.Run("in Git with managed ignores", func(t *testing.T) {
		dir := t.TempDir()
		gitInit(t, dir)
		testutil.Chdir(t, dir)
		out := captureLogOut(t)
		if _, err := runRoot(t, "init", "--all", "--memory"); err != nil {
			t.Fatalf("init --memory: %v", err)
		}
		if got := out.String(); !strings.Contains(got, line) || !strings.Contains(got, repoMode) {
			t.Errorf("output should confirm memory and its repo mode:\n%s", got)
		}
	})
	t.Run("outside Git", func(t *testing.T) {
		testutil.TempCwd(t)
		out := captureLogOut(t)
		if _, err := runRoot(t, "init", "--all", "--memory"); err != nil {
			t.Fatalf("init --memory: %v", err)
		}
		if got := out.String(); !strings.Contains(got, line) || strings.Contains(got, repoMode) {
			t.Errorf("output should confirm memory without a repo mode it did not set:\n%s", got)
		}
	})
	t.Run("without --memory", func(t *testing.T) {
		testutil.TempCwd(t)
		out := captureLogOut(t)
		if _, err := runRoot(t, "init", "--all"); err != nil {
			t.Fatalf("init: %v", err)
		}
		if got := out.String(); strings.Contains(got, "memory") {
			t.Errorf("a plain init should not mention memory:\n%s", got)
		}
	})
}

func TestValidateInitBase_AcceptsFoldersInsideTheProject(t *testing.T) {
	for _, base := range []string{".", ".agnostic-ai", "config/ai", "./ai", "a/../b", "..config"} {
		if err := validateInitBase(base); err != nil {
			t.Errorf("validateInitBase(%q) = %v, want nil", base, err)
		}
	}
}
