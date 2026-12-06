package cli

import (
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

// refusedRunProjects are projects whose config fails to load, or whose
// import a guard stops, each with a native Claude rule to import.
var refusedRunProjects = []struct {
	name string
	// importOnly marks a project where `use` keeps what it wrote: it
	// leaves the failed tool out of targets and says so.
	importOnly bool
	// sources replaces the tool the commands import.
	sources []string
	build   func(t *testing.T, root, outside string)
}{
	{name: "config that does not parse", build: func(t *testing.T, root, _ string) {
		t.Helper()
		writeFile(t, filepath.Join(root, config.ConfigFileName), "version: 1\ntargets: [gemini\n")
	}},
	{name: "personal key in the shared config", build: func(t *testing.T, root, outside string) {
		t.Helper()
		writeFile(t, filepath.Join(root, config.ConfigFileName), "version: 1\ntargets: [gemini]\nsync:\n  allow-outside-folders: ["+outside+"]\n")
	}},
	{name: "config linked out of the project", build: func(t *testing.T, root, outside string) {
		t.Helper()
		writeFile(t, filepath.Join(outside, config.ConfigFileName), "version: 1\ntargets: [gemini]\n")
		testutil.SymlinkOrSkip(t, relativeTo(t, filepath.Join(root, config.ConfigFileName), filepath.Join(outside, config.ConfigFileName)), filepath.Join(root, config.ConfigFileName))
	}},
	{name: "rules source in the Git folder", importOnly: true, build: func(t *testing.T, root, _ string) {
		t.Helper()
		writeFile(t, filepath.Join(root, config.ConfigFileName), "version: 1\ntargets: [gemini]\nsources:\n  rules: .git/info\n")
	}},
	{name: "spec linked out of the project", importOnly: true, build: func(t *testing.T, root, outside string) {
		t.Helper()
		writeFile(t, filepath.Join(root, config.ConfigFileName), "version: 1\ntargets: [gemini]\n")
		writeFile(t, filepath.Join(outside, "foo.md"), "Outside rule.\n")
		at := filepath.Join(root, ".agnostic-ai", "rules", "foo.md")
		if err := os.MkdirAll(filepath.Dir(at), 0o755); err != nil {
			t.Fatal(err)
		}
		testutil.SymlinkOrSkip(t, relativeTo(t, at, filepath.Join(outside, "foo.md")), at)
	}},
	{name: "one source fails and the other would replace a spec", importOnly: true, sources: []string{"claude", "codex"}, build: func(t *testing.T, root, _ string) {
		t.Helper()
		writeFile(t, filepath.Join(root, config.ConfigFileName), "version: 1\ntargets: [claude, codex]\n")
		writeFile(t, filepath.Join(root, ".agnostic-ai", "rules", "foo.md"), "---\ndescription: other\n---\nDifferent.\n")
		writeFile(t, filepath.Join(root, "AGENTS.md"), "# Codex\nBe terse.\n")
		writeFile(t, filepath.Join(root, ".codex", "config.toml"), "this is = = not toml [\n")
	}},
}

// A run that stops at the config load, or on a guard that refuses a
// spec, leaves the project as it found it: no lock file and no change to
// .gitignore (#4812).
func TestRefusedRun_LeavesNoLockOrGitignore(t *testing.T) {
	commands := [][]string{
		{"import", "claude"},
		{"import", "claude", "--dry-run"},
		{"use", "claude"},
		{"use", "claude", "--dry-run"},
	}
	for _, p := range refusedRunProjects {
		for _, args := range commands {
			if p.importOnly && args[0] == "use" {
				continue
			}
			if p.importOnly && runtime.GOOS == "windows" && !slices.Contains(args, "--dry-run") {
				continue // Windows keeps the lock of an import that stopped after taking it
			}
			t.Run(p.name+"/"+filepath.Join(args...), func(t *testing.T) {
				silence(t)
				isolateGit(t)
				t.Setenv("HOME", t.TempDir())
				t.Setenv("AGNOSTIC_AI_HOME", "")
				base := t.TempDir()
				root := filepath.Join(base, "project")
				gitInit(t, root)
				writeFile(t, filepath.Join(root, ".claude", "rules", "foo.md"), "Native rule foo.\n")
				p.build(t, root, filepath.Join(base, "outside"))
				_, hadBase := os.Lstat(filepath.Join(root, ".agnostic-ai"))
				testutil.Chdir(t, root)
				before := projectFiles(t, root)

				if p.sources != nil {
					args = append(append([]string{args[0]}, p.sources...), args[2:]...)
				}
				out, err := runCLI(t, args...)
				if err == nil {
					t.Fatalf("the run succeeded:\n%s", out)
				}
				if after := projectFiles(t, root); !sameFiles(before, after) {
					t.Fatalf("the refused run (%v) changed the project:\nbefore %v\nafter  %v", err, before, after)
				}
				if _, err := os.Lstat(filepath.Join(root, ".agnostic-ai")); hadBase != nil && err == nil {
					t.Fatalf("the refused run left .agnostic-ai/ behind")
				}
			})
		}
	}
}

// A refused run leaves a .gitignore that is a link where it was, and
// takes back the file the lock wrote its entries to through it.
func TestRefusedImport_KeepsAGitignoreLink(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows keeps the lock of an import that stopped after taking it")
	}
	silence(t)
	isolateGit(t)
	t.Setenv("HOME", t.TempDir())
	t.Setenv("AGNOSTIC_AI_HOME", "")
	base := t.TempDir()
	root := filepath.Join(base, "project")
	gitInit(t, root)
	writeFile(t, filepath.Join(root, ".claude", "rules", "foo.md"), "Native rule foo.\n")
	for _, p := range refusedRunProjects {
		if p.name == "spec linked out of the project" {
			p.build(t, root, filepath.Join(base, "outside"))
		}
	}
	if err := os.MkdirAll(filepath.Join(root, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	testutil.SymlinkOrSkip(t, filepath.Join("sub", "gi"), filepath.Join(root, ".gitignore"))
	testutil.Chdir(t, root)

	if out, err := runCLI(t, "import", "claude"); err == nil {
		t.Fatalf("the run succeeded:\n%s", out)
	}
	if target, err := os.Readlink(filepath.Join(root, ".gitignore")); err != nil || target != filepath.Join("sub", "gi") {
		t.Fatalf(".gitignore is no longer the link: %q, %v", target, err)
	}
	if _, err := os.Lstat(filepath.Join(root, "sub", "gi")); err == nil {
		t.Fatal("the refused run left the file the lock wrote through the link")
	}
}

// An import that keeps what one source wrote while another failed keeps
// the lock file and the .gitignore entries: only an undone run takes
// them back.
func TestFailedImport_KeepingWritesKeepsTheLock(t *testing.T) {
	silence(t)
	isolateGit(t)
	t.Setenv("HOME", t.TempDir())
	t.Setenv("AGNOSTIC_AI_HOME", "")
	root := filepath.Join(t.TempDir(), "project")
	gitInit(t, root)
	writeFile(t, filepath.Join(root, config.ConfigFileName), "version: 1\ntargets: [claude, codex]\n")
	writeFile(t, filepath.Join(root, ".claude", "rules", "foo.md"), "Native rule foo.\n")
	writeFile(t, filepath.Join(root, "AGENTS.md"), "# Codex\nBe terse.\n")
	writeFile(t, filepath.Join(root, ".codex", "config.toml"), "this is = = not toml [\n")
	testutil.Chdir(t, root)

	if out, err := runCLI(t, "import", "claude", "codex"); err == nil {
		t.Fatalf("the run succeeded:\n%s", out)
	}
	if _, err := os.Stat(filepath.Join(root, ".agnostic-ai", "rules", "foo.md")); err != nil {
		t.Fatalf("the working source's spec is gone: %v", err)
	}
	if _, err := os.Stat(filepath.Join(root, ".agnostic-ai", projectLockName)); err != nil {
		t.Errorf("the lock file is gone: %v", err)
	}
	if !strings.Contains(readFile(t, filepath.Join(root, ".gitignore")), projectLockName) {
		t.Error(".gitignore lost the lock entry")
	}
}
