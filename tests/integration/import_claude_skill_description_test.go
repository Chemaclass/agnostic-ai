package integration

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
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
		framed = "\U0000FEFF\r\n\r\n---  \r\nname: welcome\r\ndescription: Use when: new people arrive\r\n  # keep this comment\r\n---\r\n\r\nGreet them.\r\n"
	)
	framedQuoted := strings.Replace(framed, "Use when: new people arrive", `"Use when: new people arrive"`, 1)
	for path, content := range map[string]string{
		"agnostic-ai.yaml":                         "version: 1\ntargets: [claude]\n",
		".claude/skills/greet/SKILL.md":            loose,
		".claude/skills/greet/references/notes.md": notes,
		".claude/skills/wave/SKILL.md":             valid,
		".claude/skills/welcome/SKILL.md":          framed,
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
		".claude/skills/welcome/SKILL.md":               framed,
		".agnostic-ai/skills/welcome/SKILL.md":          framedQuoted,
	} {
		if got := readFile(t, filepath.Join(dir, path)); got != want {
			t.Errorf("%s = %q, want %q", path, got, want)
		}
	}
	run("validate")
	run("sync", "--gitignore", "off")
	run("sync", "--check", "--gitignore", "off")
	run("import", "claude")
	if got := readFile(t, filepath.Join(dir, ".agnostic-ai/skills/welcome/SKILL.md")); got != framedQuoted {
		t.Errorf("the portable skill changed after sync and re-import:\n%q, want %q", got, framedQuoted)
	}
}

func TestImportClaude_ScopesRepairedSkillInItsExistingFrontmatter(t *testing.T) {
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
		native = ".claude/skills/welcome/SKILL.md"
		source = ".agnostic-ai/skills/welcome/SKILL.md"
		opener = "\U0000FEFF\r\n\r\n---  \r\n"
		body   = "\r\n---\r\n\r\nGreet them.\r\n"
		loose  = opener + "name: welcome\r\ndescription: Use when: new people arrive\r\n  # keep this comment" + body
		quoted = opener + "name: welcome\r\ndescription: \"Use when: new people arrive\"\r\n  # keep this comment\r\ntargets: [claude]" + body
	)
	for path, content := range map[string]string{
		"agnostic-ai.yaml":             "version: 1\ntargets: [claude, codex]\n",
		native:                         loose,
		".codex/skills/other/SKILL.md": "---\nname: other\ndescription: Use this in Codex.\n---\n\nOther body.\n",
	} {
		file := filepath.Join(dir, path)
		must(t, os.MkdirAll(filepath.Dir(file), 0o755))
		must(t, os.WriteFile(file, []byte(content), 0o644))
	}

	run("import", "claude")
	if got := readFile(t, filepath.Join(dir, source)); got != quoted {
		t.Errorf("the scope should be in the repaired header:\n%q, want %q", got, quoted)
	}
	if got := readFile(t, filepath.Join(dir, native)); got != loose {
		t.Errorf("the native skill changed:\n%q, want %q", got, loose)
	}
	run("validate")
	run("sync", "--gitignore", "off")
	run("sync", "--check", "--gitignore", "off")
	if _, err := os.Stat(filepath.Join(dir, ".agents/skills/welcome/SKILL.md")); !os.IsNotExist(err) {
		t.Errorf("the Claude skill should be excluded from Codex: %v", err)
	}
}
