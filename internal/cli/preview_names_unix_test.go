//go:build unix

package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/testutil"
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

// A file sync would adopt, and a plan line, name the path quoted.
func TestSyncUser_AnAdoptionAndAPlanWithControlsAreQuoted(t *testing.T) {
	_, source := userAgentTestHome(t)
	writeFile(t, filepath.Join(source, "skills", hostileFullName, "SKILL.md"), "---\ndescription: d\n---\nbody\n")
	out, warnings, err := runUserAgentTest("--only", "claude", "--plan")
	if err != nil {
		t.Fatalf("--plan: %v\n%s", err, warnings)
	}
	wantQuotedName(t, "the plan", out+warnings)
	if _, warnings, err := runUserAgentTest("--only", "claude"); err != nil {
		t.Fatalf("sync: %v\n%s", err, warnings)
	}
	// A lost state file leaves the written skill to be adopted.
	if err := os.Remove(filepath.Join(source, "state", "global.json")); err != nil {
		t.Fatal(err)
	}

	for _, args := range [][]string{{"--only", "claude", "--dry-run"}, {"--only", "claude"}} {
		out, warnings, err := runUserAgentTest(args...)
		if err != nil {
			t.Fatalf("%v: %v\n%s", args, err, warnings)
		}
		if !strings.Contains(out+warnings, "adopt") {
			t.Fatalf("%v adopts nothing:\n%q", args, out+warnings)
		}
		wantQuotedName(t, strings.Join(args, " "), out+warnings)
	}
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

// The import preview diff quotes a changed line that holds characters a
// terminal acts on, and prints other lines as they are (#4794).
func TestImportDryRunDiff_QuotesALineWithControls(t *testing.T) {
	root := testutil.TempCwd(t)
	silence(t)
	writeFile(t, filepath.Join(root, "agnostic-ai.yaml"), "version: 1\ntargets: [gemini]\n")
	writeFile(t, filepath.Join(root, "AGENTS.md"), "# Notes\n")
	writeFile(t, filepath.Join(root, ".claude", "rules", "r.md"), "Plain line, 10 km.\nclear "+hostileName+"\n")

	out, err := runDryRun(t, "import", "claude", "--dry-run", "--diff")
	if err != nil {
		t.Fatalf("import --dry-run --diff: %v\n%s", err, out)
	}
	wantQuotedName(t, "the import diff", out)
	if !strings.Contains(out, "+Plain line, 10 km.\n") {
		t.Errorf("the diff changed a plain line:\n%q", out)
	}
}

// The migrate preview diff quotes a changed line that holds characters a
// terminal acts on (#4794).
func TestMigrateDryRun_QuotesALineWithControls(t *testing.T) {
	dir := migrationFixture(t, "hooks-portable-events")
	silence(t)
	hook := filepath.Join(dir, ".agnostic-ai", "hooks", "no-force-push.yaml")
	// YAML refuses most controls; a bidi override is one it takes.
	writeFile(t, hook, strings.Replace(readFile(t, hook), "# the tool call, before it runs", "# reversed \u202etxt", 1))

	out, err := runCLI(t, "migrate", "--only", "hooks", "--dry-run")
	if err != nil {
		t.Fatalf("migrate --dry-run: %v\n%s", err, out)
	}
	wantNoRawControl(t, "the migrate diff", out)
	if !strings.Contains(out, `\u202e`) {
		t.Errorf("the migrate diff does not show the changed line quoted:\n%q", out)
	}
	if !strings.Contains(out, "would rewrite .agnostic-ai/hooks/no-force-push.yaml") {
		t.Errorf("the hook is not rewritten:\n%s", out)
	}
}

// The note that a migration removes a literal value names the file
// quoted (#4794).
func TestMigrateDryRun_TheLiteralNoteQuotesAPathWithControls(t *testing.T) {
	dir := newProject(t)
	captureLogOut(t)
	writeFile(t, filepath.Join(dir, "agnostic-ai.yaml"), "version: 1\ntargets: [claude]\n")
	writeFile(t, filepath.Join(dir, ".agnostic-ai", "mcps", hostileName+".yaml"), "name: api\ncommand: api-mcp\nenv:\n  API_TOKEN: sk-abcdefghijklmnopqrstuvwxyz123456\n")

	out, err := runCLI(t, "migrate", "--dry-run", "--only", "secrets")
	if err != nil {
		t.Fatalf("migrate --dry-run: %v\n%s", err, out)
	}
	if !strings.Contains(out, "removes the literal value") {
		t.Fatalf("no literal note:\n%q", out)
	}
	wantQuotedName(t, "the migrate note", out)
}
