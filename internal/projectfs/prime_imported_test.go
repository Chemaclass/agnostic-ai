package projectfs

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/gitquery"
)

// countingGit puts a git on PATH that logs each check-ignore call, then
// runs the real one.
func countingGit(t *testing.T) (calls func() int) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("the counting git is a shell script")
	}
	real, err := exec.LookPath("git")
	if err != nil {
		t.Skip("no git")
	}
	bin, log := t.TempDir(), filepath.Join(t.TempDir(), "calls")
	script := "#!/bin/sh\ncase \"$*\" in *check-ignore*) echo x >> '" + log + "';; esac\nexec '" + real + "' \"$@\"\n"
	if err := os.WriteFile(filepath.Join(bin, "git"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	gitquery.Reset()
	t.Cleanup(gitquery.Reset)
	return func() int {
		data, _ := os.ReadFile(log)
		return strings.Count(string(data), "x")
	}
}

// Importing many distinct files must not start one Git process for each.
func TestPrimeImportedFiles_AsksGitOnceForManyImports(t *testing.T) {
	project := ignoredLinkProject(t)
	var files []string
	for i := range 40 {
		path := filepath.Join(project, fmt.Sprintf("f%d.md", i))
		if err := os.WriteFile(path, []byte("text\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		files = append(files, path)
	}
	calls := countingGit(t)
	defer PrimeImportedFiles(files, project)()
	for _, path := range files {
		if _, err := ReadImportedFile(path, project); err != nil {
			t.Fatal(err)
		}
	}
	if n := calls(); n != 1 {
		t.Fatalf("want one git check-ignore for 40 imports, got %d", n)
	}
}

// A primed answer is still an answer: an ignored file is refused.
func TestPrimeImportedFiles_StillRefusesAnIgnoredFile(t *testing.T) {
	project := ignoredLinkProject(t)
	secret := filepath.Join(project, ".env")
	if err := os.WriteFile(secret, []byte("API_KEY=abc\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	ok := filepath.Join(project, "ok.md")
	if err := os.WriteFile(ok, []byte("fine\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	gitquery.Reset()
	t.Cleanup(gitquery.Reset)
	defer PrimeImportedFiles([]string{secret, ok}, project)()
	if _, err := ReadImportedFile(secret, project); err == nil || !strings.Contains(err.Error(), "Git ignores") {
		t.Fatalf("want an ignored refusal, got %v", err)
	}
	if _, err := ReadImportedFile(ok, project); err != nil {
		t.Fatal(err)
	}
}

// A name created after the folder was listed must still be spelled as the
// disk lists it: the held listing is read again for a name it lacks.
func TestDiskSpelling_HeldListingDoesNotHideANewName(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "probe.md"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "PROBE.MD")); err != nil {
		t.Skip("the disk tells letter case apart")
	}
	defer holdDirListings()()
	if got := diskSpelling(filepath.Join(dir, "probe.md")); filepath.Base(got) != "probe.md" {
		t.Fatalf("got %s", got)
	}
	if err := os.WriteFile(filepath.Join(dir, "Real.md"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if got := diskSpelling(filepath.Join(dir, "real.md")); filepath.Base(got) != "Real.md" {
		t.Fatalf("want the listed spelling Real.md, got %s", filepath.Base(got))
	}
}

// A folder Git reads as a repository makes it fail, so a file below it is
// refused. Priming must not answer for it from the work tree above.
func TestPrimeImportedFiles_LeavesAFileBelowAGitLookAlikeToTheCheck(t *testing.T) {
	project := ignoredLinkProject(t)
	look := filepath.Join(project, "v")
	for _, dir := range []string{"objects", "refs"} {
		if err := os.MkdirAll(filepath.Join(look, dir), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink("refs/heads/main", filepath.Join(look, "HEAD")); err != nil {
		t.Skip(err)
	}
	file := filepath.Join(look, "k")
	if err := os.WriteFile(file, []byte("SECRET\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	gitquery.Reset()
	t.Cleanup(gitquery.Reset)
	_, alone := ReadImportedFile(file, project)
	gitquery.Reset()
	defer PrimeImportedFiles([]string{file}, project)()
	if _, primed := ReadImportedFile(file, project); (primed == nil) != (alone == nil) {
		t.Fatalf("primed read: %v, read alone: %v", primed, alone)
	}
}

// The include check of `explain --inputs` asks Git once, too.
func TestPrimeIncludedFiles_AsksGitOnceForManyIncludes(t *testing.T) {
	project := ignoredLinkProject(t)
	var files []string
	for i := range 40 {
		path := filepath.Join(project, fmt.Sprintf("g%d.md", i))
		if err := os.WriteFile(path, []byte("text\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		files = append(files, path)
	}
	calls := countingGit(t)
	defer PrimeIncludedFiles(files)()
	for _, path := range files {
		if err := CheckIgnoredInclude(path); err != nil {
			t.Fatal(err)
		}
	}
	if n := calls(); n != 1 {
		t.Fatalf("want one git check-ignore for 40 includes, got %d", n)
	}
}

// A preview copy holds no .git, so Git can only say "not a repository"
// for its files: many imports must not start a process each.
func TestPrimeImportedFiles_StartsNoGitOutsideAWorkTree(t *testing.T) {
	project, _ := linkProject(t)
	if out, err := exec.Command("git", "-C", project, "rev-parse", "--git-dir").CombinedOutput(); err == nil {
		t.Skipf("the temporary folder is inside a Git work tree: %s", out)
	}
	var files []string
	for i := range 40 {
		path := filepath.Join(project, fmt.Sprintf("h%d.md", i))
		if err := os.WriteFile(path, []byte("text\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		files = append(files, path)
	}
	calls := countingGit(t)
	defer PrimeImportedFiles(files, project)()
	for _, path := range files {
		if _, err := ReadImportedFile(path, project); err != nil {
			t.Fatal(err)
		}
	}
	if n := calls(); n != 0 {
		t.Fatalf("want no git check-ignore outside a work tree, got %d", n)
	}
}
