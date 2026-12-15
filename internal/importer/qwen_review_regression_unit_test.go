package importer

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/spec"
)

func TestImportFromQwen_ReadsAgentsSkillsAfterQwenSkills(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, ".qwen/skills/shared/SKILL.md"), "---\nname: shared\ndescription: Shared\n---\nfrom qwen\n")
	writeFile(t, filepath.Join(dir, ".agents/skills/shared/SKILL.md"), "---\nname: shared\ndescription: Shared\n---\nfrom agents\n")
	writeFile(t, filepath.Join(dir, ".agents/skills/tree/SKILL.md"), "---\nname: tree\ndescription: Tree\n---\nagents only\n")

	if err := importFromQwen(dir, rootSources()); err != nil {
		t.Fatal(err)
	}

	if got := readFile(t, filepath.Join(dir, "skills", "shared", "SKILL.md")); !strings.Contains(got, "from qwen") {
		t.Errorf(".qwen/skills should win a same-name collision:\n%s", got)
	}
	if got := readFile(t, filepath.Join(dir, "skills", "tree", "SKILL.md")); !strings.Contains(got, "agents only") {
		t.Errorf(".agents/skills skill not imported:\n%s", got)
	}
}

func TestImportFromQwen_KeepsSkillInvocationFieldsShared(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, ".qwen/skills/deploy/SKILL.md"), "---\nname: deploy\ndescription: Ship\ndisable-model-invocation: true\nuser-invocable: true\npaths:\n  - deploy/**\n---\nRun it.\n")

	if err := importFromQwen(dir, rootSources()); err != nil {
		t.Fatal(err)
	}

	got := readFile(t, filepath.Join(dir, "skills", "deploy", "SKILL.md"))
	if strings.Contains(got, "x-qwen") {
		t.Errorf("invocation fields should stay shared, not under x-qwen:\n%s", got)
	}
	for _, want := range []string{"disable-model-invocation: true", "user-invocable: true", "- deploy/**"} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q:\n%s", want, got)
		}
	}
}

func TestImportFromQwen_KeepsAgentHooksNative(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, ".qwen/agents/rev.md"), "---\nname: rev\ndescription: Review\nbackground: true\nhooks:\n  PreToolUse:\n    - matcher: ^run_shell_command$\n      hooks:\n        - type: command\n          command: ./guard.sh\n---\nReview.\n")

	if err := importFromQwen(dir, rootSources()); err != nil {
		t.Fatal(err)
	}

	got := readFile(t, filepath.Join(dir, "agents", "rev.md"))
	entry, err := spec.ParseMarkdownBytes(spec.KindAgent, []byte(got))
	if err != nil {
		t.Fatal(err)
	}
	if entry.Meta["background"] != true {
		t.Errorf("background should be shared:\n%s", got)
	}
	if _, shared := entry.Meta["hooks"]; shared {
		t.Errorf("Qwen hooks carry Qwen tool names and must stay under x-qwen:\n%s", got)
	}
	native, _ := entry.Meta["x-qwen"].(map[string]any)
	if _, ok := native["hooks"]; !ok {
		t.Errorf("hooks missing from x-qwen:\n%s", got)
	}
}
