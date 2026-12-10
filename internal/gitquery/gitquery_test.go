package gitquery

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"
)

func git(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir, "-c", "user.name=t", "-c", "user.email=t@example.com", "-c", "commit.gpgsign=false"}, args...)...)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v: %s", args, err, out)
	}
}

func TestLayoutAt_WorkTreeAndSubfolder(t *testing.T) {
	Reset()
	dir := t.TempDir()
	git(t, dir, "init", "-q")
	must(t, os.MkdirAll(filepath.Join(dir, "sub"), 0o755))
	l, err := LayoutAt(filepath.Join(dir, "sub"))
	if err != nil {
		t.Fatal(err)
	}
	if !l.HasToplevel || l.Prefix != "sub/" || filepath.Base(l.CommonDir) != ".git" {
		t.Errorf("layout = %+v", l)
	}
}

func TestLayoutAt_BareRepositoryHasNoToplevel(t *testing.T) {
	Reset()
	dir := t.TempDir()
	git(t, dir, "init", "-q", "--bare")
	l, err := LayoutAt(dir)
	if err != nil {
		t.Fatal(err)
	}
	if l.HasToplevel || l.CommonDir == "" {
		t.Errorf("layout = %+v", l)
	}
	if _, err := Toplevel(dir); err == nil {
		t.Error("Toplevel of a bare repository succeeded")
	}
}

func TestLayoutAt_InsideGitDirHasNoToplevel(t *testing.T) {
	Reset()
	dir := t.TempDir()
	git(t, dir, "init", "-q")
	l, err := LayoutAt(filepath.Join(dir, ".git", "objects"))
	if err != nil {
		t.Fatal(err)
	}
	if l.HasToplevel || l.Toplevel != "" || filepath.Base(l.GitDir) != ".git" || filepath.Base(l.CommonDir) != ".git" {
		t.Errorf("layout = %+v", l)
	}
}

func TestLayoutAt_OutsideGitFails(t *testing.T) {
	Reset()
	t.Setenv("GIT_CEILING_DIRECTORIES", filepath.Dir(t.TempDir()))
	if _, err := LayoutAt(t.TempDir()); err == nil {
		t.Error("LayoutAt outside Git succeeded")
	}
}

func TestTracked_AnswerHoldsUntilReset(t *testing.T) {
	Reset()
	dir := t.TempDir()
	git(t, dir, "init", "-q")
	must(t, os.WriteFile(filepath.Join(dir, "a.txt"), []byte("a"), 0o644))
	if got, _ := Tracked(dir, "a.txt"); got {
		t.Fatal("untracked file reported tracked")
	}
	git(t, dir, "add", "a.txt")
	if got, _ := Tracked(dir, "a.txt"); got {
		t.Error("cached answer changed before Reset")
	}
	Reset()
	if got, err := Tracked(dir, "a.txt"); err != nil || !got {
		t.Errorf("after Reset: tracked=%v err=%v", got, err)
	}
}

