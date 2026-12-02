package integration

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestImportClaude_QuotesLooseSkillDescription(t *testing.T) {
	binary := builtBinary(t)
	dir := t.TempDir()
	run := func(args ...string) {
		t.Helper()
		cmd := exec.Command(binary, args...)
		cmd.Dir = dir
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("%v: %v\n%s", args, err, out)
		}
	}
	const (
		loose  = "---\nname: greet\ndescription: Use when: the user says hi\n---\n\nSay hi back.\n"
		quoted = "---\nname: greet\ndescription: \"Use when: the user says hi\"\n---\n\nSay hi back.\n"
		valid  = "---\nname: wave\ndescription: 'Use when: waving' # keep this style\n---\n\nWave back.\n"
		notes  = "---\ndescription: Asset text: keep as written\n---\n\nA greeting example.\n"
	)
	for path, content := range map[string]string{
		"agnostic-ai.yaml":                         "version: 1\ntargets: [claude]\n",
		".claude/skills/greet/SKILL.md":            loose,
		".claude/skills/greet/references/notes.md": notes,
		".claude/skills/wave/SKILL.md":             valid,
	} {
		file := filepath.Join(dir, path)
		must(t, os.MkdirAll(filepath.Dir(file), 0o755))
		must(t, os.WriteFile(file, []byte(content), 0o644))
	}

	run("import", "claude")
	for path, want := range map[string]string{
		".claude/skills/greet/SKILL.md":                 loose,
		".agnostic-ai/skills/greet/SKILL.md":            quoted,
		".agnostic-ai/skills/greet/references/notes.md": notes,
		".agnostic-ai/skills/wave/SKILL.md":             valid,
	} {
		if got := readFile(t, filepath.Join(dir, path)); got != want {
			t.Errorf("%s = %q, want %q", path, got, want)
		}
	}
	run("validate")
}
