package cli

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/errs"
	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

// [dir] is written into sources: and joined under the project root, so
// a base that is absolute, leaves the project or names the config file
// pointed the config at folders init never created.
func TestInitCmd_RefusesADirOutsideTheProject(t *testing.T) {
	for _, base := range []string{
		"/abs/dir", "../x", "sub/../../x", "agnostic-ai.yaml", "agnostic.config.yaml",
		"agnostic-ai.local.yaml", "agnostic-ai.local.yaml/specs",
	} {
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
		got, err := runRoot(t, "init", "--all", "--memory")
		if err != nil {
			t.Fatalf("init --memory: %v", err)
		}
		if !strings.Contains(got, line) || !strings.Contains(got, repoMode) {
			t.Errorf("output should confirm memory and its repo mode:\n%s", got)
		}
	})
	t.Run("outside Git", func(t *testing.T) {
		testutil.TempCwd(t)
		got, err := runRoot(t, "init", "--all", "--memory")
		if err != nil {
			t.Fatalf("init --memory: %v", err)
		}
		if !strings.Contains(got, line) || strings.Contains(got, repoMode) {
			t.Errorf("output should confirm memory without a repo mode it did not set:\n%s", got)
		}
	})
	t.Run("without --memory", func(t *testing.T) {
		testutil.TempCwd(t)
		got, err := runRoot(t, "init", "--all")
		if err != nil {
			t.Fatalf("init: %v", err)
		}
		if strings.Contains(got, "memory") {
			t.Errorf("a plain init should not mention memory:\n%s", got)
		}
	})
}

// validateInitBase reads only the spelling of [dir]. A base, or a source
// folder under it, that is a link out of the project sent the scaffold's
// folders and its demo or preset files there.
func TestInitCmd_RefusesAScaffoldThroughALinkOutOfTheProject(t *testing.T) {
	cases := map[string]struct {
		link  string // created in the project, pointing at the outside folder
		flags []string
	}{
		"linked base":                    {"cfg", []string{"--all"}},
		"linked base with demo":          {"cfg", []string{"--all", "--demo"}},
		"linked base dry run":            {"cfg", []string{"--all", "--dry-run"}},
		"linked source folder":           {"cfg/rules", []string{"--all", "--preset", "go"}},
		"linked source folder with demo": {"cfg/rules", []string{"--all", "--demo"}},
		"linked default rules folder":    {".agnostic-ai/rules", []string{"--all", "--preset", "go"}},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			outside := t.TempDir()
			writeFile(t, filepath.Join(outside, "keep.md"), "mine\n")
			dir := testutil.TempCwd(t)
			if err := os.MkdirAll(filepath.Dir(tc.link), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(outside, tc.link); err != nil {
				t.Skip("symlinks are not available:", err)
			}
			base, _, _ := strings.Cut(tc.link, "/")
			args := []string{"init"}
			if base != defaultBaseDir {
				args = append(args, base)
			}
			out, err := runRoot(t, append(args, tc.flags...)...)
			if err == nil || !strings.Contains(err.Error(), "outside the project") {
				t.Fatalf("err = %v, want a refusal that names the link out of the project:\n%s", err, out)
			}
			if entries, _ := os.ReadDir(outside); len(entries) != 1 || entries[0].Name() != "keep.md" {
				t.Errorf("init wrote through the link: %v", entries)
			}
			if entries, _ := os.ReadDir(dir); len(entries) != 1 || entries[0].Name() != base {
				t.Errorf("a refused init left files behind: %v", entries)
			}
			if entries, _ := os.ReadDir(filepath.Dir(tc.link)); len(entries) != 1 {
				t.Errorf("a refused init wrote next to the link: %v", entries)
			}
		})
	}
}

// The preflight covers the paths init writes besides the source
// folders: with --memory, a linked memory folder received MEMORY.md.
func TestInitCmd_RefusesWritesBesideSourcesThroughALinkOutOfTheProject(t *testing.T) {
	cases := map[string]struct {
		link  string
		flags []string
	}{
		"memory folder":         {".agnostic-ai/memory", []string{"--all", "--memory"}},
		"memory folder dry run": {".agnostic-ai/memory", []string{"--all", "--memory", "--dry-run"}},
		"spec folder":           {".agnostic-ai", []string{"--all"}},
		"spec folder dry run":   {".agnostic-ai", []string{"--all", "--dry-run"}},
		"scripts folder":        {".agnostic-ai/scripts", []string{"--all", "--demo"}},
		"gitignore":             {".gitignore", []string{"--all"}},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			outside := t.TempDir()
			target := outside
			if tc.link == ".gitignore" {
				target = filepath.Join(outside, "ignore")
			}
			dir := testutil.TempCwd(t)
			if err := os.MkdirAll(filepath.Dir(tc.link), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(target, tc.link); err != nil {
				t.Skip("symlinks are not available:", err)
			}
			out, err := runRoot(t, append([]string{"init"}, tc.flags...)...)
			if err == nil || !strings.Contains(err.Error(), "refusing to write") {
				t.Fatalf("err = %v, want a refusal to write through the link:\n%s", err, out)
			}
			if entries, _ := os.ReadDir(outside); len(entries) != 0 {
				t.Errorf("init wrote through the link: %v", entries)
			}
			top, _, _ := strings.Cut(tc.link, "/")
			if entries, _ := os.ReadDir(dir); len(entries) != 1 || entries[0].Name() != top {
				t.Errorf("a refused init left files behind: %v", entries)
			}
			if entries, _ := os.ReadDir(filepath.Dir(tc.link)); len(entries) != 1 {
				t.Errorf("a refused init wrote next to the link: %v", entries)
			}
		})
	}
}

