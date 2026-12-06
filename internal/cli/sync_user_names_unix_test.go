//go:build unix

package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A user skill folder named with characters a terminal acts on is
// quoted in each user-scope line that names its output path (#4794).
func TestSyncUser_PathsWithControlsAreQuoted(t *testing.T) {
	home, source := userAgentTestHome(t)
	src := filepath.Join(source, "skills", hostileFullName, "SKILL.md")
	writeFile(t, src, "---\ndescription: d\n---\nbody\n")

	for _, args := range [][]string{
		{"--only", "claude", "--dry-run"},
		{"--only", "claude", "--dry-run", "--diff"},
	} {
		out, warnings, err := runUserAgentTest(args...)
		if err != nil {
			t.Fatalf("%v: %v\n%s", args, err, warnings)
		}
		wantQuotedName(t, strings.Join(args, " "), out+warnings)
	}
	out, warnings, err := runUserAgentTest("--only", "claude", "-v")
	if err != nil {
		t.Fatalf("sync: %v\n%s", err, warnings)
	}
	wantQuotedName(t, "the verbose summary", out+warnings)

	skill := filepath.Join(home, ".claude", "skills", hostileFullName, "SKILL.md")
	if _, err := os.Stat(skill); err != nil {
		t.Fatalf("sync did not write the skill under its name: %v", err)
	}
	writeFile(t, skill, "edited by hand\n")
	out, warnings, err = runUserAgentTest("--only", "claude", "--check")
	if err == nil {
		t.Fatal("--check passed a hand-edited file")
	}
	wantQuotedName(t, "the check report", out+warnings)
}

// A removal the preview names is quoted too.
func TestSyncUser_ARemovalWithControlsIsQuoted(t *testing.T) {
	home, source := userAgentTestHome(t)
	src := filepath.Join(source, "skills", hostileFullName, "SKILL.md")
	writeFile(t, src, "---\ndescription: d\n---\nbody\n")
	if _, warnings, err := runUserAgentTest("--only", "claude"); err != nil {
		t.Fatalf("sync: %v\n%s", err, warnings)
	}
	if err := os.RemoveAll(filepath.Dir(src)); err != nil {
		t.Fatal(err)
	}

	for _, args := range [][]string{
		{"--only", "claude", "--dry-run"},
		{"--only", "claude", "--dry-run", "--diff"},
	} {
		out, warnings, err := runUserAgentTest(args...)
		if err != nil {
			t.Fatalf("%v: %v\n%s", args, err, warnings)
		}
		wantQuotedName(t, strings.Join(args, " "), out+warnings)
		if !strings.Contains(out, "remove") {
			t.Errorf("%v does not name the removal:\n%q", args, out)
		}
	}
	if _, err := os.Stat(filepath.Join(home, ".claude", "skills", hostileFullName, "SKILL.md")); err != nil {
		t.Errorf("a preview removed the skill: %v", err)
	}
}
