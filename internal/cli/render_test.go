package cli

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

func setupRenderFixture(t *testing.T) string {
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
  - cursor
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
	return dir
}

func TestRender_SingleTargetCursor(t *testing.T) {
	dir := setupRenderFixture(t)
	testutil.Chdir(t, dir)
	silence(t)

	var out bytes.Buffer
	root := NewRootCmd("test")
	root.SetOut(&out)
	root.SetArgs([]string{"render", "rules/no-console-log.md", "--target", "cursor"})
	if err := root.Execute(); err != nil {
		t.Fatal(err)
	}
	got := out.String()
	if !strings.Contains(got, "# target: cursor") {
		t.Errorf("expected target header, got:\n%s", got)
	}
	if !strings.Contains(got, ".cursor/rules/no-console-log.mdc") {
		t.Errorf("expected cursor output path, got:\n%s", got)
	}
	if !strings.Contains(got, "Do not commit console.log statements.") {
		t.Errorf("expected rule body, got:\n%s", got)
	}
}

func TestRender_CodexRuleInlinesIntoAgentsMd(t *testing.T) {
	dir := setupRenderFixture(t)
	testutil.Chdir(t, dir)
	silence(t)

	var out bytes.Buffer
	root := NewRootCmd("test")
	root.SetOut(&out)
	root.SetArgs([]string{"render", "rules/no-console-log.md", "--target", "codex"})
	if err := root.Execute(); err != nil {
		t.Fatal(err)
	}
	got := out.String()
	if strings.Contains(got, "(no output for kind rule)") {
		t.Errorf("codex rule render must not report no output, got:\n%s", got)
	}
	if !strings.Contains(got, "# target: codex — AGENTS.md") {
		t.Errorf("expected codex AGENTS.md header, got:\n%s", got)
	}
	if !strings.Contains(got, "Do not commit console.log statements.") {
		t.Errorf("expected rule body inlined for codex, got:\n%s", got)
	}
}

func TestRender_MultiTarget(t *testing.T) {
	dir := setupRenderFixture(t)
	testutil.Chdir(t, dir)
	silence(t)

	var out bytes.Buffer
	root := NewRootCmd("test")
	root.SetOut(&out)
	root.SetArgs([]string{"render", "rules/no-console-log.md", "--target", "claude,cursor"})
	if err := root.Execute(); err != nil {
		t.Fatal(err)
	}
	got := out.String()
	if !strings.Contains(got, ".claude/rules/no-console-log.md") {
		t.Errorf("missing claude rules output: %s", got)
	}
	if !strings.Contains(got, ".cursor/rules/no-console-log.mdc") {
		t.Errorf("missing cursor output: %s", got)
	}
}

func TestRender_DefaultsToConfigTargets(t *testing.T) {
	dir := setupRenderFixture(t)
	testutil.Chdir(t, dir)
	silence(t)

	var out bytes.Buffer
	root := NewRootCmd("test")
	root.SetOut(&out)
	root.SetArgs([]string{"render", "rules/no-console-log.md"})
	if err := root.Execute(); err != nil {
		t.Fatal(err)
	}
	got := out.String()
	if !strings.Contains(got, "# target: claude") || !strings.Contains(got, "# target: cursor") {
		t.Errorf("expected both configured targets, got:\n%s", got)
	}
}

func TestRender_SpecNotFound(t *testing.T) {
	dir := setupRenderFixture(t)
	testutil.Chdir(t, dir)
	silence(t)

	root := NewRootCmd("test")
	root.SetArgs([]string{"render", "rules/missing.md"})
	err := root.Execute()
	if err == nil || !strings.Contains(err.Error(), "not found") {
		t.Fatalf("expected not-found error, got %v", err)
	}
}

