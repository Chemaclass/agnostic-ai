package cli

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/errs"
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

// lint and validate worded a duplicate name differently, and the
// validate line had no code to pass to explain (#4193).
func TestLintAndValidate_NameADuplicateWithOneSentence(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "agnostic-ai.yaml"), "version: 1\ntargets: [claude]\n")
	writeFile(t, filepath.Join(dir, ".agnostic-ai", "agents", "helper.md"), "---\nname: helper\ndescription: one\n---\nOne.\n")
	writeFile(t, filepath.Join(dir, ".agnostic-ai", "agents", "helper2.md"), "---\nname: helper\ndescription: two\n---\nTwo.\n")
	testutil.Chdir(t, dir)

	const sentence = `duplicate agent name "helper"; .agnostic-ai/agents/helper2.md wins and this spec reaches no tool`
	lintOut, _, lintErr := runSplit(t, "lint")
	if lintErr == nil {
		t.Errorf("lint passed with two agents named helper:\n%s", lintOut)
	}
	lintLine := "LINT003 [error] " + filepath.Join(".agnostic-ai", "agents", "helper.md") + ": " + sentence
	if !strings.HasPrefix(lintOut, lintLine+"\n") {
		t.Errorf("lint output does not start with %q:\n%s", lintLine, lintOut)
	}
	validateOut, _, validateErr := runSplit(t, "validate")
	if validateErr == nil {
		t.Errorf("validate passed with two agents named helper:\n%s", validateOut)
	}
	want := "loaded 1 spec.\n1 issue found:\n    LINT003 .agnostic-ai/agents/helper.md: " + sentence + "\n"
	if validateOut != want {
		t.Errorf("validate stdout = %q, want %q", validateOut, want)
	}
}

// clineMCPProject writes a project whose one target, cline, reads no MCP
// server, with one MCP spec and the given extra config and spec lines.
func clineMCPProject(t *testing.T, config, mcp string) {
	t.Helper()
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "agnostic-ai.yaml"), "version: 1\ntargets: [cline]\n"+config)
	writeFile(t, filepath.Join(dir, ".agnostic-ai", "mcps", "files.yaml"), "command: npx\n"+mcp)
	testutil.Chdir(t, dir)
	silence(t)
}

// With on-unsupported: error sync rejects a spec its target cannot
// take, so validate must not pass it with a note.
func TestValidate_FailsOnASpecSyncRejectsUnderOnUnsupportedError(t *testing.T) {
	clineMCPProject(t, "on-unsupported: error\n", "")
	file := filepath.Join(".agnostic-ai", "mcps", "files.yaml")

	lintOut, _, lintErr := runSplit(t, "lint")
	if lintErr != nil {
		t.Errorf("LINT004 stays a warning for lint: %v", lintErr)
	}
	prefix := "LINT004 [warn] " + file + ": "
	line, _ := lineWithPrefix(lintOut, prefix)
	sentence := strings.TrimPrefix(line, prefix)
	if !strings.HasPrefix(sentence, "mcp spec not consumed by any enabled target; targets that support mcps: ") {
		t.Fatalf("lint did not report %s as LINT004:\n%s", file, lintOut)
	}

	out, notes, err := runSplit(t, "validate")
	if err == nil {
		t.Errorf("validate passed a spec sync rejects")
	}
	want := "loaded 1 spec.\n1 issue found:\n    LINT004 " + file + ": " + sentence + "; sync fails on it under on-unsupported: error\n"
	if out != want {
		t.Errorf("validate stdout = %q, want %q", out, want)
	}
	if notes != "" {
		t.Errorf("the issue must not print as a note too, stderr = %q", notes)
	}
	if _, syncErr := runCLI(t, "sync"); errs.CodeOf(syncErr) != errs.CodeUnsupportedKind {
		t.Errorf("sync should reject the same spec, got %v", syncErr)
	}
}

// Under the default policy sync skips the spec and passes, and so does
// validate, with the note.
func TestValidate_PassesOnASpecSyncSkipsUnderTheDefaultPolicy(t *testing.T) {
	clineMCPProject(t, "", "")

	out, notes, err := runSplit(t, "validate")
	if err != nil || out != "loaded 1 spec. ok.\n" {
		t.Errorf("validate err = %v, stdout = %q", err, out)
	}
	if !strings.HasPrefix(notes, "note: LINT004 "+filepath.Join(".agnostic-ai", "mcps", "files.yaml")+": mcp spec not consumed by any enabled target; ") || strings.Contains(notes, "on-unsupported") {
		t.Errorf("validate stderr = %q, want the plain LINT004 note", notes)
	}
	if _, syncErr := runCLI(t, "sync"); syncErr != nil {
		t.Errorf("sync should pass: %v", syncErr)
	}
}

// A spec whose own targets list leaves out every enabled tool is never
// handed to one, so sync passes under the error policy and so does validate.
func TestValidate_PassesOnASpecItsOwnTargetsKeepFromSync(t *testing.T) {
	clineMCPProject(t, "on-unsupported: error\n", "targets: [claude]\n")

	out, _, err := runSplit(t, "validate")
	if err != nil || out != "loaded 1 spec. ok.\n" {
		t.Errorf("validate err = %v, stdout = %q", err, out)
	}
	if _, syncErr := runCLI(t, "sync"); syncErr != nil {
		t.Errorf("sync should pass: %v", syncErr)
	}
}

