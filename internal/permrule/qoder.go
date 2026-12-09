package permrule

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
)

// qoderPrimaryArgTools are the tools whose primary argument Qoder
// documents: "Bash's `command`, file tools' `file_path`".
var qoderPrimaryArgTools = []string{"Bash", "Read", "Write", "Edit"}

// IfRuns reports whether target runs a handler whose `if` is rule for
// the event in body: Qoder by its own rules, Claude Code by its
// permission rules.
func IfRuns(target, rule, event string, body []byte, root string) (bool, error) {
	if target == "qoder" {
		return QoderIfRuns(rule, event, body)
	}
	return ClaudeIfRuns(rule, event, body, root)
}

// QoderIfRuns reports whether Qoder fires a handler whose `if` is rule,
// `ToolName` or `ToolName(arg_pattern)`, for the tool call in body. The
// glob's `*` spans `/`, since the guide's `Edit(*.ts)` matches an
// absolute file_path. PreToolUse and PostToolUse document tool_name, so
// a payload of theirs without one is an input mistake; on another event
// a call with no tool name matches no rule.
func QoderIfRuns(rule, event string, body []byte) (bool, error) {
	rule = strings.TrimSpace(rule)
	if rule == "" {
		return true, nil
	}
	var call ifCall
	if event == "PreToolUse" || event == "PostToolUse" {
		if err := call.decode(body, rule); err != nil {
			return false, err
		}
	} else {
		var loose struct {
			ToolName  string         `json:"tool_name"`
			ToolInput map[string]any `json:"tool_input"`
		}
		if err := json.Unmarshal(body, &loose); err != nil {
			return false, payloadDecodeError("if", err)
		}
		call = ifCall(loose)
	}
	if call.ToolName == "" {
		return false, nil
	}
	parsed, valid := Parse(rule)
	if !valid {
		return false, fmt.Errorf("if %q: missing closing parenthesis", rule)
	}
	if ok, err := Matches(parsed.Tool(), call.ToolName); err != nil || !ok {
		return false, err
	}
	if !parsed.Scoped() {
		return true, nil
	}
	field := "file_path"
	if call.ToolName == "Bash" {
		field = "command"
	}
	// Bash's command and the file tools' file_path are documented, so a
	// call that leaves one out or sends another type is an input
	// mistake. Another tool's primary argument is not documented.
	_, set := call.ToolInput[field]
	if set || slices.Contains(qoderPrimaryArgTools, call.ToolName) {
		arg, err := ifInput(call.ToolInput, rule, field)
		if err != nil {
			return false, err
		}
		return globMatch(parsed.Pattern(), arg), nil
	}
	return false, Unbuilt{Reason: fmt.Sprintf("Qoder documents no primary argument for %s, which if %q tests", call.ToolName, rule)}
}
