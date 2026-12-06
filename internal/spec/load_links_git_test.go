package spec

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/gitquery"
	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

// countCheckIgnore puts a git wrapper first on PATH that logs each run,
// and returns a func counting the check-ignore runs so far.
func countCheckIgnore(t *testing.T) func() int {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("the counting wrapper is a shell script")
	}
	real, err := exec.LookPath("git")
	if err != nil {
		t.Skip("git not found")
	}
	bin := t.TempDir()
	log := filepath.Join(t.TempDir(), "git.log")
	testutil.WriteFile(t, log, "")
	script := "#!/bin/sh\necho \"$*\" >> '" + log + "'\nexec '" + real + "' \"$@\"\n"
	if err := os.WriteFile(filepath.Join(bin, "git"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	gitquery.Reset()
	t.Cleanup(gitquery.Reset)
	return func() int {
		data, err := os.ReadFile(log)
		if err != nil {
			t.Fatal(err)
		}
		return strings.Count(string(data), "check-ignore")
	}
}

// linkedRulesProject is a Git project ignoring .env, with n tracked
// rule files under docs/ linked into the rules folder.
func linkedRulesProject(t *testing.T, n int) string {
	t.Helper()
	testutil.HideUserGitSettings(t)
	project := t.TempDir()
	if out, err := exec.Command("git", "-C", project, "init", "-q").CombinedOutput(); err != nil {
		t.Skipf("git init: %v\n%s", err, out)
	}
	testutil.WriteFile(t, filepath.Join(project, ".gitignore"), ".env\n")
	testutil.WriteFile(t, filepath.Join(project, ".env"), "API_KEY=abc\n")
	rules := filepath.Join(project, ".agnostic-ai", "rules")
	for i := range n {
		name := "r" + strconv.Itoa(i) + ".md"
		testutil.WriteFile(t, filepath.Join(project, "docs", name), "---\ndescription: Rule\n---\nBody.\n")
		testutil.SymlinkOrSkip(t, filepath.Join("..", "..", "docs", name), filepath.Join(rules, name))
	}
	return project
}

func loadRules(project string) (Bundle, error) {
	return LoadBundle(project, &config.Config{Sources: config.Sources{Rules: ".agnostic-ai/rules"}})
}

func TestLoad_AsksGitOnceForEveryLinkedSpec(t *testing.T) {
	project := linkedRulesProject(t, 12)
	runs := countCheckIgnore(t)
	b, err := loadRules(project)
	if err != nil {
		t.Fatal(err)
	}
	if len(b.Rules) != 12 {
		t.Fatalf("want 12 rules, got %d", len(b.Rules))
	}
	if got := runs(); got != 1 {
		t.Errorf("want one git check-ignore for 12 linked specs, got %d", got)
	}
}

// A user ignore file adds one run for the repository: the price of
// checking the user's own rules.
func TestLoad_AsksGitTwiceWhenTheUserHasAnIgnoreFile(t *testing.T) {
	project := linkedRulesProject(t, 12)
	runs := countCheckIgnore(t)
	xdg := t.TempDir()
	testutil.WriteFile(t, filepath.Join(xdg, "git", "ignore"), "*.swp\n")
	t.Setenv("XDG_CONFIG_HOME", xdg)
	gitquery.Reset()
	if _, err := loadRules(project); err != nil {
		t.Fatal(err)
	}
	if got := runs(); got != 2 {
		t.Errorf("want two git check-ignore with a user ignore file, got %d", got)
	}
}

func TestLoad_StartsNoGitWithoutLinks(t *testing.T) {
	project := linkedRulesProject(t, 0)
	testutil.WriteFile(t, filepath.Join(project, ".agnostic-ai", "rules", "plain.md"), "---\ndescription: Rule\n---\nBody.\n")
	runs := countCheckIgnore(t)
	if _, err := loadRules(project); err != nil {
		t.Fatal(err)
	}
	if got := runs(); got != 0 {
		t.Errorf("want no git check-ignore without links, got %d", got)
	}
}

func TestLoad_RefusesALinkToAnIgnoredFileAfterOneGitRun(t *testing.T) {
	project := linkedRulesProject(t, 3)
	link := filepath.Join(project, ".agnostic-ai", "rules", "env.md")
	testutil.SymlinkOrSkip(t, filepath.Join("..", "..", ".env"), link)
	runs := countCheckIgnore(t)
	_, err := loadRules(project)
	if err == nil || !strings.Contains(err.Error(), "which Git ignores and may hold secrets; replace it with a copy of the file") {
		t.Fatalf("want the ignored-target refusal, got %v", err)
	}
	if got := runs(); got != 1 {
		t.Errorf("want one git check-ignore, got %d", got)
	}
}

// Each repository answers for its own files: one run each.
func TestLoad_AsksEachRepositoryOnce(t *testing.T) {
	project := linkedRulesProject(t, 3)
	nested := filepath.Join(project, "vendor", "pack")
	if out, err := exec.Command("git", "init", "-q", nested).CombinedOutput(); err != nil {
		t.Fatalf("git init: %v\n%s", err, out)
	}
	testutil.WriteFile(t, filepath.Join(nested, ".gitignore"), "secret.md\n")
	testutil.WriteFile(t, filepath.Join(nested, "secret.md"), "---\ndescription: Rule\n---\nAPI_KEY=abc\n")
	testutil.WriteFile(t, filepath.Join(nested, "shared.md"), "---\ndescription: Rule\n---\nBody.\n")
	rules := filepath.Join(project, ".agnostic-ai", "rules")
	testutil.SymlinkOrSkip(t, filepath.Join("..", "..", "vendor", "pack", "shared.md"), filepath.Join(rules, "shared.md"))
	runs := countCheckIgnore(t)
	if _, err := loadRules(project); err != nil {
		t.Fatal(err)
	}
	if got := runs(); got != 2 {
		t.Errorf("want one git check-ignore per repository, got %d", got)
	}
	testutil.SymlinkOrSkip(t, filepath.Join("..", "..", "vendor", "pack", "secret.md"), filepath.Join(rules, "secret.md"))
	gitquery.Reset()
	if _, err := loadRules(project); err == nil || !strings.Contains(err.Error(), "which Git ignores") {
		t.Errorf("the nested repository's ignored file must be refused, got %v", err)
	}
}

// A spec folder linked from elsewhere is walked at its target.
func TestLoad_AsksGitOnceThroughALinkedSpecFolder(t *testing.T) {
	project := linkedRulesProject(t, 4)
	shared := filepath.Join(project, "shared-specs")
	if err := os.Rename(filepath.Join(project, ".agnostic-ai"), shared); err != nil {
		t.Fatal(err)
	}
	testutil.SymlinkOrSkip(t, "shared-specs", filepath.Join(project, ".agnostic-ai"))
	runs := countCheckIgnore(t)
	b, err := loadRules(project)
	if err != nil {
		t.Fatal(err)
	}
	if len(b.Rules) != 4 {
		t.Fatalf("want 4 rules, got %d", len(b.Rules))
	}
	if got := runs(); got != 1 {
		t.Errorf("want one git check-ignore, got %d", got)
	}
}
