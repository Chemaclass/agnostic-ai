package cli

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

// lineWithPrefix returns the first line of out that starts with prefix.
func lineWithPrefix(out, prefix string) (string, bool) {
	for _, line := range strings.Split(out, "\n") {
		if strings.HasPrefix(line, prefix) {
			return line, true
		}
	}
	return "", false
}

// assertDeadSpecAgreement writes one spec that target does not read and
// checks that lint and validate both pass and print the same sentence.
func assertDeadSpecAgreement(t *testing.T, target, file, content, message string) {
	t.Helper()
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "agnostic-ai.yaml"), "version: 1\ntargets: ["+target+"]\n")
	writeFile(t, filepath.Join(dir, file), content)
	testutil.Chdir(t, dir)

	lintOut, _, lintErr := runSplit(t, "lint")
	validateOut, validateNotes, validateErr := runSplit(t, "validate")
	if lintErr != nil || validateErr != nil {
		t.Fatalf("both commands must pass: lint err %v, validate err %v\n%s\n%s", lintErr, validateErr, lintOut, validateOut)
	}
	prefix := "LINT004 [warn] " + file + ": "
	line, ok := lineWithPrefix(lintOut, prefix)
	if !ok {
		t.Fatalf("lint did not report %s as LINT004:\n%s", file, lintOut)
	}
	sentence := strings.TrimPrefix(line, prefix)
	if !strings.HasPrefix(sentence, message) {
		t.Errorf("lint message = %q, want it to start with %q", sentence, message)
	}
	if want := "note: LINT004 " + file + ": " + sentence + "\n"; validateNotes != want {
		t.Errorf("validate stderr = %q, want %q", validateNotes, want)
	}
	if want := "loaded 1 spec. ok.\n"; validateOut != want {
		t.Errorf("validate stdout = %q, want %q", validateOut, want)
	}
}

// lint warned about an MCP server no enabled target reads and passed,
// while validate failed on it with another sentence (#4193).
func TestLintAndValidate_AgreeOnAnMCPNoTargetReads(t *testing.T) {
	assertDeadSpecAgreement(t, "cline", filepath.Join(".agnostic-ai", "mcps", "files.yaml"),
		"command: npx\nargs: [\"-y\", \"some-server\"]\n",
		"mcp spec not consumed by any enabled target; targets that support mcps: ")
}

// validate said nothing about an agent no enabled target reads, as its
// own list of kinds left agents, skills and rules out (#4193).
func TestLintAndValidate_AgreeOnAnAgentNoTargetReads(t *testing.T) {
	assertDeadSpecAgreement(t, "pi", filepath.Join(".agnostic-ai", "agents", "helper.md"),
		"---\nname: helper\ndescription: Helps\n---\nYou help.\n",
		"agent spec not consumed by any enabled target; targets that support agents: ")
}

// Every spec of the kind is named, as lint names them.
func TestValidate_NotesEachSpecNoTargetReads(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "agnostic-ai.yaml"), "version: 1\ntargets: [aider, warp]\n")
	for _, name := range []string{"a", "b"} {
		writeFile(t, filepath.Join(dir, ".agnostic-ai", "hooks", name+".yaml"), "name: "+name+"\nevent: PostToolUse\ncommand: \"true\"\n")
	}
	testutil.Chdir(t, dir)

	_, notes, err := runSplit(t, "validate")
	if err != nil {
		t.Fatalf("validate failed on hooks lint and sync accept: %v", err)
	}
	for _, name := range []string{"a", "b"} {
		prefix := "note: LINT004 " + filepath.Join(".agnostic-ai", "hooks", name+".yaml") + ": hook spec not consumed by any enabled target; targets that support hooks: "
		if _, ok := lineWithPrefix(notes, prefix); !ok {
			t.Errorf("validate stderr lacks a line starting %q:\n%s", prefix, notes)
		}
	}
}
