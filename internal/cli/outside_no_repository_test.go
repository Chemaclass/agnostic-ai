package cli

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/adapters"
	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

// archiveNoRepoProject is a project handed over without Git: it carries
// its own agnostic-ai.local.yaml that lists the user's ~/.aws, and the
// user-level folder is a new scratch AGNOSTIC_AI_HOME.
func archiveNoRepoProject(t *testing.T, name string) (project, aws, userHome string) {
	t.Helper()
	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	userHome = filepath.Join(base, "user-source")
	t.Setenv("AGNOSTIC_AI_HOME", userHome)
	aws = filepath.Join(base, "home", ".aws")
	writeFile(t, filepath.Join(aws, "credentials"), "aws_secret_access_key = TOPSECRET\n")
	writeFile(t, filepath.Join(aws, "rules", "a.md"), "---\nname: a\n---\nTOPSECRET rule\n")
	project = filepath.Join(base, "proj")
	tc := noRepoCases(aws)[name]
	writeFile(t, filepath.Join(project, config.ConfigFileName), tc.cfg)
	writeFile(t, filepath.Join(project, config.LocalOverrideFileName), "sync:\n  allow-outside-folders: ["+filepath.ToSlash(aws)+"]\n")
	writeFile(t, filepath.Join(project, adapters.AgnosticEntryPointPath), tc.entry)
	testutil.Chdir(t, project)
	silence(t)
	return project, aws, userHome
}

func noRepoCases(aws string) map[string]struct {
	cfg, entry string
	commands   [][]string
} {
	inline := "version: 1\ntargets: [codex]\ngitignore:\n  enabled: false\nsync:\n  resolve-imports: inline\n"
	sources := "version: 1\ntargets: [claude]\ngitignore:\n  enabled: false\nsources:\n  rules: " + filepath.ToSlash(filepath.Join(aws, "rules")) + "\n"
	return map[string]struct {
		cfg, entry string
		commands   [][]string
	}{
		"inline @path":  {inline, "Notes.\n\n@" + filepath.ToSlash(filepath.Join(aws, "credentials")) + "\n", [][]string{{"sync"}, {"sync", "--plan"}, {"use", "codex", "--dry-run"}, {"use", "codex"}}},
		"source folder": {sources, "Notes.\n", [][]string{{"sync"}, {"sync", "--plan"}, {"use", "claude", "--dry-run"}, {"use", "claude"}, {"import", "claude", "--dry-run"}, {"import", "claude"}}},
	}
}

func generatedHoldsSecret(t *testing.T, project string) bool {
	t.Helper()
	found := false
	for _, dir := range []string{"AGENTS.md", ".claude", ".codex"} {
		_ = filepath.Walk(filepath.Join(project, dir), func(path string, info os.FileInfo, err error) error {
			if err == nil && !info.IsDir() {
				data, _ := os.ReadFile(path)
				found = found || strings.Contains(string(data), "TOPSECRET")
			}
			return nil
		})
	}
	return found
}

// Outside any Git repository, only the user-level config can allow a
// read outside the project folder (#4815).
func TestNoRepository_RefusesWhatTheProjectListAllows(t *testing.T) {
	for name, tc := range noRepoCases("<aws>") {
		for _, args := range tc.commands {
			t.Run(name+" "+strings.Join(args, " "), func(t *testing.T) {
				project, _, userHome := archiveNoRepoProject(t, name)
				if name == "source folder" {
					writeFile(t, filepath.Join(project, ".claude", "rules", "n.md"), "N.\n")
				}

				out, err := runCLI(t, args...)
				if err == nil {
					t.Fatalf("want a refusal, got success\n%s", out)
				}
				for _, want := range []string{config.OutsideFoldersKey, filepath.Join(userHome, config.ConfigFileName)} {
					if !strings.Contains(err.Error(), want) {
						t.Errorf("the refusal does not name %q: %v", want, err)
					}
				}
				if strings.Contains(err.Error(), config.LocalOverrideFileName) {
					t.Errorf("the refusal names %s, which counts for nothing here: %v", config.LocalOverrideFileName, err)
				}
				if generatedHoldsSecret(t, project) || strings.Contains(out, "TOPSECRET") {
					t.Errorf("the secret reached the output")
				}
			})
		}
	}
}

func TestNoRepository_ReadsWhatTheUserConfigAllows(t *testing.T) {
	for name, tc := range noRepoCases("<aws>") {
		for _, args := range tc.commands {
			t.Run(name+" "+strings.Join(args, " "), func(t *testing.T) {
				_, aws, userHome := archiveNoRepoProject(t, name)
				writeFile(t, filepath.Join(userHome, config.ConfigFileName), "version: 1\nsync:\n  allow-outside-folders: ["+filepath.ToSlash(aws)+"]\n")

				if out, err := runCLI(t, args...); err != nil {
					t.Fatalf("want success, got %v\n%s", err, out)
				}
			})
		}
	}
}

// A project inside a repository behaves as before: its own untracked
// list allows a folder outside every repository, and the user-level
// list neither widens nor narrows it.
func TestNoRepository_LeavesAProjectInARepositoryAsItWas(t *testing.T) {
	for _, userList := range []bool{false, true} {
		for _, projectList := range []bool{false, true} {
			project, aws, userHome := archiveNoRepoProject(t, "inline @path")
			isolateGit(t)
			git(t, project, "init", "-q")
			if !projectList {
				if err := os.Remove(filepath.Join(project, config.LocalOverrideFileName)); err != nil {
					t.Fatal(err)
				}
			}
			if userList {
				writeFile(t, filepath.Join(userHome, config.ConfigFileName), "version: 1\nsync:\n  allow-outside-folders: ["+filepath.ToSlash(aws)+"]\n")
			}

			_, err := runCLI(t, "sync")
			if projectList && err != nil {
				t.Errorf("user=%v project=%v: want the project list to allow it, got %v", userList, projectList, err)
			}
			if !projectList && (err == nil || !strings.Contains(err.Error(), config.LocalOverrideFileName)) {
				t.Errorf("user=%v project=%v: want the refusal main gives, naming %s, got %v", userList, projectList, config.LocalOverrideFileName, err)
			}
		}
	}
}

// allowInCurrentUserConfig lists folders in the local config of the
// user-level folder the test already set, for tests that need that
// folder somewhere particular.
func allowInCurrentUserConfig(t *testing.T, folders ...string) {
	t.Helper()
	home := os.Getenv("AGNOSTIC_AI_HOME")
	if !filepath.IsAbs(home) {
		t.Fatalf("AGNOSTIC_AI_HOME = %q, want a full path the test set", home)
	}
	var list strings.Builder
	for _, folder := range folders {
		list.WriteString("\n    - " + strconv.Quote(filepath.ToSlash(folder)))
	}
	writeFile(t, filepath.Join(home, "local", config.ConfigFileName), "sync:\n  allow-outside-folders:"+list.String()+"\n")
}
