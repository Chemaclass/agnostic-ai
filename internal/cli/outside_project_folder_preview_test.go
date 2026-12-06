package cli

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

// monorepoSourcesProject is a project in a subfolder of a repository
// whose rules come from a sibling folder holding a tracked rule.
func monorepoSourcesProject(t *testing.T) (repo, project string) {
	t.Helper()
	isolateGit(t)
	repo = testutil.TempCwd(t)
	silence(t)
	git(t, repo, "init", "-q")
	project = filepath.Join(repo, "app")
	writeFile(t, filepath.Join(repo, "shared", "rules", "a.md"), "---\nname: a\n---\nA.\n")
	git(t, repo, "add", "shared")
	writeFile(t, filepath.Join(project, config.ConfigFileName), "version: 1\ntargets: [claude]\ngitignore:\n  enabled: false\nsources:\n  rules: ../shared/rules\n")
	writeFile(t, filepath.Join(project, ".claude", "rules", "n.md"), "N.\n")
	return repo, project
}

// A preview ends as the run it plans when a source folder outside the
// project folder holds a file Git does not track (#4807).
func TestPreview_EndsAsTheRunForAnUntrackedFileInAnOutsideSourceFolder(t *testing.T) {
	for _, allow := range []bool{false, true} {
		for _, cmd := range [][]string{{"use", "claude"}, {"import", "claude"}} {
			t.Run(fmt.Sprintf("%s allow=%v", strings.Join(cmd, " "), allow), func(t *testing.T) {
				outcome := map[bool]string{}
				for _, dry := range []bool{true, false} {
					withoutUserAllowList(t)
					repo, project := monorepoSourcesProject(t)
					writeFile(t, filepath.Join(repo, "shared", "rules", "u.md"), "---\nname: u\n---\nU.\n")
					if allow {
						allowInUserConfig(t, filepath.Join(repo, "shared"))
					}
					enterAs(t, project)
					args := cmd
					if dry {
						args = append(append([]string{}, cmd...), "--dry-run")
					}
					_, err := runCLI(t, args...)
					outcome[dry] = "ok"
					if err != nil {
						outcome[dry] = "refused"
						if !strings.Contains(err.Error(), "does not track") {
							t.Errorf("%v: want an untracked refusal, got %v", args, err)
						}
					}
				}
				if outcome[true] != outcome[false] {
					t.Errorf("the preview %s, the run %s", outcome[true], outcome[false])
				}
				if cmd[0] == "use" && outcome[false] != map[bool]string{false: "refused", true: "ok"}[allow] {
					t.Errorf("use: want refused without the allow list and ok with it, got %s", outcome[false])
				}
			})
		}
	}
}

// Sync never opens a stray file in a source folder, such as .DS_Store,
// so it does not make the folder refused; a file of the kind sync reads
// does, ignored or not.
func TestSync_JudgesOnlyTheFilesItReadsInAnOutsideSourceFolder(t *testing.T) {
	for name, tc := range map[string]struct {
		file   string
		ignore string
		want   bool
	}{
		"an ignored .DS_Store":   {".DS_Store", ".DS_Store\n", true},
		"an untracked swap file": {".a.md.swp", "", true},
		"an untracked Thumbs.db": {"Thumbs.db", "", true},
		"an ignored rule":        {"secret.md", "secret.md\n", false},
		"an untracked rule":      {"draft.md", "", false},
	} {
		t.Run(name, func(t *testing.T) {
			withoutUserAllowList(t)
			repo, project := monorepoSourcesProject(t)
			if tc.ignore != "" {
				writeFile(t, filepath.Join(repo, ".gitignore"), tc.ignore)
				git(t, repo, "add", ".gitignore")
			}
			writeFile(t, filepath.Join(repo, "shared", "rules", tc.file), "---\nname: x\n---\nTOPSECRET\n")
			enterAs(t, project)

			out, err := runCLI(t, "sync")
			if tc.want && err != nil {
				t.Fatalf("want sync to pass, got %v\n%s", err, out)
			}
			if !tc.want && (err == nil || !strings.Contains(err.Error(), "does not track")) {
				t.Fatalf("want an untracked refusal, got %v\n%s", err, out)
			}
			if data := readTree(t, filepath.Join(project, ".claude")); strings.Contains(data, "TOPSECRET") {
				t.Errorf("a generated file holds the stray file")
			}
		})
	}
}

// A skill folder copies every file as an asset, so an untracked file of
// any name there still refuses the folder.
func TestSync_RefusesAnUntrackedAssetInAnOutsideSkillFolder(t *testing.T) {
	withoutUserAllowList(t)
	repo, project := monorepoSourcesProject(t)
	writeFile(t, filepath.Join(repo, "shared", "skills", "s", "SKILL.md"), "---\nname: s\ndescription: S.\n---\nS.\n")
	git(t, repo, "add", "shared")
	writeFile(t, filepath.Join(repo, ".gitignore"), ".env\n")
	writeFile(t, filepath.Join(repo, "shared", "skills", "s", ".env"), "TOKEN=x\n")
	writeFile(t, filepath.Join(project, config.ConfigFileName), "version: 1\ntargets: [claude]\ngitignore:\n  enabled: false\nsources:\n  skills: ../shared/skills\n")
	enterAs(t, project)

	out, err := runCLI(t, "sync")
	if err == nil || !strings.Contains(err.Error(), "does not track") {
		t.Fatalf("want an untracked refusal, got %v\n%s", err, out)
	}
}

func readTree(t *testing.T, dir string) string {
	t.Helper()
	var all strings.Builder
	_ = filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			data, _ := os.ReadFile(path)
			all.Write(data)
		}
		return nil
	})
	return all.String()
}
