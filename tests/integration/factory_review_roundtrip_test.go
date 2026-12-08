package integration

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestFactoryReview_RoundTripUsesDroidCIPath(t *testing.T) {
	dir := t.TempDir()
	binary := builtBinary(t)
	const native = ".factory/skills/review-guidelines/SKILL.md"
	const guidance = "Flag queries inside unbounded loops."
	const scoped = "Check API compatibility."
	writeProjectFile(t, dir, "agnostic-ai.yaml", "version: 1\ntargets: [factory]\n")
	writeProjectFile(t, dir, native, "---\nname: review-guidelines\ndescription: Code review.\n---\n\n"+guidance+"\n")
	run := func(args ...string) string {
		t.Helper()
		cmd := exec.Command(binary, args...)
		cmd.Dir = dir
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("%v: %v\n%s", args, err, out)
		}
		return string(out)
	}
	run("import", "factory")
	reviews, err := filepath.Glob(filepath.Join(dir, ".agnostic-ai/reviews/*.md"))
	must(t, err)
	if len(reviews) != 1 {
		t.Fatalf("imported review specs = %v, want one", reviews)
	}
	imported, err := os.ReadFile(reviews[0])
	must(t, err)
	if !strings.Contains(string(imported), guidance) {
		t.Errorf("imported review lacks guidance:\n%s", imported)
	}
	must(t, os.Remove(filepath.Join(dir, native)))
	writeProjectFile(t, dir, ".agnostic-ai/reviews/backend/api.md", "---\nname: api\n---\n\n"+scoped+"\n")
	out := run("sync")
	if !strings.Contains(out, "Droid CI") || !strings.Contains(out, "scoped") {
		t.Errorf("missing scoped review note:\n%s", out)
	}
	data, err := os.ReadFile(filepath.Join(dir, native))
	must(t, err)
	if !strings.Contains(string(data), "name: review-guidelines") || !strings.Contains(string(data), guidance) || strings.Contains(string(data), scoped) {
		t.Errorf("unexpected review guidelines:\n%s", data)
	}
	if _, err := os.Stat(filepath.Join(dir, ".agents/skills/review-guidelines/SKILL.md")); !os.IsNotExist(err) {
		t.Errorf("native review imported as ordinary skill: %v", err)
	}
	run("sync", "--check")
	run("lint")
}

func TestFactoryReview_ImportKeepsExistingPortableSkill(t *testing.T) {
	dir := t.TempDir()
	binary := builtBinary(t)
	const native = ".factory/skills/review-guidelines/SKILL.md"
	const skill = "---\nname: review-guidelines\ndescription: Code review.\n---\n\nExisting skill.\n"
	writeProjectFile(t, dir, "agnostic-ai.yaml", "version: 1\ntargets: [factory]\noutputs:\n  factory:\n    skills-dir: .factory/skills\n")
	writeProjectFile(t, dir, native, skill)
	writeProjectFile(t, dir, ".agnostic-ai/skills/review-guidelines/SKILL.md", skill)
	cmd := exec.Command(binary, "import", "factory")
	cmd.Dir = dir
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("import: %v\n%s", err, out)
	}
	reviews, err := filepath.Glob(filepath.Join(dir, ".agnostic-ai/reviews/*.md"))
	must(t, err)
	if len(reviews) != 0 {
		t.Errorf("import classified existing portable skill as a review: %v", reviews)
	}
}
