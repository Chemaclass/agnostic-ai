package permrule

import (
	"errors"
	"testing"
)

func TestQoderIfRuns_MatchesToolAndPrimaryArgument(t *testing.T) {
	bash := []byte(`{"tool_name":"Bash","tool_input":{"command":"git push"}}`)
	write := []byte(`{"tool_name":"Write","tool_input":{"file_path":"/p/src/a.ts"}}`)
	for _, tc := range []struct {
		rule string
		body []byte
		want bool
	}{
		{"Bash", bash, true},
		{"Bash(git *)", bash, true},
		{"Bash(npm *)", bash, false},
		{"Write|Edit", write, true},
		{"Write(*.ts)", write, true},
		{"Edit(*.ts)", write, false},
	} {
		if got, err := QoderIfRuns(tc.rule, "PreToolUse", tc.body); err != nil || got != tc.want {
			t.Errorf("QoderIfRuns(%q) = %t %v, want %t", tc.rule, got, err, tc.want)
		}
	}
	if got, err := QoderIfRuns("Bash", "UserPromptSubmit", []byte(`{"prompt":"x"}`)); err != nil || got {
		t.Errorf("a prompt event without a tool name: %t %v, want no match", got, err)
	}
	for _, body := range []string{`{}`, `{"tool_name":null}`} {
		if _, err := QoderIfRuns("Bash", "PreToolUse", []byte(body)); !isInputError(err) {
			t.Errorf("PreToolUse %s: err = %v, want an input error", body, err)
		}
	}
	var unbuilt Unbuilt
	if _, err := QoderIfRuns("Grep(*.go)", "PreToolUse", []byte(`{"tool_name":"Grep","tool_input":{"pattern":"x"}}`)); !errors.As(err, &unbuilt) {
		t.Errorf("an undocumented primary argument must be unbuilt, got %v", err)
	}
}

func isInputError(err error) bool {
	var input InputError
	return errors.As(err, &input)
}
