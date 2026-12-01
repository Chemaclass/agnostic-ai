package cli

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/errs"
	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

// validate had no --json, so CI and editors parsed its text (#4192).
func TestValidateJSON_CleanProjectPrintsEmptyFindings(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "agnostic-ai.yaml"), "version: 1\ntargets: [claude]\n")
	writeFile(t, filepath.Join(dir, ".agnostic-ai", "rules", "tone.md"), "---\ndescription: x\n---\nBody.\n")
	testutil.Chdir(t, dir)

	stdout, stderr, err := runSplit(t, "validate", "--json")
	if err != nil {
		t.Fatalf("validate --json failed on a clean project: %v\n%s", err, stderr)
	}
	const want = "{\n  \"version\": \"1\",\n  \"command\": \"validate\",\n  \"findings\": []\n}\n"
	if stdout != want {
		t.Errorf("stdout =\n%s\nwant\n%s", stdout, want)
	}
}

// An issue is an error finding and a note a warn finding, in the order
// the text output prints them: notes first, then issues.
func TestValidateJSON_ReportsErrorsAndWarningsInStableOrder(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "agnostic-ai.yaml"), "version: 1\ntargets: [claude]\nsources:\n  hooks: missing\n")
	writeFile(t, filepath.Join(dir, ".agnostic-ai", "rules", "broken.md"), "---\ndescription: unterminated\nBody here\n")
	writeFile(t, filepath.Join(dir, ".agnostic-ai", "agents", "helper.md"), "---\nname: helper\ndescription: one\n---\nOne.\n")
	writeFile(t, filepath.Join(dir, ".agnostic-ai", "agents", "helper2.md"), "---\nname: helper\ndescription: two\n---\nTwo.\n")
	testutil.Chdir(t, dir)

	stdout, _, err := runSplit(t, "validate", "--json")
	if err == nil {
		t.Fatalf("validate --json passed on a failing project:\n%s", stdout)
	}
	const want = `{
  "version": "1",
  "command": "validate",
  "findings": [
    {
      "code": "",
      "severity": "warn",
      "path": "missing",
      "field": "sources.hooks",
      "message": "directory not found (no hooks will be emitted)"
    },
    {
      "code": "LINT003",
      "severity": "error",
      "path": ".agnostic-ai/agents/helper.md",
      "field": "name",
      "message": "duplicate agent name \"helper\"; .agnostic-ai/agents/helper2.md wins and this spec reaches no tool"
    },
    {
      "code": "LINT006",
      "severity": "error",
      "path": ".agnostic-ai/rules/broken.md",
      "field": "frontmatter",
      "message": "frontmatter opens with ` + "`---`" + ` but is never closed; add the closing ` + "`---`" + ` or the block is emitted as body text"
    }
  ]
}
`
	if stdout != want {
		t.Errorf("stdout =\n%s\nwant\n%s", stdout, want)
	}
	// The text output keeps the unclosed block's line without a code.
	text, _, _ := runSplit(t, "validate")
	line := "    " + filepath.Join(".agnostic-ai", "rules", "broken.md") + ": frontmatter opens with `---` but is never closed; add the closing `---` or the block is emitted as body text\n"
	if !strings.Contains(text, line) {
		t.Errorf("text output lacks %q:\n%s", line, text)
	}
}

// --json keeps the exit status of the text output: 0 on a clean, empty
// or notes-only project, 1 on any issue.
func TestValidateJSON_ExitStatusMatchesTextOutput(t *testing.T) {
	for name, files := range map[string]map[string]string{
		"clean":      {".agnostic-ai/rules/tone.md": "---\ndescription: x\n---\nBody.\n"},
		"empty":      {},
		"failing":    {".agnostic-ai/rules/broken.md": "---\ndescription: unterminated\nBody here\n"},
		"notes only": {".agnostic-ai/commands/ship.md": "---\ndescription: ship\n---\nShip it.\n"},
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			writeFile(t, filepath.Join(dir, "agnostic-ai.yaml"), "version: 1\ntargets: [aider]\n")
			for path, body := range files {
				writeFile(t, filepath.Join(dir, path), body)
			}
			testutil.Chdir(t, dir)

			_, _, textErr := runSplit(t, "validate")
			stdout, _, jsonErr := runSplit(t, "validate", "--json")
			if (textErr == nil) != (jsonErr == nil) {
				t.Errorf("text err = %v, --json err = %v; want the same exit status", textErr, jsonErr)
			}
			if !json.Valid([]byte(stdout)) {
				t.Errorf("stdout is not one JSON document:\n%s", stdout)
			}
		})
	}
}