func TestIgnored(t *testing.T) {
	Reset()
	dir := t.TempDir()
	git(t, dir, "init", "-q")
	must(t, os.WriteFile(filepath.Join(dir, ".gitignore"), []byte("out/\n"), 0o644))
	if !Ignored(dir, "out/") || Ignored(dir, "src/") {
		t.Error("Ignored disagrees with .gitignore")
	}
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func TestIgnoreMatches_MatchesOnlyThePatternsGiven(t *testing.T) {
	Reset()
	got, err := IgnoreMatches([]byte("/out/*\n!out/keep.md\n*.log\n"), []string{"out/a.md", "out/keep.md", "src/a.md", "src/x.log"})
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := got["out/a.md"]; !ok || len(got) != 2 {
		t.Errorf("IgnoreMatches = %v", got)
	}
	if _, ok := got["src/x.log"]; !ok {
		t.Errorf("IgnoreMatches = %v", got)
	}
	if got, err := IgnoreMatches(nil, []string{"a.md"}); err != nil || len(got) != 0 {
		t.Errorf("no patterns: %v, %v", got, err)
	}
}

func TestQueriesIgnoreHookRepositoryEnvironment(t *testing.T) {
	Reset()
	repo := t.TempDir()
	foreign := t.TempDir()
	git(t, repo, "init", "-q")
	git(t, foreign, "init", "-q")
	must(t, os.Mkdir(filepath.Join(repo, "sub"), 0o755))
	must(t, os.WriteFile(filepath.Join(repo, "sub", "tracked.txt"), []byte("x"), 0o644))
	git(t, repo, "add", "sub/tracked.txt")
	must(t, os.WriteFile(filepath.Join(repo, ".gitignore"), []byte("ignored.local\n"), 0o644))
	must(t, os.WriteFile(filepath.Join(foreign, ".git", "info", "exclude"), []byte("*.md\n"), 0o644))
	t.Setenv("GIT_DIR", filepath.Join(foreign, ".git"))
	t.Setenv("GIT_WORK_TREE", foreign)
	t.Setenv("GIT_COMMON_DIR", filepath.Join(foreign, ".git"))
	t.Setenv("GIT_INDEX_FILE", filepath.Join(foreign, ".git", "index"))
	layout, err := LayoutAtFresh(t.Context(), filepath.Join(repo, "sub"))
	if err != nil {
		t.Fatal(err)
	}
	actualDir, err := os.Stat(layout.GitDir)
	if err != nil {
		t.Fatal(err)
	}
	expectedDir, err := os.Stat(filepath.Join(repo, ".git"))
	if err != nil {
		t.Fatal(err)
	}
	if layout.Prefix != "sub/" || !os.SameFile(actualDir, expectedDir) {
		t.Errorf("layout = %+v", layout)
	}
	tracked, err := Tracked(repo, "sub/tracked.txt")
	if err != nil || !tracked {
		t.Errorf("tracked = %v, %v", tracked, err)
	}
	if !Ignored(repo, "ignored.local") {
		t.Error("repository ignore not applied")
	}
	matched, err := IgnoreMatches([]byte("foo\n"), []string{"foo", "a.md"})
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := matched["foo"]; !ok || len(matched) != 1 {
		t.Errorf("matched = %v", matched)
	}
}

func TestTrackedAndIgnored_HandlePathsStartingWithDash(t *testing.T) {
	Reset()
	dir := t.TempDir()
	git(t, dir, "init", "-q")
	name := "--tracked.txt"
	must(t, os.WriteFile(filepath.Join(dir, name), []byte("tracked"), 0o644))
	git(t, dir, "add", "--", name)
	tracked, err := Tracked(dir, name)
	if err != nil || !tracked {
		t.Errorf("tracked = %v, %v", tracked, err)
	}
	must(t, os.WriteFile(filepath.Join(dir, ".gitignore"), []byte("--ignored.txt\n"), 0o644))
	if !Ignored(dir, "--ignored.txt") {
		t.Error("ignored path starting with dash was not matched")
	}
}

func TestOriginURL_ReadsTheOriginRemoteOrNothing(t *testing.T) {
	if got := OriginURL(t.TempDir()); got != "" {
		t.Errorf("outside a repository OriginURL = %q, want empty", got)
	}
	dir := t.TempDir()
	git(t, dir, "init", "-q")
	if got := OriginURL(dir); got != "" {
		t.Errorf("without an origin OriginURL = %q, want empty", got)
	}
	git(t, dir, "remote", "add", "origin", "git@github.com:octo/hello.git")
	must(t, os.MkdirAll(filepath.Join(dir, "sub"), 0o755))
	if got := OriginURL(filepath.Join(dir, "sub")); got != "git@github.com:octo/hello.git" {
		t.Errorf("OriginURL = %q, want the origin remote", got)
	}
}

func TestIgnoreMatches_NamesThePatternAndLine(t *testing.T) {
	Reset()
	got, err := IgnoreMatches([]byte("# out\n/out/*\n!out/keep.md\n*.log\n"), []string{"out/a.md", "out/keep.md", "src/a.md", "src/x.log"})
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]IgnoreMatch{"out/a.md": {Line: 2, Pattern: "/out/*"}, "src/x.log": {Line: 4, Pattern: "*.log"}}
	if len(got) != len(want) {
		t.Errorf("IgnoreMatches = %v, want %v", got, want)
	}
	for path, m := range want {
		if got[path] != m {
			t.Errorf("%s: got %+v, want %+v", path, got[path], m)
		}
	}
}

// Git reports the last matching line, so a negation is skipped only when
// it is the deciding match.
func TestIgnoreMatches_ReportsTheDecidingPattern(t *testing.T) {
	Reset()
	for name, tc := range map[string]struct {
		patterns string
		want     IgnoreMatch
	}{
		"re-ignored after a negation":       {"/out/*\n!out/keep.md\n*.md\n", IgnoreMatch{Line: 3, Pattern: "*.md"}},
		"negation under an ignored folder":  {"out/\n!out/keep.md\n", IgnoreMatch{Line: 1, Pattern: "out/"}},
		"escaped bang is a literal pattern": {"\\!keep.md\nout/keep.md\n", IgnoreMatch{Line: 2, Pattern: "out/keep.md"}},
	} {
		t.Run(name, func(t *testing.T) {
			got, err := IgnoreMatches([]byte(tc.patterns), []string{"out/keep.md"})
			if err != nil {
				t.Fatal(err)
			}
			if got["out/keep.md"] != tc.want {
				t.Errorf("got %+v, want %+v", got["out/keep.md"], tc.want)
			}
		})
	}
}

