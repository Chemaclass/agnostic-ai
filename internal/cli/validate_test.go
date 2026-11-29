package cli

import (
	"bytes"
	"os"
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

// No check ever produced an issue --fix could repair. The flag stays
// accepted for scripts that pass it, and says it changes nothing.
func TestValidate_FixIsAcceptedAndSaysItDoesNothing(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "agnostic-ai.yaml"), "version: 1\n")
	writeFile(t, filepath.Join(dir, ".agnostic-ai", "rules", "no-name.md"),
		"---\ndescription: a rule\n---\nbody\n")
	testutil.Chdir(t, dir)

	var out, errOut bytes.Buffer
	root := NewRootCmd("test")
	root.SetArgs([]string{"validate", "--fix"})
	root.SetOut(&out)
	root.SetErr(&errOut)
	if err := root.Execute(); err != nil {
		t.Fatalf("validate --fix must keep running for scripts that pass it: %v", err)
	}
	if got := out.String() + errOut.String(); !strings.Contains(got, "--fix has been deprecated") || strings.Contains(got, "fixed 0") {
		t.Errorf("want a deprecation notice and no fixed count:\n%s", got)
	}
	if after, err := os.ReadFile(filepath.Join(dir, ".agnostic-ai", "rules", "no-name.md")); err != nil || strings.Contains(string(after), "name:") {
		t.Errorf("validate --fix changed the spec: %q, %v", after, err)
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

// A closed header that sets no field, then a Markdown divider, leaves a
// body that starts with `---`. That is not an unclosed block.
func TestValidateAndLint_PassADividerAfterAClosedEmptyHeader(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "agnostic-ai.yaml"), "version: 1\ntargets: [claude]\n")
	writeFile(t, filepath.Join(dir, ".agnostic-ai", "rules", "names.md"),
		"---\n# description: TODO\n---\n---\nUse short names.\n")
	testutil.Chdir(t, dir)

	for _, command := range []string{"validate", "lint"} {
		out, err := runCLI(t, command)
		if err != nil || strings.Contains(out, "never closed") {
			t.Errorf("%s failed a closed header followed by a divider: %v\n%s", command, err, out)
		}
	}
}

// A local spec that extends a shared one loads as one entry with the
// fields of both. Each file's own header still has to close.
func TestValidate_FailsOnUnterminatedFrontmatterInEitherLayer(t *testing.T) {
	const closed, unclosed = "---\ndescription: fine\n---\nBody.\n", "---\ndescription: unterminated\nBody here\n"
	shared := filepath.Join(".agnostic-ai", "rules", "tone.md")
	local := filepath.Join(".agnostic-ai", "local", "rules", "tone.md")
	cases := []struct{ name, sharedText, localText, want string }{
		{"local override", closed, unclosed, local},
		{"shared spec under an override", unclosed, closed, shared},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			writeFile(t, filepath.Join(dir, "agnostic-ai.yaml"), "version: 1\ntargets: [claude]\n")
			writeFile(t, filepath.Join(dir, shared), tc.sharedText)
			writeFile(t, filepath.Join(dir, local), tc.localText)
			testutil.Chdir(t, dir)

			for _, command := range []string{"validate", "lint"} {
				out, err := runCLI(t, command)
				if err == nil {
					t.Fatalf("%s passed an unclosed header in %s:\n%s", command, tc.want, out)
				}
				if !strings.Contains(out, tc.want+": frontmatter opens with") {
					t.Errorf("%s did not name %s:\n%s", command, tc.want, out)
				}
			}
		})
	}
}

// A four-dash divider opens no header. A closer with text after the
// dashes closes one for the parser, so a spec that loads is not failed.
func TestValidateAndLint_PassADividerBodyAndALooseCloser(t *testing.T) {
	cases := []struct {
		name, text string
		fails      bool
	}{
		{"four-dash divider", "----\nKeep tests fast.\n", false},
		{"closer with a suffix", "---\ndescription: x\n---suffix\nBody.\n", false},
		{"four-dash closer", "---\ndescription: x\n----\nBody.\n", false},
		{"no closer", "---\ndescription: x\nBody.\n", true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			writeFile(t, filepath.Join(dir, "agnostic-ai.yaml"), "version: 1\ntargets: [claude]\n")
			writeFile(t, filepath.Join(dir, ".agnostic-ai", "rules", "fast.md"), tc.text)
			testutil.Chdir(t, dir)

			for _, command := range []string{"validate", "lint"} {
				out, err := runCLI(t, command)
				if reported := strings.Contains(out, "fast.md: frontmatter opens with"); (err != nil) != tc.fails || reported != tc.fails {
					t.Errorf("%s: failed = %v, reported = %v, want both %v:\n%s", command, err != nil, reported, tc.fails, out)
				}
			}
		})
	}
}

// A local file that opens with a kept Markdown block gets LINT056. The
// shared file under it still has to close its own header.
func TestValidateAndLint_ReportUnclosedSharedHeaderUnderAKeptLocalBlock(t *testing.T) {
	dir := t.TempDir()
	shared := filepath.Join(".agnostic-ai", "rules", "tone.md")
	writeFile(t, filepath.Join(dir, "agnostic-ai.yaml"), "version: 1\ntargets: [claude]\n")
	writeFile(t, filepath.Join(dir, shared), "---\ndescription: unterminated\nBody here\n")
	writeFile(t, filepath.Join(dir, ".agnostic-ai", "local", "rules", "tone.md"), "---\n## Setup\n---\nLocal body.\n")
	testutil.Chdir(t, dir)

	for _, command := range []string{"validate", "lint"} {
		out, err := runCLI(t, command)
		if err == nil || !strings.Contains(out, shared+": frontmatter opens with") {
			t.Errorf("%s did not fail on %s (err %v):\n%s", command, shared, err, out)
		}
	}
	if out, _ := runCLI(t, "lint"); !strings.Contains(out, "LINT056") {
		t.Errorf("lint lost the kept-block warning:\n%s", out)
	}
}