func TestRender_SpecOutsideSources(t *testing.T) {
	dir := setupRenderFixture(t)
	stray := filepath.Join(dir, "stray.md")
	if err := os.WriteFile(stray, []byte("---\nname: stray\n---\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	testutil.Chdir(t, dir)
	silence(t)

	root := NewRootCmd("test")
	root.SetArgs([]string{"render", "stray.md"})
	err := root.Execute()
	if err == nil || !strings.Contains(err.Error(), "not loaded as a spec") {
		t.Fatalf("expected stray-file error, got %v", err)
	}
}

func TestRender_DoesNotWriteToDisk(t *testing.T) {
	dir := setupRenderFixture(t)
	testutil.Chdir(t, dir)
	silence(t)

	var out bytes.Buffer
	root := NewRootCmd("test")
	root.SetOut(&out)
	root.SetArgs([]string{"render", "rules/no-console-log.md", "--target", "claude"})
	if err := root.Execute(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "CLAUDE.md")); err == nil {
		t.Error("render must not write CLAUDE.md to disk")
	}
}

func TestRender_WrongArgumentCountNamesTheSpecPath(t *testing.T) {
	dir := setupRenderFixture(t)
	testutil.Chdir(t, dir)
	silence(t)

	for _, args := range [][]string{{"render"}, {"render", "a", "b"}} {
		root := NewRootCmd("test")
		root.SetArgs(args)
		err := root.Execute()
		if err == nil {
			t.Fatalf("%v: expected an error", args)
		}
		msg := err.Error()
		if !strings.Contains(msg, "spec path") || !strings.Contains(msg, "agnostic-ai render rules/") {
			t.Errorf("%v: error does not name the spec path with an example: %s", args, msg)
		}
		if strings.Contains(msg, "arg(s)") {
			t.Errorf("%v: error is the raw cobra message: %s", args, msg)
		}
	}
}

func TestRender_EmptyTargetsListPointsToTheTargetFlag(t *testing.T) {
	dir := t.TempDir()
	rules := filepath.Join(dir, ".agnostic-ai", "rules")
	if err := os.MkdirAll(rules, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "agnostic-ai.yaml"), []byte("version: 1\ntargets: []\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(rules, "tone.md"), []byte("---\ndescription: x\n---\nBody.\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	testutil.Chdir(t, dir)
	silence(t)

	root := NewRootCmd("test")
	root.SetArgs([]string{"render", "rules/tone.md"})
	err := root.Execute()
	if err == nil || !strings.Contains(err.Error(), "-t <target>") || !strings.Contains(err.Error(), "no targets") {
		t.Errorf("expected an error that points to -t, got %v", err)
	}

	var out bytes.Buffer
	root = NewRootCmd("test")
	root.SetOut(&out)
	root.SetArgs([]string{"render", "rules/tone.md", "-t", "claude"})
	if err := root.Execute(); err != nil {
		t.Fatalf("-t must still render with an empty targets list: %v", err)
	}
	if !strings.Contains(out.String(), "# target: claude") {
		t.Errorf("expected claude output, got:\n%s", out.String())
	}
}

func setupShadowedAgentFixture(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	agents := filepath.Join(dir, ".agnostic-ai", "agents")
	if err := os.MkdirAll(agents, 0o755); err != nil {
		t.Fatal(err)
	}
	for path, body := range map[string]string{
		filepath.Join(dir, "agnostic-ai.yaml"): "version: 1\ntargets: [claude]\n",
		filepath.Join(agents, "helper.md"):     "---\nname: helper\ndescription: one\n---\nOne.\n",
		filepath.Join(agents, "helper2.md"):    "---\nname: helper\ndescription: two\n---\nTwo.\n",
	} {
		if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func TestRender_ShadowedSpecNamesTheSpecThatReplacesIt(t *testing.T) {
	dir := setupShadowedAgentFixture(t)
	testutil.Chdir(t, dir)
	silence(t)

	inputs := []string{
		".agnostic-ai/agents/helper.md",
		"agents/helper.md",
		filepath.Join(dir, ".agnostic-ai", "agents", "helper.md"),
	}
	for _, input := range inputs {
		root := NewRootCmd("test")
		root.SetArgs([]string{"render", input})
		err := root.Execute()
		if err == nil {
			t.Fatalf("render %s: expected an error", input)
		}
		msg := err.Error()
		if !strings.Contains(msg, "helper2.md") || !strings.Contains(msg, `agent name "helper"`) {
			t.Errorf("render %s: error does not name the winning spec: %s", input, msg)
		}
		if strings.Contains(msg, "recognized extension") || strings.Contains(msg, "not found") {
			t.Errorf("render %s: error still blames the path: %s", input, msg)
		}
	}
}

func TestRender_ShadowedSpecLookupLeavesTheWinnerAndStrayFilesAlone(t *testing.T) {
	dir := setupShadowedAgentFixture(t)
	// A file outside the sources that happens to share the short form.
	stray := filepath.Join(dir, "agents", "helper.md")
	if err := os.MkdirAll(filepath.Dir(stray), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(stray, []byte("stray\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	testutil.Chdir(t, dir)
	silence(t)

	var out bytes.Buffer
	root := NewRootCmd("test")
	root.SetOut(&out)
	root.SetArgs([]string{"render", "agents/helper2.md"})
	if err := root.Execute(); err != nil {
		t.Fatalf("the winning spec must still render: %v", err)
	}
	if !strings.Contains(out.String(), "Two.") {
		t.Errorf("expected the winning body, got:\n%s", out.String())
	}

	root = NewRootCmd("test")
	root.SetArgs([]string{"render", "agents/helper.md"})
	err := root.Execute()
	if err == nil || !strings.Contains(err.Error(), "not loaded as a spec") {
		t.Fatalf("a stray file is not the shadowed spec, got %v", err)
	}
}