// A spec folder shared between projects through a link holds the note
// already, and the lock follows it, so a plain init still works there.
func TestInitCmd_AcceptsASharedSpecFolder(t *testing.T) {
	shared := t.TempDir()
	writeFile(t, filepath.Join(shared, "AGNOSTIC_AI.md"), "# Shared\n")
	testutil.TempCwd(t)
	captureLogOut(t)
	if err := os.Symlink(shared, ".agnostic-ai"); err != nil {
		t.Skip("symlinks are not available:", err)
	}
	if _, err := runRoot(t, "init", "--all"); err != nil {
		t.Fatalf("init with a shared spec folder: %v", err)
	}
}

// `rules: team #1/rules` as a plain YAML value ends at the #, so the
// config named other folders than the ones init created.
func TestInitCmd_DirNeedingYAMLQuotesRoundTrips(t *testing.T) {
	for _, base := range []string{"team #1", "a: b", "it's", `say "hi"`, "[x]", "true", "caf\U000000e9 specs"} {
		t.Run(base, func(t *testing.T) {
			if runtime.GOOS == "windows" && strings.ContainsAny(base, `:"`) {
				t.Skip("Windows forbids colons and double quotes in folder names")
			}
			dir := testutil.TempCwd(t)
			captureLogOut(t)
			if _, err := runRoot(t, "init", base, "--all"); err != nil {
				t.Fatalf("init %q: %v", base, err)
			}
			cfg, err := config.Load(".")
			if err != nil {
				t.Fatalf("load the generated config: %v", err)
			}
			want := base + "/rules"
			if cfg.Sources.Rules != want {
				t.Errorf("sources.rules = %q, want %q", cfg.Sources.Rules, want)
			}
			if info, err := os.Stat(filepath.Join(dir, filepath.FromSlash(cfg.Sources.Rules))); err != nil || !info.IsDir() {
				t.Errorf("sources.rules should name the folder init created: %v", err)
			}
		})
	}
}

func TestYAMLString_LeavesOrdinaryPathsPlain(t *testing.T) {
	for _, s := range []string{"agents", ".agnostic-ai/rules", "config/ai/skills", "my specs/rules", "a-b_c.d/hooks"} {
		if got := yamlString(s); got != s {
			t.Errorf("yamlString(%q) = %s, want it unquoted", s, got)
		}
	}
}

// A link that stays inside the project is an ordinary folder to init.
func TestInitCmd_AcceptsALinkedDirInsideTheProject(t *testing.T) {
	dir := testutil.TempCwd(t)
	captureLogOut(t)
	if err := os.Mkdir("real", 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("real", "cfg"); err != nil {
		t.Skip("symlinks are not available:", err)
	}
	if _, err := runRoot(t, "init", "cfg", "--all"); err != nil {
		t.Fatalf("init cfg: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "real", "rules")); err != nil {
		t.Errorf("source folders should land in the linked folder: %v", err)
	}
}

// `import all` prints no next steps when it detects no tool, and the
// scaffold leaves its own to the import, so these runs ended with none.
func TestInitCmd_FromAlwaysEndsWithOneNextStepsBlock(t *testing.T) {
	cases := map[string]struct {
		files map[string]string
		from  string
	}{
		"all in an empty project":     {nil, "all"},
		"all with only AGENTS.md":     {map[string]string{"AGENTS.md": "# Team\n"}, "all"},
		"claude in an empty project":  {nil, "claude"},
		"all with claude and AGENTS":  {map[string]string{"AGENTS.md": "# Team\n", ".claude/rules/x.md": "Use tabs.\n"}, "all"},
		"claude with a detected tool": {map[string]string{".claude/rules/x.md": "Use tabs.\n", ".cursor/rules/y.mdc": "Use spaces.\n"}, "claude"},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			testutil.TempCwd(t)
			out := captureLogOut(t)
			for path, body := range tc.files {
				writeFile(t, path, body)
			}
			if _, err := runInitCapturingStdout(t, "--from", tc.from); err != nil {
				t.Fatalf("init --from %s: %v", tc.from, err)
			}
			got := out.String()
			if n := strings.Count(got, "next steps:"); n != 1 {
				t.Errorf("next steps printed %d times, want once:\n%s", n, got)
			}
			if !strings.Contains(got, "agnostic-ai sync") {
				t.Errorf("output should name sync as the next step:\n%s", got)
			}
		})
	}
}

func TestValidateInitBase_AcceptsFoldersInsideTheProject(t *testing.T) {
	for _, base := range []string{".", ".agnostic-ai", "config/ai", "./ai", "a/../b", "..config"} {
		if err := validateInitBase(base); err != nil {
			t.Errorf("validateInitBase(%q) = %v, want nil", base, err)
		}
	}
}
