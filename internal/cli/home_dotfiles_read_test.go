package cli

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/adapters"
	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/projectfs"
	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

// dotfilesHomeProject is a project inside a home folder kept in Git with
// untracked files hidden from git status, and a credentials file there
// that the repository neither tracks nor ignores.
func dotfilesHomeProject(t *testing.T) (home, project string) {
	t.Helper()
	home, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", home)
	t.Setenv("AGNOSTIC_AI_HOME", filepath.Join(home, ".agnostic-ai"))
	project = filepath.Join(home, "code", "project")
	writeFile(t, filepath.Join(home, ".aws", "credentials"), "aws_secret_access_key = TOPSECRET\n")
	writeFile(t, filepath.Join(home, ".bashrc"), "alias ll='ls -l'\n")
	if err := os.MkdirAll(project, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"init", "-q"}, {"config", "status.showUntrackedFiles", "no"}, {"add", ".bashrc"}} {
		if out, err := exec.Command("git", append([]string{"-C", home}, args...)...).CombinedOutput(); err != nil {
			t.Skipf("git %v: %v\n%s", args, err, out)
		}
	}
	testutil.Chdir(t, project)
	silence(t)
	return home, project
}

// A project inside a home folder kept in Git cannot inline the user's
// untracked credentials, though Git neither ignores nor shows them (#4807).
func TestSync_RefusesAnUntrackedFileInTheHomeRepository(t *testing.T) {
	for _, args := range [][]string{{"sync"}, {"sync", "--plan"}, {"use", "codex", "--dry-run"}} {
		t.Run(strings.Join(args, " "), func(t *testing.T) {
			home, project := dotfilesHomeProject(t)
			writeFile(t, filepath.Join(project, config.ConfigFileName), "version: 1\ntargets: [codex]\nsync:\n  resolve-imports: inline\n")
			writeFile(t, filepath.Join(project, adapters.AgnosticEntryPointPath), "Notes.\n\n@"+filepath.ToSlash(filepath.Join(home, ".aws", "credentials"))+"\n")

			out, err := runCLI(t, args...)
			if err == nil {
				t.Fatalf("want a refusal, got success\n%s", out)
			}
			for _, want := range []string{"does not track", projectfs.OutsideFoldersKey} {
				if !strings.Contains(err.Error(), want) {
					t.Errorf("the refusal does not name %q: %v", want, err)
				}
			}
			if strings.Contains(out, "TOPSECRET") {
				t.Errorf("the output holds the secret:\n%s", out)
			}
			if data, _ := os.ReadFile(filepath.Join(project, "AGENTS.md")); strings.Contains(string(data), "TOPSECRET") {
				t.Errorf("AGENTS.md holds the secret")
			}
		})
	}
}

func TestSync_InlinesAFileTheHomeRepositoryTracks(t *testing.T) {
	home, project := dotfilesHomeProject(t)
	writeFile(t, filepath.Join(project, config.ConfigFileName), "version: 1\ntargets: [codex]\nsync:\n  resolve-imports: inline\n")
	writeFile(t, filepath.Join(project, adapters.AgnosticEntryPointPath), "Notes.\n\n@"+filepath.ToSlash(filepath.Join(home, ".bashrc"))+"\n")

	if out, err := runCLI(t, "sync"); err != nil {
		t.Fatalf("sync: %v\n%s", err, out)
	}
	if data, _ := os.ReadFile(filepath.Join(project, "AGENTS.md")); !strings.Contains(string(data), "alias ll") {
		t.Errorf("AGENTS.md does not hold the tracked file:\n%s", data)
	}
}

// A source folder in the home repository holding an untracked file is
// refused as well.
func TestSync_RefusesASourceFolderWithAnUntrackedFileInTheHomeRepository(t *testing.T) {
	home, project := dotfilesHomeProject(t)
	writeFile(t, filepath.Join(home, "notes", "rules", "a.md"), "TOPSECRET\n")
	writeFile(t, filepath.Join(project, config.ConfigFileName), "version: 1\ntargets: [claude]\nsources:\n  rules: "+filepath.ToSlash(filepath.Join(home, "notes", "rules"))+"\n")

	out, err := runCLI(t, "sync")
	if err == nil || !strings.Contains(err.Error(), "does not track") {
		t.Fatalf("want a refusal, got %v\n%s", err, out)
	}
}

// A path spelled in another letter case is judged as the file the disk
// opens, so it cannot slip an untracked file past Git.
func TestSync_RefusesAnUntrackedHomeFileSpelledInAnotherCase(t *testing.T) {
	home, project := dotfilesHomeProject(t)
	if _, err := os.Stat(filepath.Join(home, ".AWS")); err != nil {
		t.Skip("the disk tells letter case apart")
	}
	writeFile(t, filepath.Join(home, "notes", "rules", "a.md"), "TOPSECRET rule\n")
	for name, cfg := range map[string]string{
		"inline": "version: 1\ntargets: [codex]\nsync:\n  resolve-imports: inline\n",
		"source": "version: 1\ntargets: [claude]\nsources:\n  rules: ../../notes/RULES\n",
	} {
		t.Run(name, func(t *testing.T) {
			writeFile(t, filepath.Join(project, config.ConfigFileName), cfg)
			writeFile(t, filepath.Join(project, adapters.AgnosticEntryPointPath), "Notes.\n\n@../../.aws/CREDENTIALS\n")

			out, err := runCLI(t, "sync", "--gitignore=off")
			if err == nil {
				t.Fatalf("want a refusal, got success\n%s", out)
			}
			for _, file := range []string{"AGENTS.md", filepath.Join(".claude", "rules", "a.md")} {
				if data, _ := os.ReadFile(filepath.Join(project, file)); strings.Contains(string(data), "TOPSECRET") {
					t.Errorf("%s holds the secret", file)
				}
			}
		})
	}
}
