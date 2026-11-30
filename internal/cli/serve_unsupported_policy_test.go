package cli

import (
	"encoding/json"
	"net/http"
	"path/filepath"
	"slices"
	"testing"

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

// The hook form refuses a hook sync rejects for aider, which runs no
// hooks, only under the error policy: claude runs it.
func TestServeEditHook_AgreesWithValidateUnderEitherPolicy(t *testing.T) {
	for _, tc := range []struct{ name, config, problem string }{
		{"default policy", "", ""},
		{"error policy", "on-unsupported: error\n", ".agnostic-ai/hooks/lint-on-stop.yaml: aider does not support hooks; sync fails on it under on-unsupported: error"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			silence(t)
			project := t.TempDir()
			testutil.Chdir(t, project)
			writeFile(t, "agnostic-ai.yaml", "version: 1\ntargets: [claude, aider]\nbuiltins: []\n"+tc.config)
			rec := hookEditRequest(t, newEditHandler(project, false), hookEditBody("lint-on-stop", "stop", "make lint"))
			var reply editError
			if err := json.Unmarshal(rec.Body.Bytes(), &reply); err != nil {
				t.Fatal(err)
			}
			if tc.problem == "" {
				if rec.Code != http.StatusOK {
					t.Errorf("preview = %d %s", rec.Code, rec.Body)
				}
			} else if rec.Code != http.StatusUnprocessableEntity || !slices.Equal(reply.Problems, []string{tc.problem}) {
				t.Errorf("preview = %d %s, want the problem %q", rec.Code, rec.Body, tc.problem)
			}
			writeFile(t, filepath.Join(".agnostic-ai", "hooks", "lint-on-stop.yaml"), "name: lint-on-stop\non: stop\ncommand: make lint\n")
			validateAgrees(t, tc.problem)
		})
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
