package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestMigrate_CapabilitiesNamesKeptAliasesUnderTheRewrite(t *testing.T) {
	migrationFixture(t, "capabilities-agent-tools")
	silence(t)

	out, err := runCLI(t, "migrate", "--only", "capabilities")
	if err != nil {
		t.Fatalf("migrate: %v\n%s", err, out)
	}
	if strings.Contains(out, "skipped .agnostic-ai/agents/reviewer.md") {
		t.Errorf("a rewritten agent must not also read as skipped:\n%s", out)
	}
	want := "  rewrote .agnostic-ai/agents/reviewer.md\n    keeps Grep as an alias: no capability stands for it alone\n"
	if !strings.Contains(out, want) {
		t.Errorf("output misses %q:\n%s", want, out)
	}
}

func TestMigrate_CapabilitiesRerunSaysNothingForARewrittenSkill(t *testing.T) {
	migrationFixture(t, "capabilities-skill-tools")
	silence(t)

	if out, err := runCLI(t, "migrate", "--only", "capabilities"); err != nil {
		t.Fatalf("migrate: %v\n%s", err, out)
	}
	out, err := runCLI(t, "migrate", "--only", "capabilities")
	if err != nil {
		t.Fatalf("second migrate: %v\n%s", err, out)
	}
	if strings.Contains(out, "review/SKILL.md") {
		t.Errorf("second run names review/SKILL.md, which the first run rewrote:\n%s", out)
	}
}

// A comma-separated string is the form Claude Code skills use. It is
// rewritten like a list, so the skill does not stay a skip forever.
func TestMigrate_CapabilitiesRewritesACommaSeparatedAllowedToolsString(t *testing.T) {
	dir := newProject(t)
	silence(t)
	captureLogOut(t)
	writeFile(t, filepath.Join(dir, "agnostic-ai.yaml"), "version: 1\ntargets: [claude]\n")
	skill := filepath.Join(dir, ".agnostic-ai", "skills", "greet", "SKILL.md")
	writeFile(t, skill, "---\nname: greet\ndescription: Greet.\nallowed-tools: Read, Bash(git status:*)   # keep\n---\n\nHi.\n")
	quoted := filepath.Join(dir, ".agnostic-ai", "skills", "log", "SKILL.md")
	writeFile(t, quoted, "---\nname: log\ndescription: Log.\nallowed-tools: 'Bash(git log --format=%h,%s), WebFetch, WebSearch'\n---\n\nLog.\n")
	mustSync(t)

	out, err := runCLI(t, "migrate")
	if err != nil || strings.Contains(out, "is not a list") {
		t.Fatalf("migrate: %v\n%s", err, out)
	}
	for path, want := range map[string]string{
		skill:  "---\nname: greet\ndescription: Greet.\nallowed-tools: read, shell(git status:*)   # keep\n---\n\nHi.\n",
		quoted: "---\nname: log\ndescription: Log.\nallowed-tools: 'shell(git log --format=%h,%s), WebFetch, WebSearch'\n---\n\nLog.\n",
	} {
		if got, _ := os.ReadFile(path); string(got) != want {
			t.Errorf("%s =\n%s\nwant\n%s", path, got, want)
		}
	}
	if out, err := runCLI(t, "sync", "--check", "--gitignore=off"); err != nil {
		t.Errorf("sync --check after migrate: %v\n%s", err, out)
	}
	if out, err := runCLI(t, "migrate"); err != nil || !strings.Contains(out, "no migrations apply") {
		t.Errorf("a second run must find nothing: %v\n%s", err, out)
	}
}

func TestMigrate_ListCountsOnlyFilesLeftAsWritten(t *testing.T) {
	migrationFixture(t, "capabilities-agent-tools")
	silence(t)

	out, _ := runCLI(t, "migrate", "--list")
	if !strings.Contains(out, "capabilities-agent-tools (0.79.0): rewrite an agent's tools: as can:, with neutral capability names: 2 to rewrite, 1 skipped") {
		t.Errorf("--list counts a rewritten file as skipped:\n%s", out)
	}
}
