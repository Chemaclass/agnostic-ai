package cli

import (
	"bytes"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/adapters"
	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

func TestValidate_AllowsMissingNameForMarkdownSpecs(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "agnostic-ai.yaml"), "version: 1\n")
	writeFile(t, filepath.Join(dir, ".agnostic-ai", "rules", "no-name.md"),
		"---\ndescription: a rule\n---\nbody\n")
	testutil.Chdir(t, dir)

	root := NewRootCmd("test")
	root.SetArgs([]string{"validate"})
	out := &bytes.Buffer{}
	root.SetOut(out)
	root.SetErr(&bytes.Buffer{})
	if err := root.Execute(); err != nil {
		t.Fatalf("validate: %v", err)
	}

	got := out.String()
	if regexp.MustCompile(`issues? found`).MatchString(got) {
		t.Errorf("expected no issues, got %q", got)
	}
}

// No check ever produced an issue --fix could repair, so the flag is
// gone instead of reporting "fixed 0 issues" on every project.
func TestValidate_FixIsNotAFlag(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "agnostic-ai.yaml"), "version: 1\n")
	writeFile(t, filepath.Join(dir, ".agnostic-ai", "rules", "no-name.md"),
		"---\ndescription: a rule\n---\nbody\n")
	testutil.Chdir(t, dir)

	root := NewRootCmd("test")
	root.SetArgs([]string{"validate", "--fix"})
	root.SetOut(&bytes.Buffer{})
	root.SetErr(&bytes.Buffer{})
	err := root.Execute()
	if err == nil || !strings.Contains(err.Error(), "unknown flag: --fix") {
		t.Fatalf("validate --fix: want an unknown flag error, got %v", err)
	}
}

func TestValidate_AllowsNestedSkillMissingName(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "agnostic-ai.yaml"), "version: 1\n")
	writeFile(t, filepath.Join(dir, ".agnostic-ai", "skills", "validator", "SKILL.md"),
		"---\ndescription: a skill\n---\nbody\n")
	testutil.Chdir(t, dir)

	root := NewRootCmd("test")
	root.SetArgs([]string{"validate"})
	root.SetOut(&bytes.Buffer{})
	root.SetErr(&bytes.Buffer{})
	if err := root.Execute(); err != nil {
		t.Fatal(err)
	}
}

func TestValidate_NoIssuesWhenNamePresent(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "agnostic-ai.yaml"), "version: 1\n")
	writeFile(t, filepath.Join(dir, ".agnostic-ai", "rules", "good.md"),
		"---\nname: good\n---\nbody\n")
	testutil.Chdir(t, dir)

	root := NewRootCmd("test")
	root.SetArgs([]string{"validate"})
	out := &bytes.Buffer{}
	root.SetOut(out)
	root.SetErr(&bytes.Buffer{})
	if err := root.Execute(); err != nil {
		t.Fatal(err)
	}
	if regexp.MustCompile(`issues? found`).MatchString(out.String()) {
		t.Errorf("expected no issues, got %q", out.String())
	}
}

// Lint reports an unclosed frontmatter block as LINT006. Validate says it
// parses every spec, so the same file must fail it too.
func TestValidate_FailsOnUnterminatedFrontmatter(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "agnostic-ai.yaml"), "version: 1\ntargets: [claude]\n")
	writeFile(t, filepath.Join(dir, ".agnostic-ai", "rules", "broken.md"),
		"---\ndescription: unterminated\nBody here\n")
	testutil.Chdir(t, dir)

	out, err := runCLI(t, "validate")
	if err == nil {
		t.Fatalf("validate passed a spec whose frontmatter never closes:\n%s", out)
	}
	if !strings.Contains(out, "broken.md") || !strings.Contains(out, "never closed") {
		t.Errorf("validate did not name the broken spec:\n%s", out)
	}
}

func TestValidate_CleanRunIsOneVerdictLine(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "agnostic-ai.yaml"), "version: 1\ntargets: [claude]\n")
	writeFile(t, filepath.Join(dir, ".agnostic-ai", "rules", "tone.md"), "---\ndescription: x\n---\nBody.\n")
	testutil.Chdir(t, dir)

	out, err := runCLI(t, "validate")
	if err != nil {
		t.Fatalf("validate: %v\n%s", err, out)
	}
	if out != "loaded 1 spec. ok.\n" {
		t.Errorf("clean output = %q, want one line with the count and the verdict", out)
	}

	warner := adapters.Warner()
	t.Cleanup(func() { verbosity = levelDefault; adapters.SetWarner(warner) })
	out, err = runCLI(t, "validate", "--quiet")
	if err != nil || out != "" {
		t.Errorf("validate --quiet on a clean project printed %q (err %v), want nothing", out, err)
	}
}

func TestValidate_FailingRunPrintsTheCountOnce(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "agnostic-ai.yaml"), "version: 1\ntargets: [claude]\n")
	writeFile(t, filepath.Join(dir, ".agnostic-ai", "rules", "tone.md"), "---\ndescription: x\n---\nBody.\n")
	writeFile(t, filepath.Join(dir, ".agnostic-ai", "hooks", "noevent.yaml"), "command: echo hi\n")
	testutil.Chdir(t, dir)

	out, err := runCLI(t, "validate")
	if err == nil {
		t.Fatalf("validate passed a hook with no event:\n%s", out)
	}
	// main prints the error after the report, so count it with the output.
	all := out + err.Error()
	if got := strings.Count(all, "1 "); got != 1 || !strings.Contains(out, "1 issue found:") {
		t.Errorf("want the issue count once, got %d in:\n%s", got, all)
	}
	if !strings.Contains(out, "loaded 2 specs.\n") || strings.Contains(out, "entries") || strings.Contains(out, "ok.") {
		t.Errorf("want the spec count with no verdict on a failing run:\n%s", out)
	}
}
