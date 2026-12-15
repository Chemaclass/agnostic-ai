package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/importer"
	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

// TestImportCline_RoundTripFixedPoint emits a bundle to cline, wipes the
// source specs, imports the emitted tree back, then re-emits. The
// second emit must byte-match the first: import reconstructs rules
// (from `.clinerules/`), agents (from `.cline/agents/`, native
// per-file), and skills (from `.cline/skills/`, Cline's native
// SKILL.md folder tree).
func TestImportCline_RoundTripFixedPoint(t *testing.T) {
	dir := t.TempDir()
	testutil.Chdir(t, dir)
	silence(t)

	writeFile(t, filepath.Join(dir, "agnostic-ai.yaml"), "version: 1\ntargets: [cline]\n")
	writeFile(t, filepath.Join(dir, ".agnostic-ai", "rules", "r1.md"),
		"---\nname: r1\n---\n\nrule one body\n")
	writeFile(t, filepath.Join(dir, ".agnostic-ai", "agents", "reviewer.md"),
		"---\nname: reviewer\n---\n\nagent body\n")
	writeFile(t, filepath.Join(dir, ".agnostic-ai", "skills", "my-skill", "SKILL.md"),
		"---\nname: my-skill\ndescription: An example skill\n---\n\nSkill body here.\n")

	execCLI(t, "sync", "-t", "cline")
	first := snapshotEmitted(t, dir)
	if _, ok := first[".cline/skills/my-skill/SKILL.md"]; !ok {
		t.Fatalf("first emit produced no skill folder: %v", keys(first))
	}
	if _, ok := first[".clinerules/r1.md"]; !ok {
		t.Fatalf("first emit produced no rule file: %v", keys(first))
	}
	if _, ok := first[".cline/agents/reviewer.yml"]; !ok {
		t.Fatalf("first emit produced no agent file: %v", keys(first))
	}

	if err := os.RemoveAll(filepath.Join(dir, ".agnostic-ai")); err != nil {
		t.Fatalf("wipe source specs: %v", err)
	}
	execCLI(t, "import", "cline")

	rule := readFile(t, filepath.Join(dir, ".agnostic-ai", "rules", "r1.md"))
	if !strings.Contains(rule, "rule one body") {
		t.Errorf("rule not reconstructed:\n%s", rule)
	}
	agent := readFile(t, filepath.Join(dir, ".agnostic-ai", "agents", "reviewer.md"))
	if !strings.Contains(agent, "agent body") {
		t.Errorf("agent not reconstructed:\n%s", agent)
	}
	skill := readFile(t, filepath.Join(dir, ".agnostic-ai", "skills", "my-skill", "SKILL.md"))
	if !strings.Contains(skill, "description: An example skill") || !strings.Contains(skill, "Skill body here.") {
		t.Errorf("skill not reconstructed:\n%s", skill)
	}

	execCLI(t, "sync", "-t", "cline")
	second := snapshotEmitted(t, dir)
	assertEmittedEqual(t, first, second)
}

// TestImportCline_LegacyFlatSkillStillImports covers a project synced
// before skills moved to a native folder: a flat
// `.clinerules/skill-<name>.md` still round-trips as a skill.
func TestImportCline_LegacyFlatSkillStillImports(t *testing.T) {
	dir := t.TempDir()
	testutil.Chdir(t, dir)
	silence(t)

	writeFile(t, filepath.Join(dir, "agnostic-ai.yaml"), "version: 1\ntargets: [cline]\n")
	writeFile(t, filepath.Join(dir, ".clinerules", "skill-legacy.md"),
		"# Skill: legacy\n\nlegacy skill body\n")

	execCLI(t, "import", "cline")

	got := readFile(t, filepath.Join(dir, ".agnostic-ai", "skills", "legacy.md"))
	if !strings.Contains(got, "legacy skill body") {
		t.Errorf("legacy flat skill not imported:\n%s", got)
	}
}

// cline must stay a known import source.
func TestImportCline_KnownSourceWiredIn(t *testing.T) {
	if !importer.IsKnownImportSource("cline") {
		t.Error("cline should be a known import source")
	}
	sources := importSources()
	if !strings.Contains(sources, "cline") {
		t.Errorf("importSources() missing %q: %s", "cline", sources)
	}
}

// A project whose only Cline rules sit in a single-file `.clinerules`
// goes from import to a clean sync with no manual step: `sync --check`
// reports drift instead of failing on the file, and sync turns the file
// into the directory layout (#1060).
func TestImportCline_SingleFileClinerulesSyncsWithoutManualStep(t *testing.T) {
	dir := t.TempDir()
	testutil.Chdir(t, dir)
	silence(t)
	writeFile(t, filepath.Join(dir, "agnostic-ai.yaml"), "version: 1\ntargets: [cline]\n")
	writeFile(t, filepath.Join(dir, ".clinerules"), "Use tabs.\n")

	execCLI(t, "import", "cline")
	if _, err := runCLI(t, "sync", "--check"); err == nil || !strings.Contains(err.Error(), "drift") {
		t.Errorf("sync --check should report drift before the first sync, got %v", err)
	}
	execCLI(t, "sync")

	rule := readFile(t, filepath.Join(dir, ".clinerules", "clinerules.md"))
	if !strings.Contains(rule, "Use tabs.") {
		t.Errorf(".clinerules/clinerules.md lost the rule:\n%s", rule)
	}
	execCLI(t, "sync", "--check")
}