func TestPrimeIgnored_AnswersAsIgnoredWouldPerRepository(t *testing.T) {
	Reset()
	t.Cleanup(Reset)
	dir := t.TempDir()
	git(t, dir, "init", "-q")
	must(t, os.WriteFile(filepath.Join(dir, ".gitignore"), []byte(".env\n"), 0o644))
	nested := filepath.Join(dir, "pack")
	git(t, dir, "init", "-q", "pack")
	must(t, os.WriteFile(filepath.Join(nested, ".gitignore"), []byte("secret.md\n"), 0o644))
	outside := filepath.Join(t.TempDir(), ".env")
	paths := []string{
		filepath.Join(dir, ".env"),
		filepath.Join(dir, "docs", "notes.md"),
		filepath.Join(nested, "secret.md"),
		filepath.Join(nested, ".env"), // the nested repository does not ignore it
		outside,
	}
	PrimeIgnored(paths)
	for _, path := range paths[:4] {
		if !ignored.has(filepath.Dir(path) + "\x00" + path) {
			t.Errorf("%s: not primed", path)
		}
	}
	// Outside any work tree Git fails, and Ignored reads that failure as
	// "not ignored", so the primed answer is that, without a process.
	if !ignored.has(filepath.Dir(outside) + "\x00" + outside) {
		t.Error("a path outside any work tree was left to its own Git process")
	}
	primed := map[string]bool{}
	for _, path := range paths {
		primed[path] = Ignored(filepath.Dir(path), path)
	}
	Reset()
	for _, path := range paths {
		if fresh := Ignored(filepath.Dir(path), path); fresh != primed[path] {
			t.Errorf("%s: primed %v, asked alone %v", path, primed[path], fresh)
		}
	}
}

// An import preview asks about its copy as the project: a primed answer
// lands where Ignored looks for it.
func TestPrimeIgnored_AnswersForAProjectCopy(t *testing.T) {
	Reset()
	t.Cleanup(Reset)
	project := t.TempDir()
	git(t, project, "init", "-q")
	must(t, os.WriteFile(filepath.Join(project, ".gitignore"), []byte(".env\n"), 0o644))
	copyRoot := t.TempDir()
	queries := (&Query{}).WithCopy(copyRoot, project)
	secret := filepath.Join(copyRoot, ".env")
	queries.PrimeIgnored([]string{secret})
	t.Setenv("PATH", t.TempDir()) // no Git: only a primed answer says ignored
	if !queries.Ignored(filepath.Dir(secret), secret) {
		t.Error("the copy's .env was not answered from the primed project")
	}
}

// Git on macOS precomposes a decomposed accent in a command-line path
// but not in one read from --stdin, so a primed answer would let a
// decomposed folder name slip past a precomposed ignore line. Such a
// path is left for Ignored to ask on its own.
func TestPrimeIgnored_LeavesNamesOutsideASCIIToIgnored(t *testing.T) {
	Reset()
	t.Cleanup(Reset)
	dir := t.TempDir()
	git(t, dir, "init", "-q")
	must(t, os.WriteFile(filepath.Join(dir, ".gitignore"), []byte("Société/.env\n"), 0o644))
	folder := filepath.Join(dir, "Société")
	must(t, os.MkdirAll(folder, 0o755))
	secret := filepath.Join(folder, ".env")
	must(t, os.WriteFile(secret, []byte("API_KEY=abc\n"), 0o644))
	PrimeIgnored([]string{secret})
	if ignored.has(filepath.Dir(secret) + "\x00" + secret) {
		t.Error("a name outside ASCII was primed")
	}
	alone := Ignored(filepath.Dir(secret), secret)
	Reset()
	if runtime.GOOS == "darwin" && !alone {
		t.Error("Git precomposes the command-line name on macOS, so the file is ignored")
	}
}

