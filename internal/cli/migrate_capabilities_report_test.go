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
	if !strings.Contains(out, "2 to rewrite, 1 skipped  capabilities-agent-tools ") {
		t.Errorf("--list counts a rewritten file as skipped:\n%s", out)
	}
}

// The new string is built from the skill as loaded. A tool the user took
// out of the file since then must not come back with the rewrite.
func TestMigrate_CapabilitiesDoesNotRestoreAToolRemovedSinceTheSkillWasLoaded(t *testing.T) {
	dir := newProject(t)
	silence(t)
	captureLogOut(t)
	writeFile(t, filepath.Join(dir, "agnostic-ai.yaml"), "version: 1\ntargets: [claude]\n")
	skill := filepath.Join(dir, ".agnostic-ai", "skills", "greet", "SKILL.md")
	writeFile(t, skill, "---\nname: greet\ndescription: Greet.\nallowed-tools: Read, Bash\n---\n\nHi.\n")
	cfg, b, err := loadProject(".")
	if err != nil {
		t.Fatal(err)
	}
	edited := "---\nname: greet\ndescription: Greet.\nallowed-tools: Read\n---\n\nHi.\n"
	writeFile(t, skill, edited)

	scope := loadedMigrationScope(".", cfg, b)
	pending := planMigrations(scope, []specMigration{capabilitiesSkillToolsMigration})
	if len(pending) != 1 || len(pending[0].changes) != 0 || len(pending[0].skips) != 1 || !strings.Contains(pending[0].skips[0].Reason, "changed since the skill was loaded; run migrate again") {
		t.Fatalf("a skill edited since the load must be a skip: %+v", pending)
	}
	if err := applyMigrations(scope, pending); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(skill); string(got) != edited {
		t.Errorf("the edited skill must stay as written, without Bash or shell:\n%s", got)
	}
}

// A string that already mixes a shared name with a Claude Code one is
// compared by the tools each side stands for, so it is rewritten too.
func TestMigrate_CapabilitiesRewritesAStringThatMixesSharedAndNativeNames(t *testing.T) {
	dir := newProject(t)
	silence(t)
	captureLogOut(t)
	writeFile(t, filepath.Join(dir, "agnostic-ai.yaml"), "version: 1\ntargets: [claude]\n")
	skill := filepath.Join(dir, ".agnostic-ai", "skills", "greet", "SKILL.md")
	writeFile(t, skill, "---\nname: greet\ndescription: Greet.\nallowed-tools: read, Bash\n---\n\nHi.\n")
	mustSync(t)

	if out, err := runCLI(t, "migrate"); err != nil || !strings.Contains(out, "rewrote .agnostic-ai/skills/greet/SKILL.md") {
		t.Fatalf("migrate: %v\n%s", err, out)
	}
	if got, _ := os.ReadFile(skill); string(got) != "---\nname: greet\ndescription: Greet.\nallowed-tools: read, shell\n---\n\nHi.\n" {
		t.Errorf("SKILL.md =\n%s", got)
	}
	if out, err := runCLI(t, "sync", "--check", "--gitignore=off"); err != nil {
		t.Errorf("sync --check after migrate: %v\n%s", err, out)
	}
	if out, err := runCLI(t, "migrate"); err != nil || !strings.Contains(out, "no migrations apply") {
		t.Errorf("a second run must find nothing: %v\n%s", err, out)
	}
}

// The list form gets the same check as the string form: a list narrowed
// since the skill was loaded must not get the older entry written back.
func TestMigrate_CapabilitiesDoesNotRewriteAListChangedSinceTheSkillWasLoaded(t *testing.T) {
	dir := newProject(t)
	silence(t)
	captureLogOut(t)
	writeFile(t, filepath.Join(dir, "agnostic-ai.yaml"), "version: 1\ntargets: [claude]\n")
	skill := filepath.Join(dir, ".agnostic-ai", "skills", "greet", "SKILL.md")
	writeFile(t, skill, "---\nname: greet\ndescription: Greet.\nallowed-tools: [read, Bash]\n---\n\nHi.\n")
	cfg, b, err := loadProject(".")
	if err != nil {
		t.Fatal(err)
	}
	edited := "---\nname: greet\ndescription: Greet.\nallowed-tools: [read, Grep]\n---\n\nHi.\n"
	writeFile(t, skill, edited)

	scope := loadedMigrationScope(".", cfg, b)
	pending := planMigrations(scope, []specMigration{capabilitiesSkillToolsMigration})
	if len(pending) != 1 || len(pending[0].changes) != 0 || len(pending[0].skips) != 1 || !strings.Contains(pending[0].skips[0].Reason, "changed since the skill was loaded; run migrate again") {
		t.Fatalf("a list edited since the load must be a skip: %+v", pending)
	}
	if err := applyMigrations(scope, pending); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(skill); string(got) != edited {
		t.Errorf("the edited skill must stay as written, without shell:\n%s", got)
	}
}

// A list that already mixes a shared name with a Claude Code one is
// rewritten, and a second run finds nothing.
func TestMigrate_CapabilitiesRewritesAListThatMixesSharedAndNativeNames(t *testing.T) {
	dir := newProject(t)
	silence(t)
	captureLogOut(t)
	writeFile(t, filepath.Join(dir, "agnostic-ai.yaml"), "version: 1\ntargets: [claude]\n")
	skill := filepath.Join(dir, ".agnostic-ai", "skills", "greet", "SKILL.md")
	writeFile(t, skill, "---\nname: greet\ndescription: Greet.\nallowed-tools: [read, Bash]\n---\n\nHi.\n")
	mustSync(t)

	if out, err := runCLI(t, "migrate"); err != nil || !strings.Contains(out, "rewrote .agnostic-ai/skills/greet/SKILL.md") {
		t.Fatalf("migrate: %v\n%s", err, out)
	}
	if got, _ := os.ReadFile(skill); string(got) != "---\nname: greet\ndescription: Greet.\nallowed-tools: [read, shell]\n---\n\nHi.\n" {
		t.Errorf("SKILL.md =\n%s", got)
	}
	if out, err := runCLI(t, "sync", "--check", "--gitignore=off"); err != nil {
		t.Errorf("sync --check after migrate: %v\n%s", err, out)
	}
	if out, err := runCLI(t, "migrate"); err != nil || !strings.Contains(out, "no migrations apply") {
		t.Errorf("a second run must find nothing: %v\n%s", err, out)
	}
}
