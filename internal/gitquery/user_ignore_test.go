package gitquery

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// userIgnoreRepo is a repository whose user ignores .env and secrets/
// globally and private.md in info/exclude, while the committed
// .gitignore re-includes all three with `!` lines (secrets/ only as a
// folder), ignores build/ and re-includes build/keep.md.
func userIgnoreRepo(t *testing.T) string {
	t.Helper()
	home := t.TempDir()
	excludes := filepath.Join(home, "ignore")
	must(t, os.WriteFile(excludes, []byte(".env\nsecrets/\n!keep.env\n"), 0o644))
	config := filepath.Join(home, "gitconfig")
	must(t, os.WriteFile(config, []byte("[core]\n\texcludesFile = "+filepath.ToSlash(excludes)+"\n"), 0o644))
	t.Setenv("GIT_CONFIG_GLOBAL", config)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	dir, err := filepath.EvalSymlinks(t.TempDir())
	must(t, err)
	git(t, dir, "init", "-q")
	must(t, os.WriteFile(filepath.Join(dir, ".git", "info", "exclude"), []byte("private.md\n"), 0o644))
	must(t, os.WriteFile(filepath.Join(dir, ".gitignore"), []byte("!.env\n!secrets/\n!private.md\nbuild/\n!build/keep.md\n!keep.env\n"), 0o644))
	for _, rel := range []string{".env", "secrets/token.txt", "private.md", "notes.md", "keep.env", "tracked.env"} {
		must(t, os.MkdirAll(filepath.Dir(filepath.Join(dir, rel)), 0o755))
		must(t, os.WriteFile(filepath.Join(dir, rel), []byte("x\n"), 0o644))
	}
	return dir
}

// A committed `!` line cannot re-include a file the user's own rules
// ignore, while a file no rule ignores still counts as not ignored, and
// the batched answer is the one Ignored gives alone.
func TestIgnoredOrFail_KeepsTheUsersOwnRulesOverACommittedNegation(t *testing.T) {
	Reset()
	t.Cleanup(Reset)
	dir := userIgnoreRepo(t)
	must(t, os.WriteFile(filepath.Join(dir, "tracked.env"), []byte("x\n"), 0o644))
	git(t, dir, "add", "-f", "tracked.env")

	want := map[string]bool{
		".env":              true,  // excludesFile, re-included by .gitignore
		"secrets/token.txt": true,  // a folder in excludesFile, re-included as a folder
		"private.md":        true,  // info/exclude, re-included by .gitignore
		"notes.md":          false, // no rule
		"keep.env":          false, // excludesFile re-includes it itself
		"tracked.env":       false, // Git tracks it
	}
	var paths []string
	for rel := range want {
		paths = append(paths, filepath.Join(dir, filepath.FromSlash(rel)))
	}
	for rel, w := range want {
		path := filepath.Join(dir, filepath.FromSlash(rel))
		got, err := IgnoredOrFail(filepath.Dir(path), path)
		if err != nil {
			t.Fatalf("%s: %v", rel, err)
		}
		if got != w {
			t.Errorf("%s: ignored = %v, want %v", rel, got, w)
		}
	}
	Reset()
	PrimeIgnored(paths)
	for rel, w := range want {
		path := filepath.Join(dir, filepath.FromSlash(rel))
		if !ignored.has(filepath.Dir(path) + "\x00" + path) {
			t.Errorf("%s: not primed", rel)
		}
		if got, _ := IgnoredOrFail(filepath.Dir(path), path); got != w {
			t.Errorf("%s: primed ignored = %v, want %v", rel, got, w)
		}
	}
}

// Ignored keeps Git's own answer, what Git would commit, so a file a
// committed `!` line re-includes is not ignored there.
func TestIgnored_KeepsGitsAnswerOverTheUsersOwnRules(t *testing.T) {
	Reset()
	t.Cleanup(Reset)
	dir := userIgnoreRepo(t)
	path := filepath.Join(dir, ".env")
	if Ignored(dir, path) {
		t.Errorf("Ignored(.env) = true, want Git's answer false")
	}
	if got, err := IgnoredOrFail(dir, path); err != nil || !got {
		t.Errorf("IgnoredOrFail(.env) = %v, %v, want true", got, err)
	}
}

// Git reads a relative core.excludesFile from the top of the work tree,
// whatever folder the question comes from.
func TestIgnoredOrFail_ReadsARelativeExcludesFileFromTheTopFolder(t *testing.T) {
	Reset()
	t.Cleanup(Reset)
	dir, err := filepath.EvalSymlinks(t.TempDir())
	must(t, err)
	git(t, dir, "init", "-q")
	git(t, dir, "config", "core.excludesFile", "myignore")
	must(t, os.WriteFile(filepath.Join(dir, "myignore"), []byte(".env\n"), 0o644))
	must(t, os.WriteFile(filepath.Join(dir, ".gitignore"), []byte("!.env\n"), 0o644))
	sub := filepath.Join(dir, "sub")
	must(t, os.MkdirAll(sub, 0o755))
	must(t, os.WriteFile(filepath.Join(sub, ".env"), []byte("x\n"), 0o644))
	t.Chdir(sub)
	path := filepath.Join(sub, ".env")
	if got, err := IgnoredOrFail(sub, path); err != nil || !got {
		t.Errorf("IgnoredOrFail = %v, %v, want true", got, err)
	}
}

