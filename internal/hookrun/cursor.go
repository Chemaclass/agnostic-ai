package hookrun

import (
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"
)

// Source: cursor.com/docs/hooks (rechecked 2026-10-03). Project hooks run
// from the project root; exit 2 blocks; another failure fails open unless
// failClosed is set; a permission hook blocks on invalid JSON or a reply
// that does not match its schema at exit 0.
// The shell that runs a command string and the default timeout ("platform
// default") are not documented, so hook run assumes them.

// ContractDocs is the page a target's assumptions cite, "" for a target
// hook run assumes nothing for.
func ContractDocs(target string) string {
	// Crush's contract is read from source; only the Go programs it
	// carries and hook run does not are assumed, at run time.
	if target == "crush" {
		return crushSource
	}
	return assumedContracts[target].docs
}

// assumedContract is a target whose docs leave out part of how it runs a
// hook command. cwdReason and timeoutReason are why its working directory
// and default timeout are assumed too, "" when the docs give them. assume,
// when set, replaces the shared rules for a target with its own.
type assumedContract struct {
	name, docs, cwdReason, timeoutReason string
	assume                               func(goos string, h Handler) ([]Assumption, string)
}

var assumedContracts = map[string]assumedContract{
	"cursor":      {name: "Cursor", docs: "https://cursor.com/docs/hooks", timeoutReason: "Cursor documents its default timeout as \"platform default\"; set timeout in the spec"},
	"copilot":     {name: "Copilot", docs: copilotDocs, assume: copilotAssumptions},
	"factory":     {name: "Factory", docs: factoryDocs, cwdReason: "Factory runs hooks from \"Droid's current working directory, which can differ from your repository root\""},
	"qoder":       {name: "Qoder", docs: qoderDocs, assume: qoderAssumptions},
	"antigravity": {name: "Antigravity", docs: antigravityDocs, cwdReason: "Antigravity does not document the directory a hook command runs in"},
	"cline":       {name: "Cline", docs: clineSource, assume: clineAssumptions},
	"kiro":        {name: "Kiro", docs: kiroDocs, assume: kiroAssumptions},
	"windsurf":    {name: "Devin CLI", docs: windsurfDocs, cwdReason: "Devin CLI does not document the directory a hook command runs in", timeoutReason: "Devin CLI documents no default timeout; set timeout in the spec"},
}

// cursorAssumedTimeout is the default hook run uses when a Cursor hook
// sets no timeout: 30 seconds, the shortest default among the targets
// that document one.
const cursorAssumedTimeout = 30 * time.Second

// cursorPermissionEvents return a permission decision; invalid JSON at
// exit 0 blocks them.
var cursorPermissionEvents = []string{"beforeShellExecution", "beforeMCPExecution", "beforeReadFile", "beforeTabFileRead", "subagentStart", "preToolUse"}

// cursorFixedMatchValues are the events whose matcher Cursor tests
// against a fixed name.
var cursorFixedMatchValues = map[string]string{
	"beforeReadFile": "Read", "afterFileEdit": "Write", "beforeTabFileRead": "TabRead", "afterTabFileEdit": "TabWrite",
	"beforeSubmitPrompt": "UserPromptSubmit", "stop": "Stop", "afterAgentResponse": "AgentResponse", "afterAgentThought": "AgentThought",
}

// cursorMatchValue is what a Cursor matcher is tested against in doc:
// the command for the shell events, the tool name for the tool events,
// the subagent type for the subagent events, and a fixed name for the
// rest. It is "" for an event Cursor names no matcher value for.
func cursorMatchValue(event string, doc map[string]any) string {
	field := cursorMatchField(event)
	if field == "" {
		return cursorFixedMatchValues[event]
	}
	value, _ := doc[field].(string)
	return value
}

// cursorMatchField is the payload field a Cursor matcher tests for
// event, "" for an event matched against a fixed name or nothing.
func cursorMatchField(event string) string {
	switch event {
	case "beforeShellExecution", "afterShellExecution":
		return "command"
	case "preToolUse", "postToolUse", "postToolUseFailure":
		return "tool_name"
	case "subagentStart", "subagentStop":
		return "subagent_type"
	}
	return ""
}

