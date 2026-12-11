package cli

import (
	"path/filepath"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/spec"
)

func TestImportFromClaude_ImportedSpecsLeaveLintQuiet(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, ".claude/skills/style/SKILL.md"),
		"---\nname: style\ndescription: Style guide.\nallowed-tools: Read, Grep\n---\n\nBody.\n")
	writeFile(t, filepath.Join(dir, ".claude/settings.json"),
		`{"hooks":{"PreToolUse":[{"matcher":"Bash","hooks":[{"type":"command","command":"exit 0"}]}]}}`)
	if err := importFromClaude(dir, rootSources(), defaultClaudeLayout()); err != nil {
		t.Fatal(err)
	}
	skill, err := spec.ParseMarkdownBytes(spec.KindSkill, []byte(readFile(t, filepath.Join(dir, "skills/style/SKILL.md"))))
	if err != nil {
		t.Fatal(err)
	}
	hook, err := spec.ParseYAMLBytes(spec.KindHook, []byte(readFile(t, filepath.Join(dir, "hooks/pretooluse-bash-exit-0.yaml"))))
	if err != nil {
		t.Fatal(err)
	}
	entries := []spec.Entry{skill, hook}
	findings := append(lintEmptySpecs(entries), lintNearMissKeys(entries, []string{"claude", "codex"})...)
	for _, f := range findings {
		t.Errorf("%s %s: %s", f.Code, f.Path, f.Message)
	}
}
