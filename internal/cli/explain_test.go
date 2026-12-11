package cli

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/adapters"
	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

func setupExplainFixture(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	cfg := `version: 1
sources:
  agents: agents
  skills: skills
  rules: rules
  hooks: hooks
  mcps: mcps
targets:
  - claude
  - codex
`
	mustWrite := func(p, body string) {
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	mustWrite(filepath.Join(dir, "agnostic-ai.yaml"), cfg)
	mustWrite(filepath.Join(dir, "rules", "no-console-log.md"), `---
name: no-console-log
description: No console.log in shipped code.
globs: "**/*"
alwaysApply: true
---

Do not commit console.log statements.
`)
	// Add a sibling rule so contributions are clearly section-level
	// rather than full-file in shared docs like AGENTS.md.
	mustWrite(filepath.Join(dir, "rules", "other.md"), `---
name: other
description: Sibling rule.
---

Sibling body.
`)
	return dir
}

func TestExplain_HumanOutputListsConfiguredAndExtras(t *testing.T) {
	dir := setupExplainFixture(t)
	testutil.Chdir(t, dir)
	silence(t)

	var out bytes.Buffer
	root := NewRootCmd("test")
	root.SetOut(&out)
	root.SetArgs([]string{"explain", "rules/no-console-log.md", "-v"})
	if err := root.Execute(); err != nil {
		t.Fatal(err)
	}
	got := out.String()
	if !strings.Contains(got, "rules/no-console-log.md →") {
		t.Errorf("missing header arrow: %s", got)
	}
	if !strings.Contains(got, "[claude] .claude/rules/no-console-log.md") {
		t.Errorf("expected configured claude contribution: %s", got)
	}
	if !strings.Contains(got, "would emit if enabled:") {
		t.Errorf("expected extras header for non-configured targets: %s", got)
	}
	if !strings.Contains(got, "[cursor]") {
		t.Errorf("expected cursor in would-emit-if-enabled: %s", got)
	}
}

func TestExplain_ListsUnconfiguredTargetsOnlyWhenVerbose(t *testing.T) {
	dir := setupExplainFixture(t)
	testutil.Chdir(t, dir)
	silence(t)

	out, err := runCLI(t, "explain", "rules/no-console-log.md")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out, "[aider]") || strings.Contains(out, "would emit if enabled:") {
		t.Errorf("default report lists unconfigured targets:\n%s", out)
	}
	if !strings.Contains(out, "targets not enabled; pass -v to list them") {
		t.Errorf("default report has no summary of unconfigured targets:\n%s", out)
	}
	verbose, err := runCLI(t, "explain", "rules/no-console-log.md", "-v")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(verbose, "would emit if enabled:") || !strings.Contains(verbose, "[aider]") {
		t.Errorf("-v does not list unconfigured targets:\n%s", verbose)
	}
	quiet, err := runCLI(t, "explain", "rules/no-console-log.md", "-q")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(quiet, "not enabled") || !strings.Contains(quiet, "[claude] .claude/rules/no-console-log.md") {
		t.Errorf("-q should keep the configured targets and drop the summary:\n%s", quiet)
	}
}

func TestExplain_FullFileForUniqueTargets(t *testing.T) {
	dir := setupExplainFixture(t)
	testutil.Chdir(t, dir)
	silence(t)

	var out bytes.Buffer
	root := NewRootCmd("test")
	root.SetOut(&out)
	root.SetArgs([]string{"explain", "rules/no-console-log.md"})
	if err := root.Execute(); err != nil {
		t.Fatal(err)
	}
	got := out.String()
	// Claude writes one file per rule; removing the spec drops that file
	// entirely, so the contribution should be classified as "full".
	if !strings.Contains(got, ".claude/rules/no-console-log.md (full file)") {
		t.Errorf("expected full-file classification for the claude rule file: %s", got)
	}
}

