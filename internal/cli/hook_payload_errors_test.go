package cli

import (
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

func TestHookPayloadErrors_ArePlain(t *testing.T) {
	testutil.TempCwd(t)
	for payload, want := range map[string]string{
		`{nope`:                                  "read claude hook payload: not valid JSON",
		`{"tool_name":"Write","tool_input":"x"}`: "read claude hook payload: Write tool_input: not a JSON object",
		`[]`:                                     "read claude hook payload: not a JSON object",
		`{"cwd":5}`:                              "read claude hook payload: cwd has the wrong JSON type (number)",
		`{"cwd":"x"`:                             "read claude hook payload: not valid JSON",
	} {
		_, err := runHookPaths(t, payload, "--target", "claude")
		if err == nil || err.Error() != want {
			t.Errorf("%s: err = %v, want %q", payload, err, want)
		}
	}
	for payload, want := range map[string]string{
		"":                     "parse worktree removal payload: no payload on stdin",
		"{":                    "parse worktree removal payload: not valid JSON",
		"[]":                   "parse worktree removal payload: not a JSON object",
		`{"worktree_path":12}`: "parse worktree removal payload: worktree_path has the wrong JSON type (number)",
	} {
		_, err := executeWorktreeRemoval(payload, "--repo", ".", "--allowed-root", ".")
		if err == nil || err.Error() != want {
			t.Errorf("%q: err = %v, want %q", payload, err, want)
		}
	}
}