// FireAndForget reports whether target starts the hooks of event without
// waiting for their result. Cursor documents sessionStart and sessionEnd
// as fire-and-forget, and Copilot notification: "Fire-and-forget: never
// blocks the session". Cline waits only on its tool events.
func FireAndForget(target, event string) bool {
	switch target {
	case "cursor":
		return event == "sessionStart" || event == "sessionEnd"
	case "copilot":
		return copilotEvent(event) == "notification"
	case "cline":
		return !slices.Contains(clineBlockingEvents, event)
	}
	return false
}

// cursorMatches treats the matcher as an unanchored regular expression,
// and empty or `*` as everything.
func cursorMatches(matcher, value string) (bool, error) {
	if matcher == "" || matcher == "*" {
		return true, nil
	}
	re, err := regexp.Compile(matcher)
	if err != nil {
		return false, errors.Join(fmt.Errorf("matcher %q", matcher), err)
	}
	return re.MatchString(value), nil
}

// cursorTakes says which of --edit, --bash and --prompt event builds
// from. An event hook run builds no payload for takes all, so its own
// error names it.
func cursorTakes(event string) inputKinds {
	switch event {
	case "beforeShellExecution", "afterShellExecution":
		return inputKinds{false, true, false}
	case "preToolUse", "postToolUse":
		return inputKinds{true, true, false}
	case "afterFileEdit":
		return inputKinds{true, false, false}
	case "beforeSubmitPrompt":
		return inputKinds{false, false, true}
	case "sessionStart":
		return inputKinds{false, false, false}
	}
	return inputKinds{true, true, true}
}

// buildCursor writes Cursor's payload: the common fields every hook
// gets, plus the event's own. The Write tool's input is undocumented, so
// --edit builds only afterFileEdit.
func buildCursor(event, matcher, root string, in Input) (Payload, error) {
	doc := map[string]any{
		"conversation_id": SessionID, "generation_id": turnID, "model": "", "hook_event_name": event,
		"cursor_version": "", "workspace_roots": []string{root}, "user_email": nil, "transcript_path": nil,
	}
	p := Payload{}
	if err := rejectUnused(event, in, cursorTakes(event)); err != nil {
		return Payload{}, err
	}
	switch event {
	case "beforeShellExecution", "afterShellExecution":
		if in.Bash == "" {
			return Payload{}, inputErrorf("%s needs --bash <command> or --payload <file>", event)
		}
		doc["command"], doc["sandbox"] = in.Bash, false
		if event == "beforeShellExecution" {
			doc["cwd"] = root
		} else {
			doc["output"], doc["duration"] = "", 0
		}
		p.Trigger = in.Bash
	case "preToolUse", "postToolUse":
		if in.Edit != "" {
			return Payload{}, Unbuilt{Reason: "Cursor documents no tool_input for its Write tool; pass --payload <file>"}
		}
		if in.Bash == "" {
			return Payload{}, inputErrorf("%s needs --bash <command> or --payload <file>", event)
		}
		doc["tool_name"], doc["tool_use_id"], doc["cwd"] = "Shell", toolUseID, root
		doc["tool_input"] = map[string]any{"command": in.Bash, "working_directory": root}
		if event == "postToolUse" {
			doc["tool_output"], doc["duration"] = "", 0
		}
		p.Trigger = "Shell"
	case "afterFileEdit":
		if in.Edit == "" {
			return Payload{}, inputErrorf("%s needs --edit <path> or --payload <file>", event)
		}
		doc["file_path"] = absPath(root, in.Edit)
		doc["edits"] = []any{map[string]any{"old_string": "", "new_string": ""}}
		p.Trigger = "Write"
	case "beforeSubmitPrompt":
		if !in.HasPrompt() {
			return Payload{}, inputErrorf("%s needs --prompt <text> or --payload <file>", event)
		}
		doc["prompt"], doc["attachments"] = in.Prompt, []any{}
		p.Trigger = "prompt"
	case "sessionStart":
		doc["session_id"], doc["is_background_agent"], doc["composer_mode"] = SessionID, false, "agent"
		p.Trigger = "session"
	default:
		return Payload{}, inputErrorf("hook run builds no cursor %s payload; pass --payload <file>", event)
	}
	if event != "sessionStart" {
		fires, err := cursorMatches(matcher, cursorMatchValue(event, doc))
		if err != nil {
			return Payload{}, err
		}
		p.Fires = fires
	} else {
		p.Fires = true
	}
	return marshal(p, doc)
}