func TestExplain_JSONOutputSchema(t *testing.T) {
	dir := setupExplainFixture(t)
	testutil.Chdir(t, dir)
	silence(t)

	var out bytes.Buffer
	root := NewRootCmd("test")
	root.SetOut(&out)
	root.SetArgs([]string{"explain", "rules/no-console-log.md", "--json"})
	if err := root.Execute(); err != nil {
		t.Fatal(err)
	}
	var got explainOutput
	if err := json.Unmarshal(out.Bytes(), &got); err != nil {
		t.Fatalf("invalid JSON: %v\n%s", err, out.String())
	}
	if got.Version != "1" {
		t.Errorf("version: want 1, got %q", got.Version)
	}
	if got.Command != "explain" {
		t.Errorf("command: want explain, got %q", got.Command)
	}
	if got.Spec.Kind != "rule" || got.Spec.Name != "no-console-log" {
		t.Errorf("spec ref wrong: %+v", got.Spec)
	}
	if len(got.Contributions) == 0 {
		t.Errorf("expected at least one configured contribution")
	}
	if len(got.WouldEmitIfEnabled) == 0 {
		t.Errorf("expected at least one would-emit-if-enabled entry")
	}
	for _, c := range got.Contributions {
		if c.Mode != "full" && c.Mode != "section" {
			t.Errorf("unexpected mode %q in %+v", c.Mode, c)
		}
	}
}

func TestExplain_DoesNotWriteToDisk(t *testing.T) {
	dir := setupExplainFixture(t)
	testutil.Chdir(t, dir)
	silence(t)

	var out bytes.Buffer
	root := NewRootCmd("test")
	root.SetOut(&out)
	root.SetArgs([]string{"explain", "rules/no-console-log.md"})
	if err := root.Execute(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, ".claude/rules/no-console-log.md")); err == nil {
		t.Error("explain must not write claude rule file to disk")
	}
	if _, err := os.Stat(filepath.Join(dir, "AGENTS.md")); err == nil {
		t.Error("explain must not write AGENTS.md to disk")
	}
}

func TestExplain_SpecNotFound(t *testing.T) {
	dir := setupExplainFixture(t)
	testutil.Chdir(t, dir)
	silence(t)

	root := NewRootCmd("test")
	root.SetArgs([]string{"explain", "rules/missing.md"})
	err := root.Execute()
	if err == nil || !strings.Contains(err.Error(), "not found") {
		t.Fatalf("expected not-found error, got %v", err)
	}
}

func TestExplain_ErrorCode_Human(t *testing.T) {
	silence(t)
	var out bytes.Buffer
	root := NewRootCmd("test")
	root.SetOut(&out)
	root.SetArgs([]string{"explain", "AAI-001"})
	if err := root.Execute(); err != nil {
		t.Fatalf("execute: %v", err)
	}
	got := out.String()
	if !strings.Contains(got, "AAI-001:") {
		t.Errorf("missing code header: %s", got)
	}
	if !strings.Contains(got, "Cause:") || !strings.Contains(got, "Fix:") {
		t.Errorf("missing Cause/Fix sections: %s", got)
	}
}

func TestExplain_ErrorCode_JSON(t *testing.T) {
	silence(t)
	var out bytes.Buffer
	root := NewRootCmd("test")
	root.SetOut(&out)
	root.SetArgs([]string{"explain", "AAI-102", "--json"})
	if err := root.Execute(); err != nil {
		t.Fatalf("execute: %v", err)
	}
	var got struct {
		Version, Command, Code, Title, Cause, Fix string
	}
	if err := json.Unmarshal(out.Bytes(), &got); err != nil {
		t.Fatalf("invalid JSON: %v\n%s", err, out.String())
	}
	if got.Code != "AAI-102" {
		t.Errorf("code: want AAI-102, got %q", got.Code)
	}
	if got.Title == "" || got.Cause == "" || got.Fix == "" {
		t.Errorf("missing fields: %+v", got)
	}
}

func TestExplain_ErrorCode_Unknown(t *testing.T) {
	silence(t)
	root := NewRootCmd("test")
	root.SetArgs([]string{"explain", "AAI-999"})
	err := root.Execute()
	if err == nil || !strings.Contains(err.Error(), "unknown error code") {
		t.Fatalf("expected unknown-code error, got %v", err)
	}
}