// stdout holds only the JSON document: the empty hint and each note
// stay on stderr, as lint --json keeps them there.
func TestValidateJSON_StdoutHoldsOnlyJSON(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "agnostic-ai.yaml"), "version: 1\ntargets: [claude]\nsources:\n  rules: missing\n")
	testutil.Chdir(t, dir)

	stdout, stderr, err := runSplit(t, "validate", "--json", "-v")
	if err != nil {
		t.Fatalf("validate --json failed: %v\n%s", err, stderr)
	}
	var report struct {
		Findings []map[string]any `json:"findings"`
	}
	dec := json.NewDecoder(strings.NewReader(stdout))
	if err := dec.Decode(&report); err != nil {
		t.Fatalf("stdout is not JSON: %v\n%s", err, stdout)
	}
	if dec.More() {
		t.Errorf("stdout holds more than the JSON document:\n%s", stdout)
	}
	if len(report.Findings) != 1 {
		t.Errorf("findings = %v, want the missing source note", report.Findings)
	}
	if !strings.Contains(stderr, "note: ") {
		t.Errorf("stderr lost the note:\n%s", stderr)
	}
}

// An error before validation runs prints no JSON: stdout stays empty and
// stderr names the coded error, as every other --json command does.
func TestValidateJSON_ConfigErrorLeavesStdoutEmpty(t *testing.T) {
	testutil.Chdir(t, t.TempDir())

	stdout, _, err := runSplit(t, "validate", "--json")
	if errs.CodeOf(err) != errs.CodeConfigMissing {
		t.Fatalf("err = %v, want %s", err, errs.CodeConfigMissing)
	}
	if stdout != "" {
		t.Errorf("stdout = %q, want nothing", stdout)
	}
}

// --fix changes nothing, so beside --json it is a flag conflict, and
// stdout stays empty: the deprecation notice goes to stderr.
func TestValidateJSON_RejectsFix(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "agnostic-ai.yaml"), "version: 1\ntargets: [claude]\n")
	testutil.Chdir(t, dir)

	stdout, stderr, err := runSplit(t, "validate", "--json", "--fix")
	if errs.CodeOf(err) != errs.CodeFlagConflict {
		t.Errorf("err = %v, want %s", err, errs.CodeFlagConflict)
	}
	if stdout != "" {
		t.Errorf("stdout = %q, want nothing", stdout)
	}
	if !strings.Contains(stderr, fixDeprecatedNotice) {
		t.Errorf("stderr lacks the --fix notice:\n%s", stderr)
	}
}

// cobra printed the --fix notice on stdout, mixed into the result.
func TestValidate_FixNoticeGoesToStderr(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "agnostic-ai.yaml"), "version: 1\ntargets: [claude]\n")
	testutil.Chdir(t, dir)

	stdout, stderr, err := runSplit(t, "validate", "--fix")
	if err != nil {
		t.Fatalf("validate --fix must keep running for scripts that pass it: %v", err)
	}
	if stdout != "loaded 0 specs. ok.\n" {
		t.Errorf("stdout = %q, want only the verdict line", stdout)
	}
	if !strings.Contains(stderr, fixDeprecatedNotice) {
		t.Errorf("stderr lacks the --fix notice:\n%s", stderr)
	}
}

// fixDeprecatedNotice is the line validate --fix prints, worded as cobra
// printed it.
const fixDeprecatedNotice = "Flag --fix has been deprecated, it never had an issue to repair, so it changes nothing; drop it\n"