func TestIgnoredOrFail_ReportsAFailureOnlyInsideAWorkTree(t *testing.T) {
	Reset()
	t.Cleanup(Reset)
	dir := t.TempDir()
	git(t, dir, "init", "-q")
	must(t, os.WriteFile(filepath.Join(dir, ".gitignore"), []byte(".env\n"), 0o644))
	if yes, err := IgnoredOrFail(dir, ".env"); !yes || err != nil {
		t.Errorf("ignored file: got %v, %v", yes, err)
	}
	if yes, err := IgnoredOrFail(dir, "notes.md"); yes || err != nil {
		t.Errorf("not ignored file: got %v, %v", yes, err)
	}
	// Git reads a bare-looking folder in the work tree as a repository
	// and fails there instead of answering.
	sub := filepath.Join(dir, "sub")
	git(t, dir, "init", "-q", "--bare", sub)
	if yes, err := IgnoredOrFail(sub, filepath.Join(sub, ".env")); yes || err == nil {
		t.Errorf("bare-looking folder in a work tree: want a failure, got %v, %v", yes, err)
	}
	if Ignored(sub, filepath.Join(sub, ".env")) {
		t.Error("Ignored counts a failure as ignored")
	}
	// A bare repository outside any work tree has no ignored files.
	outside := t.TempDir()
	if inWorkTree(outside) {
		t.Skip("the temporary folder is inside a Git work tree")
	}
	bare := filepath.Join(outside, "bare")
	git(t, filepath.Dir(bare), "init", "-q", "--bare", bare)
	if yes, err := IgnoredOrFail(bare, filepath.Join(bare, ".env")); yes || err != nil {
		t.Errorf("bare repository outside a work tree: got %v, %v", yes, err)
	}
	if yes, err := IgnoredOrFail(t.TempDir(), ".env"); yes || err != nil {
		t.Errorf("outside Git: got %v, %v", yes, err)
	}
}

// A preview copy holds no .git, so Git answers "not a repository" for each
// of its files: that answer costs no process when primed.
func TestPrimeIgnored_AnswersAFileOutsideAnyWorkTreeWithoutGit(t *testing.T) {
	Reset()
	t.Cleanup(Reset)
	dir := t.TempDir()
	var paths []string
	for i := range 20 {
		path := filepath.Join(dir, "d", fmt.Sprintf("f%d.md", i))
		must(t, os.MkdirAll(filepath.Dir(path), 0o755))
		must(t, os.WriteFile(path, nil, 0o644))
		paths = append(paths, path)
	}
	PrimeIgnored(paths)
	t.Setenv("PATH", t.TempDir()) // no Git: only a primed answer answers
	for _, path := range paths {
		if Ignored(filepath.Dir(path), path) {
			t.Errorf("%s: a file outside a work tree is not ignored", path)
		}
		if _, err := IgnoredOrFail(filepath.Dir(path), path); err != nil {
			t.Errorf("%s: %v", path, err)
		}
	}
	if !ignored.has(filepath.Dir(paths[0]) + "\x00" + paths[0]) {
		t.Error("the answer was not primed")
	}
}

// Where Git could still find a repository from the folder, its answer is
// not "not a repository": the path is left to its own check.
func TestPrimeIgnored_LeavesAPathWhereGitCouldFindARepository(t *testing.T) {
	Reset()
	t.Cleanup(Reset)
	root := t.TempDir()
	// A repository below a folder named .git.
	proj := filepath.Join(root, "x", ".git", "proj")
	must(t, os.MkdirAll(proj, 0o755))
	git(t, proj, "init", "-q")
	must(t, os.WriteFile(filepath.Join(proj, ".gitignore"), []byte(".env\n"), 0o644))
	env := filepath.Join(proj, ".env")
	must(t, os.WriteFile(env, nil, 0o644))
	// A folder that looks like a Git folder, with no .git entry above.
	bare := filepath.Join(root, "bare")
	git(t, root, "init", "-q", "--bare", bare)
	file := filepath.Join(bare, "sub", "f.md")
	must(t, os.MkdirAll(filepath.Dir(file), 0o755))
	must(t, os.WriteFile(file, nil, 0o644))
	PrimeIgnored([]string{env, file})
	for _, path := range []string{env, file} {
		if ignored.has(filepath.Dir(path)+"\x00"+path) && !Ignored(filepath.Dir(path), path) {
			// primed as not ignored: it must equal the fresh answer
			fresh := ignoredFresh(filepath.Dir(path), path)
			if fresh.ignored {
				t.Errorf("%s: primed as not ignored, asked alone it is ignored", path)
			}
		}
	}
	if !Ignored(filepath.Dir(env), env) {
		t.Errorf("%s: a repository below a .git-named folder must still answer ignored", env)
	}
}