func TestExplain_AgentSpec(t *testing.T) {
	dir := setupExplainFixture(t)
	if err := os.MkdirAll(filepath.Join(dir, "agents"), 0o755); err != nil {
		t.Fatal(err)
	}
	agentBody := `---
name: code-reviewer
description: Reviews diffs.
tools: [Read, Grep]
---
You review code.
`
	if err := os.WriteFile(filepath.Join(dir, "agents", "code-reviewer.md"), []byte(agentBody), 0o644); err != nil {
		t.Fatal(err)
	}
	testutil.Chdir(t, dir)
	silence(t)

	var out bytes.Buffer
	root := NewRootCmd("test")
	root.SetOut(&out)
	root.SetArgs([]string{"explain", "agents/code-reviewer.md"})
	if err := root.Execute(); err != nil {
		t.Fatal(err)
	}
	got := out.String()
	if !strings.Contains(got, ".claude/agents/code-reviewer.md (full file)") {
		t.Errorf("expected claude per-agent file as full contribution: %s", got)
	}
}

func TestExplain_LeavesNoCoverageNotesBuffered(t *testing.T) {
	dir := setupExplainFixture(t)
	writeFile(t, filepath.Join(dir, "skills", "deploy", "SKILL.md"), `---
name: deploy
description: Deploys the app.
argument-hint: "[env]"
disable-model-invocation: true
---
Deploy.
`)
	testutil.Chdir(t, dir)
	silence(t)
	adapters.DefaultNotes().DrainNotes()

	root := NewRootCmd("test")
	root.SetOut(&bytes.Buffer{})
	root.SetArgs([]string{"explain", "skills/deploy/SKILL.md"})
	if err := root.Execute(); err != nil {
		t.Fatal(err)
	}
	if notes := adapters.DefaultNotes().DrainNotes(); notes != nil {
		t.Errorf("explain buffered %d notes it never reports: %+v", len(notes), notes)
	}
}

// A rule inlined into an entry-point file (codex AGENTS.md, gemini
// GEMINI.md, ...) must be credited even though no adapter's Emit writes
// that file: sync's entry-point distribution does.
func TestExplain_RuleCreditsEntryPointInliners(t *testing.T) {
	dir := setupExplainFixture(t) // targets: claude, codex
	testutil.Chdir(t, dir)
	silence(t)

	var out bytes.Buffer
	root := NewRootCmd("test")
	root.SetOut(&out)
	root.SetArgs([]string{"explain", "rules/no-console-log.md", "-v"})
	if err := root.Execute(); err != nil {
		t.Fatal(err)
	}
	got := out.String()
	// codex is configured and inlines the rule into AGENTS.md.
	if !strings.Contains(got, `[codex] AGENTS.md (section "no-console-log")`) {
		t.Errorf("expected codex AGENTS.md section contribution: %s", got)
	}
	// gemini is not configured but also inlines: it belongs under
	// "would emit if enabled".
	if !strings.Contains(got, `[gemini] GEMINI.md (section "no-console-log")`) {
		t.Errorf("expected gemini GEMINI.md in would-emit-if-enabled: %s", got)
	}
}

