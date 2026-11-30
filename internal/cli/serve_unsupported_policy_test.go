package cli

import (
	"encoding/json"
	"net/http"
	"path/filepath"
	"slices"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/errs"
	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

// unsupportedPolicies pairs each on-unsupported line with the problem
// validate reports for an MCP spec on [claude, cline], or "" when it
// passes. The web client must say the same.
var unsupportedPolicies = []struct{ name, config, problem string }{
	{"default policy", "", ""},
	{"error policy", "on-unsupported: error\n", "cline does not support mcps; sync fails on it under on-unsupported: error"},
}

// claudeClineMCPProject writes a project on [claude, cline] with one MCP
// spec, which claude reads and cline does not, and returns the spec path.
func claudeClineMCPProject(t *testing.T, config string) string {
	t.Helper()
	writeFile(t, "agnostic-ai.yaml", "version: 1\ntargets: [claude, cline]\nbuiltins: []\n"+config)
	file := filepath.Join(".agnostic-ai", "mcps", "files.yaml")
	writeFile(t, file, "command: npx\n")
	return file
}

// validateAgrees fails the test unless validate passes exactly when
// problem is empty.
func validateAgrees(t *testing.T, problem string) {
	t.Helper()
	if _, err := runCLI(t, "validate"); (err == nil) != (problem == "") {
		t.Errorf("validate err = %v, want a failure only for %q", err, problem)
	}
}

// The edit check runs before the web client saves a field.
func TestServeEdit_ValidationProblemsAgreeWithValidateUnderEitherPolicy(t *testing.T) {
	for _, tc := range unsupportedPolicies {
		t.Run(tc.name, func(t *testing.T) {
			silence(t)
			project := t.TempDir()
			testutil.Chdir(t, project)
			file := claudeClineMCPProject(t, tc.config)
			var want []string
			if tc.problem != "" {
				want = []string{filepath.ToSlash(file) + ": " + tc.problem}
			}
			got, err := newEditHandler(project, false).validationProblems()
			if err != nil || !slices.Equal(got, want) {
				t.Errorf("problems = %q, %v, want %q", got, err, want)
			}
			validateAgrees(t, tc.problem)
		})
	}
}

// The hook form writes a portable hook. sync translates it for claude
// and leaves it out of aider's bundle, as aider maps no portable event,
// so even under the error policy aider never rejects it. The form,
// validate and sync all accept it under either policy.
func TestServeEditHook_SyncValidateAndFormAcceptAPortableHookAiderNeverGets(t *testing.T) {
	for _, policy := range []string{"", "on-unsupported: error\n"} {
		t.Run(policy, func(t *testing.T) {
			silence(t)
			project := t.TempDir()
			testutil.Chdir(t, project)
			writeFile(t, "agnostic-ai.yaml", "version: 1\ntargets: [claude, aider]\nbuiltins: []\n"+policy)
			preview := hookEditPreview(t, newEditHandler(project, false), hookEditBody("lint-on-stop", "stop", "make lint"))
			writeFile(t, preview.File, preview.Spec)
			out, notes, err := runSplit(t, "validate")
			if err != nil || out != "loaded 1 spec. ok.\n" || notes != "" {
				t.Errorf("validate err = %v, stdout = %q, stderr = %q", err, out, notes)
			}
			if _, syncErr := runCLI(t, "sync"); syncErr != nil {
				t.Errorf("sync should pass: %v", syncErr)
			}
		})
	}
}

// A native event hook has no translation, so sync hands it to aider too,
// and under the error policy aider rejects it. validate says so.
func TestValidate_FailsOnANativeHookAiderGetsUnderOnUnsupportedError(t *testing.T) {
	silence(t)
	testutil.Chdir(t, t.TempDir())
	writeFile(t, "agnostic-ai.yaml", "version: 1\ntargets: [claude, aider]\nbuiltins: []\non-unsupported: error\n")
	file := filepath.Join(".agnostic-ai", "hooks", "lint-on-stop.yaml")
	writeFile(t, file, "name: lint-on-stop\nevent: Stop\ncommand: make lint\n")
	out, _, err := runSplit(t, "validate")
	want := "loaded 1 spec.\n1 issue found:\n    " + file + ": aider does not support hooks; sync fails on it under on-unsupported: error\n"
	if err == nil || out != want {
		t.Errorf("validate err = %v, stdout = %q, want %q", err, out, want)
	}
	if _, syncErr := runCLI(t, "sync"); errs.CodeOf(syncErr) != errs.CodeUnsupportedKind {
		t.Errorf("sync should reject the same spec, got %v", syncErr)
	}
}

// The built-in plan refuses any change to a project sync rejects, here
// for the reason validate gives, and allows it when validate passes.
func TestBuiltinChanges_PlanAgreesWithValidateUnderEitherPolicy(t *testing.T) {
	for _, tc := range []struct{ name, config, refusal string }{
		{"default policy", "", ""},
		{"error policy", "on-unsupported: error\n", "cline: [AAI-002]   ! cline: 1 mcp skipped (target does not support mcp)"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := builtinChangeProject(t)
			claudeClineMCPProject(t, tc.config)
			rec := postEdit(t, newBuiltinChangeHandler(root, false), builtinPreviewPath, `{"audience":"shared","name":"caveman","enabled":true}`, nil)
			var reply editError
			if err := json.Unmarshal(rec.Body.Bytes(), &reply); err != nil {
				t.Fatal(err)
			}
			if tc.refusal == "" {
				if rec.Code != http.StatusOK {
					t.Errorf("preview = %d %s", rec.Code, rec.Body)
				}
			} else if rec.Code == http.StatusOK || reply.Error != tc.refusal {
				t.Errorf("preview = %d %s, want the error %q", rec.Code, rec.Body, tc.refusal)
			}
			validateAgrees(t, tc.refusal)
		})
	}
}
