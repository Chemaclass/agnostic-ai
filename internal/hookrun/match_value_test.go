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

// Goose tool events always carry matcher_context, so a payload without
// one is an input mistake there; a session event builds without it.
func TestBuild_GooseNeedsMatcherContextOnToolEventsOnly(t *testing.T) {
	for _, event := range []string{"BeforeShellExecution", "AfterShellExecution", "BeforeReadFile", "AfterFileEdit", "PreToolUse", "PostToolUse"} {
		_, err := rawPayload("goose", event, "^git", []byte(`{}`))
		var input InputError
		if !errors.As(err, &input) || !strings.Contains(err.Error(), "matcher_context") {
			t.Errorf("%s: err = %v, want an input error naming matcher_context", event, err)
		}
	}
	for _, event := range []string{"SessionStart", "UserPromptSubmit"} {
		if _, err := rawPayload("goose", event, "^git", []byte(`{}`)); err != nil {
			t.Errorf("%s: %v", event, err)
		}
	}
}

// Each target's own rule says which matcher tests nothing: Copilot's
// Claude-format matcher takes ** for every tool, so a payload without
// tool_name still builds and fires, while its camelCase regex matcher
// reads ** as a pattern that does not compile.
func TestBuild_UnconditionalMatcherFollowsTheTargetsRule(t *testing.T) {
	for _, event := range []string{"PreToolUse", "PermissionRequest"} {
		p, err := rawPayload("copilot", event, "**", []byte(`{}`))
		if err != nil || !p.Fires {
			t.Errorf("copilot %s **: fires %t, err %v; want a fire", event, p.Fires, err)
		}
	}
	if _, err := rawPayload("copilot", "preToolUse", "**", []byte(`{}`)); err == nil {
		t.Error("copilot preToolUse ** with no toolName: want an error, the regex matcher cannot compile **")
	}
	if _, err := rawPayload("crush", "PreToolUse", "*", []byte(`{}`)); err == nil {
		t.Error("crush * with no tool_name: want an error, Crush reads * as a regex")
	}
}

// A selective pattern needs its field even when it happens to match an
// empty value: only the matchers a target fires on unread skip it.
func TestBuild_SelectivePatternNeedsItsField(t *testing.T) {
	for _, tc := range []struct{ target, event, matcher string }{
		{"cursor", "beforeShellExecution", "^[^;]*$"},
		{"claude", "PreToolUse", ".*"},
		{"copilot", "PreToolUse", "^[^;]*$"},
		{"goose", "BeforeShellExecution", "^[^;]*$"},
	} {
		_, err := rawPayload(tc.target, tc.event, tc.matcher, []byte(`{}`))
		if _, ok := errors.AsType[InputError](err); !ok {
			t.Errorf("%s %s %q with {}: err = %v, want an input error", tc.target, tc.event, tc.matcher, err)
		}
	}
	if p, err := rawPayload("gemini", "BeforeTool", " * ", []byte(`{}`)); err != nil || !p.Fires {
		t.Errorf("gemini trims its matcher, so \" * \" fires unread: fires %t, err %v", p.Fires, err)
	}
}

// A raw SessionStart or SubagentStart payload is tested against the
// matcher like a built one: a mismatch skips the handler, and a missing
// or malformed field is an input mistake for a selective matcher.
func TestBuild_RawPayloadTestsTheSessionSourceAndSubagentType(t *testing.T) {
	for _, target := range []string{"claude", "codebuddy", "codex", "gemini", "factory", "qoder"} {
		p, err := rawPayload(target, "SessionStart", "compact", []byte(`{"source":"startup"}`))
		if err != nil || p.Fires {
			t.Errorf("%s compact on startup: fires %t, err %v, want skipped", target, p.Fires, err)
		}
		if p, err := rawPayload(target, "SessionStart", "compact", []byte(`{"source":"compact"}`)); err != nil || !p.Fires || p.Trigger != "compact" {
			t.Errorf("%s compact on compact: %+v, err %v, want fired", target, p, err)
		}
		for _, body := range []string{`{}`, `{"source":1}`} {
			if _, err := rawPayload(target, "SessionStart", "compact", []byte(body)); !isInputError(err) {
				t.Errorf("%s compact on %s: err = %v, want an input error", target, body, err)
			}
		}
		if p, err := rawPayload(target, "SessionStart", "*", []byte(`{}`)); err != nil || !p.Fires {
			t.Errorf("%s * on {}: fires %t, err %v, want fired", target, p.Fires, err)
		}
	}
	if p, err := rawPayload("claude", "SubagentStart", "Plan", []byte(`{"agent_type":"Explore"}`)); err != nil || p.Fires {
		t.Errorf("Plan on Explore: fires %t, err %v, want skipped", p.Fires, err)
	}
	if _, err := rawPayload("claude", "SubagentStart", "Plan", []byte(`{}`)); !isInputError(err) {
		t.Errorf("Plan on {}: err = %v, want an input error", err)
	}
}

func isInputError(err error) bool {
	_, ok := errors.AsType[InputError](err)
	return ok
}

// Trae's Notification matcher tests notification_type, and Codex's
// subagent events test agent_type, in a raw payload too.
func TestBuild_RawPayloadTestsEachDocumentedEventField(t *testing.T) {
	for _, tc := range []struct{ target, event, matcher, field, miss, hit string }{
		{"trae", "Notification", "permission_prompt", "notification_type", "idle_prompt", "permission_prompt"},
		{"codex", "SubagentStart", "reviewer", "agent_type", "Explore", "reviewer"},
		{"codex", "SubagentStop", "reviewer", "agent_type", "Explore", "reviewer"},
	} {
		if p, err := rawPayload(tc.target, tc.event, tc.matcher, []byte(`{"`+tc.field+`":"`+tc.miss+`"}`)); err != nil || p.Fires {
			t.Errorf("%s %s on %s: fires %t, err %v, want skipped", tc.target, tc.event, tc.miss, p.Fires, err)
		}
		if p, err := rawPayload(tc.target, tc.event, tc.matcher, []byte(`{"`+tc.field+`":"`+tc.hit+`"}`)); err != nil || !p.Fires {
			t.Errorf("%s %s on %s: fires %t, err %v, want fired", tc.target, tc.event, tc.hit, p.Fires, err)
		}
		if _, err := rawPayload(tc.target, tc.event, tc.matcher, []byte(`{"`+tc.field+`":true}`)); !isInputError(err) {
			t.Errorf("%s %s with a boolean %s: err = %v, want an input error", tc.target, tc.event, tc.field, err)
		}
	}
}