func TestExplain_JSONPathsUseSlashes(t *testing.T) {
	dir := setupExplainFixture(t)
	testutil.Chdir(t, dir)
	silence(t)

	var out bytes.Buffer
	root := NewRootCmd("test")
	root.SetOut(&out)
	root.SetArgs([]string{"explain", filepath.FromSlash("rules/no-console-log.md"), "--json"})
	if err := root.Execute(); err != nil {
		t.Fatal(err)
	}
	var got explainOutput
	if err := json.Unmarshal(out.Bytes(), &got); err != nil {
		t.Fatalf("invalid JSON: %v\n%s", err, out.String())
	}
	paths := []string{got.Spec.Path}
	for _, c := range append(got.Contributions, got.WouldEmitIfEnabled...) {
		paths = append(paths, c.Path)
	}
	if len(paths) < 2 {
		t.Fatalf("expected contribution paths, got %v", paths)
	}
	for _, p := range paths {
		if strings.Contains(p, `\`) {
			t.Errorf("path %q has a backslash", p)
		}
	}
}

// A target with the provenance header off runs in its own batch. The
// header changes no contribution, and explain leaves the shared toggle
// as it found it.
func TestExplain_SameContributionsWhenOneTargetTurnsTheHeaderOff(t *testing.T) {
	dir := setupExplainFixture(t)
	testutil.Chdir(t, dir)
	silence(t)
	explainJSON := func() []contribution {
		t.Helper()
		var out bytes.Buffer
		root := NewRootCmd("test")
		root.SetOut(&out)
		root.SetArgs([]string{"explain", "rules/no-console-log.md", "--json"})
		if err := root.Execute(); err != nil {
			t.Fatal(err)
		}
		var got explainOutput
		if err := json.Unmarshal(out.Bytes(), &got); err != nil {
			t.Fatalf("invalid JSON: %v\n%s", err, out.String())
		}
		return append(got.Contributions, got.WouldEmitIfEnabled...)
	}
	want := explainJSON()

	cfgPath := filepath.Join(dir, "agnostic-ai.yaml")
	cfg, err := os.ReadFile(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	writeFile(t, cfgPath, string(cfg)+"outputs:\n  codex:\n    provenance-header: false\n")

	if got := explainJSON(); !reflect.DeepEqual(got, want) {
		t.Errorf("contributions changed with codex's header off:\ngot  %+v\nwant %+v", got, want)
	}
	if !adapters.ProvenanceEnabled() {
		t.Error("explain left the provenance header toggle off")
	}
}

func writeExplainTargetsProject(t *testing.T, targets string) string {
	t.Helper()
	dir, _ := gitRepo(t)
	writeFile(t, filepath.Join(dir, ".agnostic-ai", "rules", "style.md"), "---\nname: style\n---\n\nUse tabs.\n")
	writeFile(t, filepath.Join(dir, ".agnostic-ai", "skills", "pr", "SKILL.md"), "---\nname: pr\ndescription: Open a pull request when asked.\n---\n\nBody.\n")
	writeFile(t, filepath.Join(dir, ".agnostic-ai", "AGNOSTIC_AI.md"), "Root text.\n")
	writeFile(t, filepath.Join(dir, "agnostic-ai.yaml"), "version: 1\ntargets: "+targets+"\ngitignore:\n  enabled: true\n")
	testutil.Chdir(t, dir)
	silence(t)
	return dir
}

func TestExplain_SkipsUnconfiguredAdapterErrors(t *testing.T) {
	writeExplainTargetsProject(t, "[claude, codex, cursor]")
	out, err := runCLI(t, "explain", ".agnostic-ai/skills/pr/SKILL.md", "--json")
	if err != nil {
		t.Fatalf("an adapter outside targets must not fail explain: %v\n%s", err, out)
	}
	if !strings.Contains(out, `"target": "claude"`) && !strings.Contains(out, `"target":"claude"`) {
		t.Errorf("want a claude contribution, got:\n%s", out)
	}
}

func TestExplain_ConfiguredAdapterErrorHasOneTargetPrefix(t *testing.T) {
	writeExplainTargetsProject(t, "[claude, grok]")
	_, err := runCLI(t, "explain", ".agnostic-ai/skills/pr/SKILL.md")
	if err == nil {
		t.Fatal("expected configured grok emission to fail")
	}
	const want = "grok: project rules cannot be Git-ignored; set gitignore.commit: [grok:instructions] or explicitly disable gitignore management"
	if err.Error() != want {
		t.Errorf("want %q, got %q", want, err)
	}
}

func TestExecute_ReusedRootUsesEachRunsOutputFlags(t *testing.T) {
	testutil.Chdir(t, setupExplainFixture(t))
	silence(t)
	root := NewRootCmd("test")
	var out bytes.Buffer
	root.SetOut(&out)
	for _, run := range []struct {
		name  string
		flags []string
		want  string
	}{
		{"quiet", []string{"-q"}, ""},
		{"default after quiet", nil, "targets not enabled; pass -v to list them"},
		{"verbose after quiet", []string{"-v"}, "would emit if enabled:"},
		{"default after verbose", nil, "targets not enabled; pass -v to list them"},
		{"conflicting flags", []string{"-q", "-v"}, "mutually exclusive"},
		{"default after conflict", nil, "targets not enabled; pass -v to list them"},
	} {
		t.Run(run.name, func(t *testing.T) {
			out.Reset()
			_, err := Execute(t.Context(), root, append([]string{"explain", "rules/no-console-log.md"}, run.flags...))
			if run.name == "conflicting flags" {
				if err == nil || !strings.Contains(err.Error(), run.want) {
					t.Errorf("expected an output flag conflict, got %v", err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if run.want == "" {
				if strings.Contains(out.String(), "not enabled") || strings.Contains(out.String(), "would emit") {
					t.Errorf("quiet run showed extra targets: %s", &out)
				}
				return
			}
			if !strings.Contains(out.String(), run.want) {
				t.Errorf("output lacks %q: %s", run.want, &out)
			}
		})
	}
}