// Content that was never imported survives: sync and `sync --check`
// both refuse and point at `agnostic-ai import cline` (#1060).
func TestSync_RefusesUnimportedSingleFileClinerules(t *testing.T) {
	dir := t.TempDir()
	testutil.Chdir(t, dir)
	silence(t)
	writeFile(t, filepath.Join(dir, "agnostic-ai.yaml"), "version: 1\ntargets: [cline]\n")
	writeFile(t, filepath.Join(dir, ".agnostic-ai", "rules", "other.md"), "---\nname: other\n---\n\nSomething else.\n")
	writeFile(t, filepath.Join(dir, ".clinerules"), "Keep this rule.\n")

	for _, args := range [][]string{{"sync", "--check"}, {"sync", "--dry-run"}, {"sync"}} {
		if _, err := runCLI(t, args...); err == nil || !strings.Contains(err.Error(), "agnostic-ai import cline") {
			t.Errorf("%v: expected an error naming `agnostic-ai import cline`, got %v", args, err)
		}
		if got := readFile(t, filepath.Join(dir, ".clinerules")); got != "Keep this rule.\n" {
			t.Errorf("%v changed .clinerules: %q", args, got)
		}
	}
}

// `doctor --fix` replaces an imported single-file `.clinerules` the same
// way sync does, instead of failing on `not a directory` (#1064).
func TestDoctorFix_ReplacesImportedSingleFileClinerules(t *testing.T) {
	dir := t.TempDir()
	testutil.Chdir(t, dir)
	silence(t)
	writeFile(t, filepath.Join(dir, "agnostic-ai.yaml"), "version: 1\ntargets: [cline]\n")
	writeFile(t, filepath.Join(dir, ".clinerules"), "Use tabs.\n")

	execCLI(t, "import", "cline")
	execCLI(t, "doctor", "--fix")

	rule := readFile(t, filepath.Join(dir, ".clinerules", "clinerules.md"))
	if !strings.Contains(rule, "Use tabs.") {
		t.Errorf(".clinerules/clinerules.md lost the rule:\n%s", rule)
	}
	execCLI(t, "sync", "--check")
}

// Content that was never imported survives `doctor --fix`: it refuses
// with the import command and leaves the file as it was (#1064).
func TestDoctorFix_RefusesUnimportedSingleFileClinerules(t *testing.T) {
	dir := t.TempDir()
	testutil.Chdir(t, dir)
	silence(t)
	writeFile(t, filepath.Join(dir, "agnostic-ai.yaml"), "version: 1\ntargets: [cline]\n")
	writeFile(t, filepath.Join(dir, ".agnostic-ai", "rules", "other.md"), "---\nname: other\n---\n\nSomething else.\n")
	writeFile(t, filepath.Join(dir, ".clinerules"), "Keep this rule.\n")

	if _, err := runCLI(t, "doctor", "--fix"); err == nil || !strings.Contains(err.Error(), "agnostic-ai import cline") {
		t.Errorf("expected an error naming `agnostic-ai import cline`, got %v", err)
	}
	if got := readFile(t, filepath.Join(dir, ".clinerules")); got != "Keep this rule.\n" {
		t.Errorf("doctor --fix changed .clinerules: %q", got)
	}
}

func TestImportCline_PreservesNativeAgentFields(t *testing.T) {
	dir := t.TempDir()
	testutil.Chdir(t, dir)
	silence(t)
	writeFile(t, filepath.Join(dir, "agnostic-ai.yaml"), "version: 1\ntargets: [cline]\n")
	path := filepath.Join(dir, ".cline/agents/reviewer.yml")
	writeFile(t, path, "---\nname: reviewer\ndescription: Review code\ntools: [read_files]\nskills: [review]\nproviderId: anthropic\nmodelId: test-model\nmaxIterations: 12\n---\n\nReview changes.\n")
	execCLI(t, "import", "cline")
	execCLI(t, "sync", "-t", "cline")
	got := readFile(t, path)
	for _, want := range []string{"read_files", "review", "providerId: anthropic", "modelId: test-model", "maxIterations: 12"} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in %s", want, got)
		}
	}
	execCLI(t, "sync", "--check", "-t", "cline")
	execCLI(t, "lint")
	writeFile(t, path, "---\nname: reviewer\ndescription: Review code\n---\n\nReview changes.\n")
	execCLI(t, "import", "cline")
	execCLI(t, "sync", "-t", "cline")
	if got := readFile(t, path); strings.Contains(got, "read_files") {
		t.Errorf("deleted native field returned: %s", got)
	}
}

func TestImportCline_PreservesAgentAliases(t *testing.T) {
	dir := t.TempDir()
	testutil.Chdir(t, dir)
	silence(t)
	writeFile(t, filepath.Join(dir, "agnostic-ai.yaml"), "version: 1\ntargets: [cline]\n")
	path := filepath.Join(dir, ".cline/agents/reviewer.yml")
	writeFile(t, path, "---\nname: reviewer\nmodelId: &model test-model\ndescription: *model\nskills: &shared [review]\ntools: *shared\n---\n\nReview changes.\n")
	execCLI(t, "import", "cline")
	execCLI(t, "sync", "-t", "cline")
	got := readFile(t, path)
	for _, want := range []string{"description: test-model", "modelId: test-model", "review"} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in %s", want, got)
		}
	}
}
