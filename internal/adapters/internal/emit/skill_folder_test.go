package emit

import (
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/spec"
	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

func TestSkillMarkdown_RendersNameDescriptionAndBody(t *testing.T) {
	s := spec.Entry{
		Kind: spec.KindSkill, Name: "deploy",
		Meta: map[string]any{"description": "Ship it."},
		Body: "Run the pipeline.\n",
	}
	got := SkillMarkdown(s, "codex")
	want := "---\nname: deploy\ndescription: Ship it.\n---\n\nRun the pipeline.\n"
	if got != want {
		t.Errorf("SkillMarkdown = %q, want %q", got, want)
	}
}

// Byte parity across the shared-tree targets is load-bearing: codex,
// amp, and zed dedupe one .agents/skills write only when equal.
func TestSkillMarkdown_IdenticalAcrossTargetsForPlainSpec(t *testing.T) {
	s := spec.Entry{
		Kind: spec.KindSkill, Name: "deploy",
		Meta: map[string]any{"description": "Ship it."},
		Body: "Run the pipeline.",
	}
	base := SkillMarkdown(s, "codex")
	for _, target := range []string{"amp", "zed", "gemini", "opencode", "copilot"} {
		if got := SkillMarkdown(s, target); got != base {
			t.Errorf("%s render diverges from codex for a plain spec:\n%q\nvs\n%q", target, got, base)
		}
	}
}

func TestSkillMarkdown_TargetMetaPassesThroughAndExcludes(t *testing.T) {
	s := spec.Entry{
		Kind: spec.KindSkill, Name: "deploy",
		Meta: map[string]any{
			"description": "Ship it.",
			"x-codex":     map[string]any{"custom": "v", "interface": map[string]any{"x": 1}},
		},
		Body: "body",
	}
	got := SkillMarkdown(s, "codex", "interface")
	if !strings.Contains(got, "custom: v") {
		t.Errorf("x-codex custom key should pass through:\n%s", got)
	}
	if strings.Contains(got, "interface:") {
		t.Errorf("excluded key must not reach the frontmatter:\n%s", got)
	}
}

// crush is the only shared-tree target with a documented `user-invocable:
// true` skill frontmatter flag (adds the skill to the command palette).
// It reaches crush's render through the same generic x-<target>
// passthrough every other custom key uses, so it must appear for crush
// and must not leak into a sibling target's byte-identical render. See
// #540.
func TestSkillMarkdown_CrushUserInvocablePassesThroughWithoutLeaking(t *testing.T) {
	plain := spec.Entry{
		Kind: spec.KindSkill, Name: "deploy",
		Meta: map[string]any{"description": "Ship it."},
		Body: "Run the pipeline.",
	}
	base := SkillMarkdown(plain, "codex")

	withFlag := spec.Entry{
		Kind: spec.KindSkill, Name: "deploy",
		Meta: map[string]any{
			"description": "Ship it.",
			"x-crush":     map[string]any{"user-invocable": true},
		},
		Body: "Run the pipeline.",
	}
	got := SkillMarkdown(withFlag, "crush")
	if !strings.Contains(got, "user-invocable: true") {
		t.Errorf("expected user-invocable: true in crush render:\n%s", got)
	}

	for _, target := range []string{"codex", "amp", "zed", "gemini", "opencode", "copilot"} {
		if sib := SkillMarkdown(withFlag, target); sib != base {
			t.Errorf("%s render should ignore x-crush and match the plain baseline:\n%q\nvs\n%q", target, sib, base)
		}
	}
}

func TestWriteSkillFolder_WritesSKILLMdAndAssets(t *testing.T) {
	sess := NewSession(NewNotes(io.Discard))
	dir := testutil.TempCwd(t)
	src := filepath.Join(dir, "srcskill")
	if err := os.MkdirAll(src, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(src, "SKILL.md"), []byte("---\nname: deploy\n---\nbody"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(src, "helper.sh"), []byte("echo hi\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	s := spec.Entry{
		Kind: spec.KindSkill, Name: "deploy",
		Path: filepath.Join(src, "SKILL.md"),
		Body: "body",
	}
	if err := sess.WriteSkillFolder(s, "zed", "out/skills", false); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(dir, "out/skills/deploy/SKILL.md"))
	if err != nil {
		t.Fatalf("SKILL.md not written: %v", err)
	}
	if !strings.Contains(string(data), "name: deploy") {
		t.Errorf("SKILL.md missing frontmatter:\n%s", data)
	}
	if _, err := os.Stat(filepath.Join(dir, "out/skills/deploy/helper.sh")); err != nil {
		t.Errorf("asset should propagate: %v", err)
	}
}

// `license` is an Agent Skills field every folder-layout reader shares,
// so it reaches SKILL.md right after the description.
func TestSkillMarkdown_KeepsTheLicense(t *testing.T) {
	s := spec.Entry{Kind: spec.KindSkill, Name: "ponytail", Body: "Do it.",
		Meta: map[string]any{"name": "ponytail", "description": "Tie it.", "license": "MIT", "argument-hint": "[file]"}}
	got := SkillMarkdown(s, "codex")
	if !strings.Contains(got, "description: Tie it.\nlicense: MIT\n") {
		t.Errorf("license missing or out of place:\n%s", got)
	}
	if strings.Contains(got, "argument-hint") {
		t.Errorf("a Claude Code-only key reached the shared SKILL.md:\n%s", got)
	}
}
