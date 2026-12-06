package cli

import (
	"os"
	"path/filepath"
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
	build      func(t *testing.T, root, outside string)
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