// decideCursor follows the exit code rules: exit 2 blocks, and a crash,
// timeout, other exit, or no output fails open unless failClosed is set.
// At exit 0 a permission hook blocks on output that is not a JSON reply
// or names a permission outside allow, deny, and ask, and on
// `permission: "deny"`. `ask` blocks until the user answers, except on
// preToolUse, which does not enforce it. beforeSubmitPrompt blocks on
// `continue: false`.
func decideCursor(event string, h Handler, r Result) Decision {
	permission := slices.Contains(cursorPermissionEvents, event)
	canBlock := permission || event == "beforeSubmitPrompt"
	failed := Error
	if h.FailClosed && canBlock {
		failed = Block
	}
	switch {
	case r.TimedOut && failed == Block:
		return Block
	case r.TimedOut:
		return Timeout
	case r.StartErr != nil:
		return failed
	case r.Exit == 2 && canBlock:
		return Block
	case r.Exit != 0:
		return failed
	}
	var reply struct {
		Permission *string `json:"permission"`
		Continue   *bool   `json:"continue"`
	}
	out := strings.TrimSpace(r.Stdout)
	if out == "" {
		if canBlock {
			return failed
		}
		return Allow
	}
	valid := strings.HasPrefix(out, "{") && json.Unmarshal([]byte(out), &reply) == nil && cursorReplyFieldsValid(event, out)
	decided := ""
	if valid && reply.Permission != nil {
		decided = *reply.Permission
		valid = slices.Contains([]string{"allow", "deny", "ask"}, decided)
	}
	switch {
	case permission && !valid:
		return Block
	case permission && decided == "deny":
		return Block
	case permission && CursorAsks(event, r):
		return Block
	case event == "beforeSubmitPrompt" && valid && reply.Continue != nil && !*reply.Continue:
		return Block
	}
	return Allow
}

// cursorReplyFieldsValid reports whether a reply's documented optional
// fields have their documented types: string messages, and an object
// `updated_input` on preToolUse. Fields the page does not list are left
// alone.
func cursorReplyFieldsValid(event, out string) bool {
	var reply map[string]json.RawMessage
	if json.Unmarshal([]byte(out), &reply) != nil {
		return false
	}
	for _, key := range []string{"user_message", "agent_message"} {
		// A null decodes into a string without error, so require one.
		var text any
		if raw, present := reply[key]; present {
			if json.Unmarshal(raw, &text) != nil {
				return false
			}
			if _, ok := text.(string); !ok {
				return false
			}
		}
	}
	if raw, present := reply["updated_input"]; present && event == "preToolUse" {
		var input map[string]any
		if json.Unmarshal(raw, &input) != nil || input == nil {
			return false
		}
	}
	return true
}

// CursorAsks reports whether a permission hook replied `ask`, which
// Cursor enforces by asking the user, except on preToolUse.
func CursorAsks(event string, r Result) bool {
	var reply struct {
		Permission string `json:"permission"`
	}
	out := strings.TrimSpace(r.Stdout)
	return event != "preToolUse" && slices.Contains(cursorPermissionEvents, event) && r.Exit == 0 && !r.TimedOut &&
		json.Unmarshal([]byte(out), &reply) == nil && reply.Permission == "ask"
}

// cursorEntry is one handler in Cursor's hooks.json.
type cursorEntry struct {
	Type       string  `json:"type"`
	Command    string  `json:"command"`
	Matcher    string  `json:"matcher"`
	Timeout    float64 `json:"timeout"`
	FailClosed bool    `json:"failClosed"`
}

type cursorDoc struct {
	Hooks map[string][]cursorEntry `json:"hooks"`
}

// CursorHandlers reads the command handlers for event out of a Cursor
// hooks file, leaving out the entry whose command is skip.
func CursorHandlers(body []byte, event, skip string) ([]Handler, error) {
	if len(body) == 0 {
		return nil, nil
	}
	var doc cursorDoc
	if err := json.Unmarshal(body, &doc); err != nil {
		return nil, err
	}
	var out []Handler
	for _, e := range doc.Hooks[event] {
		if (e.Type != "" && e.Type != "command") || e.Command == skip {
			continue
		}
		out = append(out, Handler{Command: e.Command, Timeout: time.Duration(e.Timeout * float64(time.Second)), FailClosed: e.FailClosed})
	}
	return out, nil
}

