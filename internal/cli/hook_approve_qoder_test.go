package cli

import "testing"

func TestRunsQoderApproval(t *testing.T) {
	for command, want := range map[string]bool{
		"agnostic-ai hook approve --target qoder":                                       true,
		"agnostic-ai hook approve --target=qoder":                                       true,
		"agnostic-ai hook approve -t qoder":                                             true,
		"agnostic-ai hook approve --target 'qoder'":                                     true,
		"export AGNOSTIC_AI_TARGET=qoder; agnostic-ai hook approve":                     true,
		"agnostic-ai hook approve --target claude":                                      false,
		"agnostic-ai hook approve --target=qwen; echo qoder":                            false,
		"export AGNOSTIC_AI_TARGET=claude; agnostic-ai hook approve":                    false,
		"agnostic-ai project -- hook memory --target qoder":                             false,
		"agnostic-ai hook approve --target claude || agnostic-ai hook approve -t qoder": true,
	} {
		if got := runsQoderApproval([]byte(`{"command":"` + command + `"}`)); got != want {
			t.Errorf("%s = %v, want %v", command, got, want)
		}
	}
}
