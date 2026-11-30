package hookrun

import (
	"errors"
	"strings"
	"testing"
)

// A --payload whose matched field has another type, or lacks a field
// the event always carries, cannot be tested by the matcher. It is an
// input mistake for every target, never a hook that runs unfiltered.
func TestBuild_RawPayloadMatchFieldOfAnotherTypeIsAnInputError(t *testing.T) {
	for _, tc := range []struct {
		target, event, matcher, body, field string
	}{
		{"cursor", "beforeShellExecution", "^git", `{"command":42}`, "command"},
		{"cursor", "beforeShellExecution", "^git", `{}`, "command"},
		{"cursor", "preToolUse", "^Shell$", `{"tool_name":true}`, "tool_name"},
		{"cursor", "subagentStart", "explore", `{"subagent_type":["a"]}`, "subagent_type"},
		{"claude", "PreToolUse", "Bash", `{"tool_name":42}`, "tool_name"},
		{"claude", "PreToolUse", "Bash", `{}`, "tool_name"},
		{"codex", "PreToolUse", "Bash", `{"tool_name":null}`, "tool_name"},
		{"crush", "PreToolUse", "^bash$", `{"tool_name":1}`, "tool_name"},
		{"kiro", "PreToolUse", "shell", `{"tool_name":{}}`, "tool_name"},
		{"windsurf", "PreToolUse", "Bash", `{"tool_name":2}`, "tool_name"},
		{"antigravity", "PreToolUse", "run_command", `{"toolCall":{"name":3}}`, "toolCall.name"},
		{"antigravity", "PreToolUse", "run_command", `{"toolCall":"x"}`, "toolCall.name"},
		{"copilot", "PreToolUse", "Bash", `{"tool_name":4}`, "tool_name"},
		{"copilot", "preToolUse", "bash", `{"toolName":5}`, "toolName"},
		{"goose", "PreToolUse", "^shell$", `{"matcher_context":6}`, "matcher_context"},
	} {
		t.Run(tc.target+" "+tc.event+" "+tc.body, func(t *testing.T) {
			_, err := rawPayload(tc.target, tc.event, tc.matcher, []byte(tc.body))
			var input InputError
			if !errors.As(err, &input) || !strings.Contains(err.Error(), tc.field) {
				t.Errorf("err = %v, want an input error naming %s", err, tc.field)
			}
		})
	}
}

// A matcher that tests nothing needs no value, and an event without a
// matcher field, such as a goose session event, reads as before.
func TestBuild_RawPayloadWithoutAMatchFieldStillBuilds(t *testing.T) {
	for _, tc := range []struct {
		target, event, matcher, body string
	}{
		{"cursor", "beforeShellExecution", "", `{"command":42}`},
		{"claude", "PreToolUse", "*", `{}`},
		{"goose", "SessionStart", "^x", `{}`},
		{"cursor", "sessionStart", "", `{}`},
	} {
		if _, err := rawPayload(tc.target, tc.event, tc.matcher, []byte(tc.body)); err != nil {
			t.Errorf("%s %s %s: %v", tc.target, tc.event, tc.body, err)
		}
	}
}

// An empty matched value is still tested: a matcher that names
// something does not fire on it, and one that tests nothing does.
func TestBuild_RawPayloadEmptyMatchValueIsStillTested(t *testing.T) {
	for _, tc := range []struct {
		target, event, matcher, body string
	}{
		{"cursor", "beforeShellExecution", "^git", `{"command":""}`},
		{"cursor", "preToolUse", "^Shell$", `{"tool_name":""}`},
		{"claude", "PreToolUse", "Bash", `{"tool_name":""}`},
		{"crush", "PreToolUse", "^bash$", `{"tool_name":""}`},
		{"kiro", "PreToolUse", "shell", `{"tool_name":""}`},
		{"windsurf", "PreToolUse", "Bash", `{"tool_name":""}`},
		{"antigravity", "PreToolUse", "run_command", `{"toolCall":{"name":""}}`},
		{"copilot", "PreToolUse", "Bash", `{"tool_name":""}`},
		{"copilot", "preToolUse", "bash", `{"toolName":""}`},
		{"goose", "PreToolUse", "^shell$", `{"matcher_context":""}`},
	} {
		t.Run(tc.target+" "+tc.event, func(t *testing.T) {
			p, err := rawPayload(tc.target, tc.event, tc.matcher, []byte(tc.body))
			if err != nil || p.Fires {
				t.Errorf("matcher %q on an empty value: fires %t, err %v; want no fire", tc.matcher, p.Fires, err)
			}
			for _, open := range []string{"", "*"} {
				// `*` is a regex error, not "any", for these targets.
				if open == "*" && (tc.target == "goose" || tc.target == "crush" || tc.target == "windsurf" || tc.event == "preToolUse" && tc.target == "copilot") {
					continue
				}
				if p, err := rawPayload(tc.target, tc.event, open, []byte(tc.body)); err != nil || !p.Fires {
					t.Errorf("matcher %q on an empty value: fires %t, err %v; want a fire", open, p.Fires, err)
				}
			}
		})
	}
}