// A folder asked by a relative path with a trailing separator is checked
// as a folder, even before it exists.
func TestIgnoredOrFail_ChecksAMissingFolderAsAFolder(t *testing.T) {
	Reset()
	t.Cleanup(Reset)
	dir := userIgnoreRepo(t)
	must(t, os.WriteFile(filepath.Join(dir, ".git", "info", "exclude"), []byte("newdir/\n"), 0o644))
	must(t, os.WriteFile(filepath.Join(dir, ".gitignore"), []byte("!newdir/\n"), 0o644))
	if got, err := IgnoredOrFail(dir, "newdir"+string(filepath.Separator)); err != nil || !got {
		t.Errorf("IgnoredOrFail(newdir/) = %v, %v, want true", got, err)
	}
}

// A path that cannot be placed below the work tree, as a spelling in
// another case on a disk that ignores case, is an error, not a pass.
func TestIgnoredOrFail_FailsOnAPathItCannotPlaceInTheWorkTree(t *testing.T) {
	Reset()
	t.Cleanup(Reset)
	dir := userIgnoreRepo(t)
	upper := strings.ToUpper(dir)
	if _, err := os.Stat(upper); err != nil || upper == dir {
		t.Skip("the disk tells case apart")
	}
	got, err := IgnoredOrFail(upper, filepath.Join(upper, ".env"))
	if err == nil && !got {
		t.Errorf("IgnoredOrFail through another case = false, nil, want ignored or an error")
	}
}

// A committed .gitignore marked skip-worktree, as a sparse checkout
// leaves one, is absent on disk, yet Git reads it from the index; its `!`
// line cannot re-include a file the user ignores either.
func TestIgnoredOrFail_KeepsTheUsersRulesOverASkipWorktreeGitignore(t *testing.T) {
	Reset()
	t.Cleanup(Reset)
	dir := userIgnoreRepo(t)
	must(t, os.Remove(filepath.Join(dir, ".gitignore")))
	sub := filepath.Join(dir, "sub")
	must(t, os.MkdirAll(sub, 0o755))
	must(t, os.WriteFile(filepath.Join(sub, ".gitignore"), []byte("!.env\n"), 0o644))
	git(t, dir, "add", "sub/.gitignore")
	git(t, dir, "update-index", "--skip-worktree", "sub/.gitignore")
	must(t, os.Remove(filepath.Join(sub, ".gitignore")))
	must(t, os.WriteFile(filepath.Join(sub, ".env"), []byte("x\n"), 0o644))

	path := filepath.Join(sub, ".env")
	if got, err := IgnoredOrFail(sub, path); err != nil || !got {
		t.Errorf("IgnoredOrFail = %v, %v, want true", got, err)
	}
	Reset()
	PrimeIgnored([]string{path})
	if got, err := IgnoredOrFail(sub, path); err != nil || !got {
		t.Errorf("primed IgnoredOrFail = %v, %v, want true", got, err)
	}
}

// A path that does not exist yet, below a folder spelled another way
// than Git spells the top folder (a link such as macOS's /var, or a
// Windows short name), is still placed in the work tree.
func TestIgnoredOrFail_PlacesAMissingPathBelowAFolderSpelledAnotherWay(t *testing.T) {
	Reset()
	t.Cleanup(Reset)
	real := userIgnoreRepo(t)
	alias := filepath.Join(t.TempDir(), "alias")
	if err := os.Symlink(real, alias); err != nil {
		t.Skipf("symlink: %v", err)
	}
	path := filepath.Join(alias, "deep", "sub", "other.txt")
	if got, err := IgnoredOrFail(alias, path); err != nil || got {
		t.Errorf("IgnoredOrFail(missing) = %v, %v, want false, nil", got, err)
	}
	path = filepath.Join(alias, "deep", ".env")
	if got, err := IgnoredOrFail(alias, path); err != nil || !got {
		t.Errorf("IgnoredOrFail(missing .env) = %v, %v, want true, nil", got, err)
	}
}

// A folder the user's rules match stays unignored while the repository
// tracks a file in it, as Git answers for the folder with the index, and
// a tracked name holding pattern characters is taken literally.
func TestIgnoredOrFail_KeepsATrackedFolderAndALiteralNameUnignored(t *testing.T) {
	Reset()
	t.Cleanup(Reset)
	dir := userIgnoreRepo(t)
	must(t, os.WriteFile(filepath.Join(dir, ".git", "info", "exclude"), []byte("shared/\na[1].md\n"), 0o644))
	must(t, os.WriteFile(filepath.Join(dir, ".gitignore"), []byte("!shared/\n!a[1].md\n"), 0o644))
	must(t, os.MkdirAll(filepath.Join(dir, "shared", "rules"), 0o755))
	must(t, os.WriteFile(filepath.Join(dir, "shared", "rules", "a.md"), []byte("x\n"), 0o644))
	must(t, os.WriteFile(filepath.Join(dir, "a[1].md"), []byte("x\n"), 0o644))
	must(t, os.WriteFile(filepath.Join(dir, "a1.md"), []byte("x\n"), 0o644))
	git(t, dir, "add", "-f", "shared/rules/a.md", "a1.md")
	git(t, dir, "add", "-f", "--", ":(literal)a[1].md")
	git(t, dir, "rm", "-q", "--cached", "a1.md")

	for _, rel := range []string{"shared/rules/", "shared/rules/a.md", "a[1].md"} {
		path := filepath.Join(dir, filepath.FromSlash(rel))
		if strings.HasSuffix(rel, "/") {
			path += string(filepath.Separator)
		}
		if got, err := IgnoredOrFail(dir, path); err != nil || got {
			t.Errorf("IgnoredOrFail(%s) = %v, %v, want false, nil", rel, got, err)
		}
	}
}
