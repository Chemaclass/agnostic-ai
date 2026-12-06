package gitquery

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// With the .gitignore a copy holds, Git answers as it would once the
// real run wrote that file into the project: its lines come after the
// project's own, a deeper .gitignore still wins, a tracked file is never
// ignored, and the project's file is left as it was.
func TestReadIgnoreFileFrom_AnswersWithTheCopysGitignore(t *testing.T) {
	for _, sub := range []string{"", "app"} {
		name := "project at the top level"
		if sub != "" {
			name = "project below the top level"
		}
		t.Run(name, func(t *testing.T) {
			Reset()
			repo := t.TempDir()
			git(t, repo, "init", "-q")
			project := filepath.Join(repo, sub)
			write := func(path, text string) {
				t.Helper()
				must(t, os.MkdirAll(filepath.Dir(path), 0o755))
				must(t, os.WriteFile(path, []byte(text), 0o644))
			}
			own := "!kept.md\n"
			write(filepath.Join(project, ".gitignore"), own)
			write(filepath.Join(project, "deep", ".gitignore"), "!open.md\n")
			write(filepath.Join(project, "tracked", "notes.md"), "x")
			git(t, repo, "add", "-f", filepath.Join(sub, "tracked", "notes.md"))
			copyRoot := t.TempDir()
			write(filepath.Join(copyRoot, ".gitignore"), own+"kept.md\n*.md\n/local/\n")

			want := map[string]bool{
				"kept.md":            true,
				"deep/open.md":       false,
				"deep/shut.md":       true,
				"tracked/notes.md":   false,
				"local/":             true,
				"local/inc.md":       true,
				"plain.txt":          false,
				"deep/sub/other.txt": false,
			}
			clear := ReadIgnoreFileFrom(copyRoot, project)
			for rel, ignored := range want {
				path := filepath.Join(project, filepath.FromSlash(rel))
				if strings.HasSuffix(rel, "/") {
					path += string(filepath.Separator)
				}
				got, err := IgnoredOrFail(project, path)
				if err != nil || got != ignored {
					t.Errorf("IgnoredOrFail(%s) = %v, %v; want %v", rel, got, err, ignored)
				}
			}
			clear()
			Reset()
			if Ignored(project, filepath.Join(project, "local", "inc.md")) {
				t.Error("the copy's .gitignore still answers after it was let go")
			}
			if data, err := os.ReadFile(filepath.Join(project, ".gitignore")); err != nil || string(data) != own {
				t.Errorf("the project's .gitignore changed: %q, %v", data, err)
			}
		})
	}
}

// A copy whose .gitignore matches the project's asks Git as before.
func TestReadIgnoreFileFrom_SameFileAsksTheProject(t *testing.T) {
	Reset()
	project := t.TempDir()
	git(t, project, "init", "-q")
	must(t, os.WriteFile(filepath.Join(project, ".gitignore"), []byte("x.md\n"), 0o644))
	copyRoot := t.TempDir()
	must(t, os.WriteFile(filepath.Join(copyRoot, ".gitignore"), []byte("x.md\n"), 0o644))

	defer ReadIgnoreFileFrom(copyRoot, project)()
	if _, _, ok := plannedFor(filepath.Join(project, "x.md")); ok {
		t.Error("an unchanged .gitignore counts as planned")
	}
	if !Ignored(project, filepath.Join(project, "x.md")) {
		t.Error("x.md is not ignored")
	}
}