// Under on-unsupported: error sync fails on a spec it hands cline, which
// reads no MCP server, although claude reads it. validate must fail too.
func TestValidate_FailsOnASpecOneTargetRejectsUnderOnUnsupportedError(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "agnostic-ai.yaml"), "version: 1\ntargets: [claude, cline]\non-unsupported: error\n")
	writeFile(t, filepath.Join(dir, ".agnostic-ai", "mcps", "files.yaml"), "command: npx\n")
	testutil.Chdir(t, dir)
	silence(t)

	out, notes, err := runSplit(t, "validate")
	if err == nil {
		t.Errorf("validate passed a spec sync rejects")
	}
	want := "loaded 1 spec.\n1 issue found:\n    " + filepath.Join(".agnostic-ai", "mcps", "files.yaml") +
		": cline does not support mcps; sync fails on it under on-unsupported: error\n"
	if out != want || notes != "" {
		t.Errorf("validate stdout = %q, stderr = %q, want stdout %q", out, notes, want)
	}
	if _, syncErr := runCLI(t, "sync"); errs.CodeOf(syncErr) != errs.CodeUnsupportedKind {
		t.Errorf("sync should reject the same spec, got %v", syncErr)
	}
}

// Under the default policy sync skips the spec for cline and passes, and
// so does validate, with no note: claude reads the spec.
func TestValidate_PassesOnASpecOneTargetSkipsUnderTheDefaultPolicy(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "agnostic-ai.yaml"), "version: 1\ntargets: [claude, cline]\n")
	writeFile(t, filepath.Join(dir, ".agnostic-ai", "mcps", "files.yaml"), "command: npx\n")
	testutil.Chdir(t, dir)
	silence(t)

	out, notes, err := runSplit(t, "validate")
	if err != nil || out != "loaded 1 spec. ok.\n" || notes != "" {
		t.Errorf("validate err = %v, stdout = %q, stderr = %q", err, out, notes)
	}
	if _, syncErr := runCLI(t, "sync"); syncErr != nil {
		t.Errorf("sync should pass: %v", syncErr)
	}
}

// sync hands the caveman built-in skill to ellipsis, which reads no skills.
// Under the error policy that fails sync, so validate must fail too;
// under the default policy both pass and a built-in spec gets no note.
func TestValidate_AgreesWithSyncOnABuiltinSpecEllipsisCannotTake(t *testing.T) {
	for _, tc := range []struct{ name, policy, out string }{
		{"default policy", "", "loaded 1 spec. ok.\n"},
		{"error policy", "on-unsupported: error\n", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			silence(t)
			testutil.Chdir(t, t.TempDir())
			t.Setenv("HOME", t.TempDir())
			t.Setenv("AGNOSTIC_AI_HOME", t.TempDir())
			writeFile(t, "agnostic-ai.yaml", "version: 1\ntargets: [ellipsis]\nbuiltins: [caveman]\n"+tc.policy)
			out, notes, err := runSplit(t, "validate")
			_, syncErr := runCLI(t, "sync")
			if tc.out != "" {
				if err != nil || out != tc.out || notes != "" || syncErr != nil {
					t.Errorf("validate err = %v, stdout = %q, stderr = %q; sync err = %v", err, out, notes, syncErr)
				}
				return
			}
			if err == nil || errs.CodeOf(syncErr) != errs.CodeUnsupportedKind {
				t.Errorf("validate err = %v, stdout = %q; sync err = %v; want both to fail", err, out, syncErr)
			}
			if want := "loaded 1 spec.\n1 issue found:\n    builtin:caveman: ellipsis does not support skills; sync fails on it under on-unsupported: error\n"; out != want {
				t.Errorf("validate stdout = %q, want %q", out, want)
			}
		})
	}
}

// sync routes an agent-only MCP server into the agent files that name it
// and out of every project MCP bundle, cline's included, so under the
// error policy cline never rejects it. validate must pass as sync does.
func TestValidate_PassesOnAnAgentOnlyServerSyncKeepsFromCline(t *testing.T) {
	silence(t)
	testutil.Chdir(t, t.TempDir())
	writeFile(t, "agnostic-ai.yaml", "version: 1\ntargets: [claude, cline]\nbuiltins: []\non-unsupported: error\n")
	writeFile(t, filepath.Join(".agnostic-ai", "mcps", "files.yaml"), "command: npx\nagent-only: true\n")
	writeFile(t, filepath.Join(".agnostic-ai", "agents", "helper.md"), "---\nname: helper\ndescription: Helps with files.\nmcpServers: [files]\n---\nYou help.\n")
	out, notes, err := runSplit(t, "validate")
	if err != nil || out != "loaded 2 specs. ok.\n" || notes != "" {
		t.Errorf("validate err = %v, stdout = %q, stderr = %q", err, out, notes)
	}
	if _, syncErr := runCLI(t, "sync"); syncErr != nil {
		t.Errorf("sync should pass: %v", syncErr)
	}
}
