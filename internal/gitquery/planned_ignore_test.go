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
func TestQueryWithPlannedIgnore_AnswersWithTheCopysGitignore(t *testing.T) {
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
			queries := (&Query{}).WithPlannedIgnore(copyRoot, project)
			for rel, ignored := range want {
				path := filepath.Join(project, filepath.FromSlash(rel))
				if strings.HasSuffix(rel, "/") {
					path += string(filepath.Separator)
				}
				got, err := queries.IgnoredOrFail(project, path)
				if err != nil || got != ignored {
					t.Errorf("IgnoredOrFail(%s) = %v, %v; want %v", rel, got, err, ignored)
				}
			}
			if Ignored(project, filepath.Join(project, "local", "inc.md")) {
				t.Error("the copy's .gitignore changed an ordinary lookup")
			}
			if data, err := os.ReadFile(filepath.Join(project, ".gitignore")); err != nil || string(data) != own {
				t.Errorf("the project's .gitignore changed: %q, %v", data, err)
			}
		})
	}
}

// A copy whose .gitignore matches the project's asks Git as before.
func TestQueryWithPlannedIgnore_SameFileAsksTheProject(t *testing.T) {
	Reset()
	project := t.TempDir()
	git(t, project, "init", "-q")
	must(t, os.WriteFile(filepath.Join(project, ".gitignore"), []byte("x.md\n"), 0o644))
	copyRoot := t.TempDir()
	must(t, os.WriteFile(filepath.Join(copyRoot, ".gitignore"), []byte("x.md\n"), 0o644))

	queries := (&Query{}).WithPlannedIgnore(copyRoot, project)
	if _, _, ok := queries.plannedFor(filepath.Join(project, "x.md")); ok {
		t.Error("an unchanged .gitignore counts as planned")
	}
	if !queries.Ignored(project, filepath.Join(project, "x.md")) {
		t.Error("x.md is not ignored")
	}
}

// A relative core.excludesFile is read from the top level, as the real
// run reads it, not from the scratch work tree.
func TestQueryWithPlannedIgnore_ReadsARelativeExcludesFileFromTheTop(t *testing.T) {
	Reset()
	project := t.TempDir()
	git(t, project, "init", "-q")
	git(t, project, "config", "core.excludesFile", "myexcludes")
	must(t, os.WriteFile(filepath.Join(project, "myexcludes"), []byte("secret/\n"), 0o644))
	copyRoot := t.TempDir()
	must(t, os.WriteFile(filepath.Join(copyRoot, ".gitignore"), []byte("/local/\n"), 0o644))

	queries := (&Query{}).WithPlannedIgnore(copyRoot, project)
	if got, err := queries.IgnoredOrFail(project, filepath.Join(project, "secret", "x.md")); err != nil || !got {
		t.Errorf("IgnoredOrFail(secret/x.md) = %v, %v; want true", got, err)
	}
}

// PrimeIgnored answers planned paths in one batch as IgnoredOrFail would
// answer each.
func TestPrimeIgnored_AnswersWithTheCopysGitignore(t *testing.T) {
	project := t.TempDir()
	git(t, project, "init", "-q")
	must(t, os.MkdirAll(filepath.Join(project, "deep"), 0o755))
	must(t, os.WriteFile(filepath.Join(project, "deep", ".gitignore"), []byte("!open.md\n"), 0o644))
	copyRoot := t.TempDir()
	must(t, os.WriteFile(filepath.Join(copyRoot, ".gitignore"), []byte("*.md\n/local/\n"), 0o644))
	queries := (&Query{}).WithPlannedIgnore(copyRoot, project)
	real, err := filepath.EvalSymlinks(project)
	must(t, err)
	var paths []string
	for _, rel := range []string{"a.md", "deep/open.md", "deep/shut.md", "local/x.txt", "plain.txt"} {
		paths = append(paths, filepath.Join(real, filepath.FromSlash(rel)))
	}
	want := map[string]bool{}
	Reset()
	for _, p := range paths {
		got, err := queries.IgnoredOrFail(filepath.Dir(p), p)
		must(t, err)
		want[p] = got
	}
	Reset()
	queries.PrimeIgnored(paths)
	for _, p := range paths {
		key := absKey(filepath.Dir(p)) + "\x00" + p
		project, text, _ := queries.plannedFor(p)
		if !ignored.has(plannedIgnoreKey(key, project, text)) {
			t.Errorf("PrimeIgnored left %s unanswered", p)
		}
		if got, err := queries.IgnoredOrFail(filepath.Dir(p), p); err != nil || got != want[p] {
			t.Errorf("after PrimeIgnored, IgnoredOrFail(%s) = %v, %v; want %v", p, got, err, want[p])
		}
	}
	if !want[paths[0]] || want[paths[1]] || !want[paths[2]] || !want[paths[3]] || want[paths[4]] {
		t.Errorf("answers = %v", want)
	}
}