// cursorDrift names each handler the synced Cursor hooks file does not
// run as the spec says: the command, the matcher, the timeout, and
// failClosed.
func cursorDrift(body []byte, event, matcher string, handlers []Handler) ([]HandlerDrift, error) {
	var doc cursorDoc
	if err := json.Unmarshal(body, &doc); err != nil {
		return nil, err
	}
	var drift []HandlerDrift
	for _, h := range handlers {
		reason := fmt.Sprintf("has no %s command %q", event, h.Command)
		for _, e := range doc.Hooks[event] {
			if e.Command != h.Command || (e.Type != "" && e.Type != "command") {
				continue
			}
			got := time.Duration(e.Timeout * float64(time.Second))
			switch {
			case e.Matcher != matcher:
				reason = fmt.Sprintf("runs %q with matcher %q, not %q", h.Command, e.Matcher, matcher)
			case got != h.Timeout:
				reason = fmt.Sprintf("runs %q with timeout %s, not %s", h.Command, got, h.Timeout)
			case e.FailClosed != h.FailClosed:
				reason = fmt.Sprintf("runs %q with failClosed %t, not %t", h.Command, e.FailClosed, h.FailClosed)
			default:
				reason = ""
			}
			if reason == "" {
				break
			}
		}
		if reason != "" {
			drift = append(drift, HandlerDrift{Handler: h, Reason: reason})
		}
	}
	return drift, nil
}

// Assumption records an undocumented contract or a local execution limit.
type Assumption struct {
	Item   string `json:"item"`
	Value  string `json:"value"`
	Reason string `json:"reason"`
}

// shellSyntax is every character outside single quotes that a POSIX
// shell, or one of its common extensions, may read differently from a
// plain word.
const shellSyntax = "|&;<>()$`\\\"*?[]#~{}!\n"

// ShellNeutral reports whether command means the same to any POSIX
// shell: plain words, such as a script path and its arguments, and
// single-quoted words with no quote inside, as sync writes exec-form
// args.
func ShellNeutral(command string) bool {
	if strings.TrimSpace(command) == "" {
		return false
	}
	quoted := false
	for _, r := range command {
		switch {
		case r == '\'':
			quoted = !quoted
		case !quoted && strings.ContainsRune(shellSyntax, r):
			return false
		}
	}
	return !quoted
}

// Assumptions reports local execution assumptions or why a handler cannot run.
func Assumptions(target, goos string, h Handler) ([]Assumption, string) {
	c, ok := assumedContracts[target]
	if !ok {
		return nil, ""
	}
	if c.assume != nil {
		return c.assume(goos, h)
	}
	if goos == "windows" {
		if target == "factory" {
			return nil, "hook run does not implement Factory hook execution on Windows"
		}
		return nil, c.name + " does not document how it runs a hook command on Windows"
	}
	command := h.Command
	if target == "factory" {
		command = expandRootVar(command, factoryRootVar, "root")
	}
	if !ShellNeutral(command) {
		if target == "factory" {
			return nil, "hook run cannot simulate this Factory shell command; use a script path"
		}
		return nil, c.name + " does not document its shell; use a script path"
	}
	shellReason := c.name + " does not document the shell that runs a hook command"
	if target == "factory" {
		shellReason = "Factory documents /bin/sh -c outside per-command sandboxing; hook run retains a limited shell simulation"
	}
	out := []Assumption{{Item: "shell", Value: "sh -c", Reason: shellReason}}
	if c.cwdReason != "" {
		out = append(out, Assumption{Item: "working directory", Value: "project root", Reason: c.cwdReason})
	}
	if h.Timeout <= 0 && c.timeoutReason != "" {
		out = append(out, Assumption{Item: "timeout", Value: DefaultTimeout(target, "").String(), Reason: c.timeoutReason})
	}
	return out, ""
}

var cursorRules = targetRules{
	name:    "cursor",
	payload: payloadRules{build: buildCursor, raw: cursorRawPayload},
	runtime: runtimeRules{
		timeout: cursorAssumedTimeout,
		argv:    shArgv,
	},
}
