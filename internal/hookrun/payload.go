// Package hookrun runs one hook command the way a target would: with
// that target's payload on stdin, its shell, and its timeout, and reads
// what the target does with the result.
package hookrun

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"
)

// Targets lists the targets Build writes payloads for.
func Targets() []string {
	return []string{"codebuddy", "claude", "codex", "gemini", "trae", "openhands", "goose", "augment", "cursor", "crush", "copilot", "factory", "qoder", "antigravity", "kiro", "windsurf", "cline"}
}

// Supported reports whether Build writes payloads for target.
func Supported(target string) bool { return slices.Contains(Targets(), target) }

// Input is what the caller says the event is about. Raw, when set, is
// the payload itself.
type Input struct {
	Edit   string
	Bash   string
	Prompt string
	// PromptSet says --prompt was passed, so an empty prompt is still
	// a prompt.
	PromptSet bool
	Raw       []byte
}

// HasPrompt reports whether the run supplies a prompt, empty or not.
func (in Input) HasPrompt() bool { return in.PromptSet || in.Prompt != "" }

// Payload is one target's event JSON. Fires is false when the hook's
// matcher does not match what the event reports, so the target would
// not run it; Trigger names that tool or source.
type Payload struct {
	Body    []byte
	Fires   bool
	Trigger string
}

// SessionID is the session_id every payload carries.
const SessionID = "agnostic-ai-hook-run"

const (
	toolUseID = "hook-run-tool-use"
	turnID    = "hook-run-turn"
	agentID   = "hook-run-agent"
)

// vocabulary is what one target calls the events Build writes, and the
// SessionStart sources it documents, in the order a matcher is tried.
type vocabulary struct {
	pre, post, prompt string
	sources           []string
}

// subagentEvents are the subagent-start events Build writes, by target.
// Claude Code's SubagentStart matcher filters on agent_type
// (code.claude.com/docs/en/hooks#subagentstart).
var subagentEvents = map[string]string{"claude": "SubagentStart"}

// subagentTypes are the built-in agents a subagent-start matcher is tried
// against, in order.
var subagentTypes = []string{"general-purpose", "Explore", "Plan"}

var vocabularies = map[string]vocabulary{
	"codebuddy": {"PreToolUse", "PostToolUse", "UserPromptSubmit", []string{"startup", "resume", "clear", "compact"}},
	"claude":    {"PreToolUse", "PostToolUse", "UserPromptSubmit", []string{"startup", "resume", "clear", "compact"}},
	"codex":     {"PreToolUse", "PostToolUse", "UserPromptSubmit", []string{"startup", "resume", "clear", "compact", "fork"}},
	// gemini-cli c6bccb7 packages/core/src/hooks/types.ts SessionStartSource.
	"gemini": {"BeforeTool", "AfterTool", "BeforeAgent", []string{"startup", "resume", "clear"}},
}

// Build writes target's payload for event, from the fields each vendor
// documents: Claude Code (code.claude.com/docs/en/hooks), Codex
// (learn.chatgpt.com/docs/hooks), and Gemini CLI (gemini-cli c6bccb7,
// packages/core/src/hooks/hookEventHandler.ts). tool_response carries
// placeholder values.
func Build(target, event, matcher, root string, in Input) (Payload, error) {
	if !Supported(target) {
		return Payload{}, fmt.Errorf("hook run builds no %s payload", target)
	}
	if target == "qoder" && qoderUndecided(event) != "" {
		return Payload{}, Unbuilt{qoderUndecided(event)}
	}
	if target == "cline" && clineInert(event) != "" {
		return Payload{}, Unbuilt{clineInert(event)}
	}
	if target == "kiro" && kiroUndocumented(event) != "" {
		return Payload{}, Unbuilt{kiroUndocumented(event)}
	}
	if in.Raw != nil {
		return rawPayload(target, event, matcher, in.Raw)
	}
	if build, ok := otherBuilders[target]; ok {
		return build(event, matcher, root, in)
	}
	v := vocabularies[target]
	if err := checkInput(target, event, v.pre, v.post, v.prompt, in); err != nil {
		return Payload{}, err
	}
	doc := map[string]any{
		"session_id":      SessionID,
		"cwd":             root,
		"hook_event_name": event,
	}
	switch target {
	case "claude", "codebuddy":
		doc["transcript_path"] = ""
		doc["permission_mode"] = "default"
	case "codex":
		doc["transcript_path"] = nil
		doc["model"] = ""
	case "gemini":
		doc["transcript_path"] = ""
		doc["timestamp"] = time.Now().UTC().Format(time.RFC3339Nano)
	}
	p := Payload{Fires: true}
	var err error
	switch event {
	case "SessionStart":
		p.Trigger, p.Fires, err = firstMatch(sourceMatcher(target), matcher, v.sources)
		doc["source"] = p.Trigger
	case v.prompt:
		p.Trigger = "prompt"
		doc["prompt"] = in.Prompt
	case subagentEvents[target]:
		p.Trigger, p.Fires, err = firstMatch(matches, matcher, subagentTypes)
		doc["agent_id"] = agentID
		doc["agent_type"] = p.Trigger
	default:
		err = toolCall(doc, &p, target, event == v.post, matcher, root, in)
	}
	if err != nil {
		return Payload{}, err
	}
	if target == "codex" && event != "SessionStart" {
		doc["turn_id"] = turnID
	}
	p.Body, err = json.Marshal(doc)
	return p, err
}

func rawPayload(target, event, matcher string, body []byte) (Payload, error) {
	p := Payload{Body: body, Fires: true, Trigger: "--payload"}
	var doc map[string]any
	_ = json.Unmarshal(body, &doc)
	if target == "goose" {
		// The tool events always carry matcher_context; session and
		// prompt events may leave it out.
		value, err := matchValue(doc, anyEmpty, matcher, gooseToolEvent(event), "matcher_context")
		if err != nil {
			return Payload{}, err
		}
		fires, err := gooseMatches(matcher, value)
		p.Fires, p.Trigger = fires, value
		if p.Trigger == "" {
			p.Trigger = "session"
		}
		return p, err
	}
	if target == "cursor" {
		value := cursorFixedMatchValues[event]
		// An event with a matcher field is always tested, an empty
		// value too, so `^git` never fires on an empty command.
		if field := cursorMatchField(event); field != "" {
			var err error
			if value, err = matchValue(doc, anyEmptyOrStar, matcher, true, field); err != nil {
				return Payload{}, err
			}
		} else if value == "" {
			return p, nil
		}
		fires, err := cursorMatches(matcher, value)
		p.Fires = fires
		if value != "" {
			p.Trigger = value
		}
		return p, err
	}
	if target == "crush" {
		value, err := matchValue(doc, anyEmpty, matcher, true, "tool_name")
		if err != nil {
			return Payload{}, err
		}
		p.Trigger = value
		p.Fires, err = crushMatches(matcher, value)
		return p, err
	}
	if target == "antigravity" {
		return antigravityRawPayload(event, matcher, doc, p)
	}
	if target == "cline" {
		return clineRawPayload(p), nil
	}
	if target == "kiro" {
		return kiroRawPayload(event, matcher, doc, p)
	}
	if target == "windsurf" {
		return windsurfRawPayload(event, matcher, doc, p)
	}
	if target == "copilot" {
		fires, value, err := copilotMatches(event, matcher, doc)
		if err != nil {
			return Payload{}, err
		}
		p.Fires = fires
		if value != "" {
			p.Trigger = value
		}
		return p, nil
	}
	if field, match := eventMatchField(target, event); field != "" {
		unread, trimmed := toolMatcherAny(target, matcher)
		value, err := matchValue(doc, unread, trimmed, true, field)
		if err != nil {
			return Payload{}, err
		}
		if value != "" {
			p.Trigger = value
		}
		p.Fires, err = match(matcher, value)
		return p, err
	}
	if !slices.Contains(claudeIfEvents, event) && event != "BeforeTool" && event != "AfterTool" && event != "PreToolUseResult" {
		return p, nil
	}
	match := toolMatcher(target)
	unread, trimmed := toolMatcherAny(target, matcher)
	tool, err := matchValue(doc, unread, trimmed, true, "tool_name")
	if err != nil {
		return Payload{}, err
	}
	p.Trigger = tool
	if target == "codex" && p.Trigger == "apply_patch" {
		_, p.Fires, err = firstMatch(match, matcher, []string{"apply_patch", "Edit", "Write"})
	} else {
		p.Fires, err = match(matcher, p.Trigger)
	}
	return p, err
}

// matchValue reads the string a matcher tests from a --payload, at the
// field path names. A matcher in unread, the ones the target's own match
// function fires on without reading the value, needs no value. Any
// other matcher needs the field as a string: a field of another type is
// an input mistake, and so is a missing one when the event always
// carries it, since without the value the hook would run unfiltered.
func matchValue(doc map[string]any, unread []string, matcher string, required bool, path ...string) (string, error) {
	var raw any = doc
	set := true
	for _, key := range path {
		obj, ok := raw.(map[string]any)
		if !ok {
			raw, set = nil, false
			break
		}
		raw, set = obj[key]
	}
	value, isString := raw.(string)
	if isString || !set && !required || slices.Contains(unread, matcher) {
		return value, nil
	}
	name := strings.Join(path, ".")
	if !set {
		return "", inputErrorf("--payload has no %s for matcher %q to test", name, matcher)
	}
	return "", inputErrorf("--payload %s is %s, not the string matcher %q tests", name, jsonKind(raw), matcher)
}

// The matchers each match function fires on before it reads the value,
// read from those functions: matches, cursorMatches, antigravityMatches,
// kiroToolMatches and openHandsMatches take "" and "*";
// copilotClaudeMatches takes "**" too; gooseMatches, crushMatches,
// windsurfMatches and copilotRegexMatches take only "". gemini and
// augment trim the matcher first, so toolMatcherAny trims it there.
var (
	anyEmpty       = []string{""}
	anyEmptyOrStar = []string{"", "*"}
	anyCopilot     = []string{"", "*", "**"}
)

// sourceTargets are the targets whose SessionStart matcher tests the
// payload's source, as Build tries it against their documented sources.
var sourceTargets = []string{"claude", "codebuddy", "codex", "gemini", "factory", "qoder"}

// eventMatchField names the field a non-tool event's matcher tests in a
// raw payload, and the target's match function for it:
//   - SessionStart's source, on sourceTargets.
//   - Claude's SubagentStart agent_type, and Codex's on SubagentStart
//     and SubagentStop: "Codex matches SubagentStart and SubagentStop on
//     agent_type" (adapters/codex/hooks_support.go).
//   - Codex's PreCompact and PostCompact trigger.
//   - Trae's Notification notification_type: "Notification matches a
//     notification_type (`idle_prompt`, `permission_prompt`, ...)"
//     (adapters/trae/hooks.go), with Trae's unanchored regex.
//
// Each fires on "" and "*" unread, gemini's and trae's after trimming,
// as toolMatcherAny says.
func eventMatchField(target, event string) (string, matchFunc) {
	switch {
	case event == "SessionStart" && slices.Contains(sourceTargets, target):
		return "source", sourceMatcher(target)
	case event != "" && event == subagentEvents[target],
		target == "codex" && (event == "SubagentStart" || event == "SubagentStop"):
		return "agent_type", matches
	case target == "codex" && (event == "PreCompact" || event == "PostCompact"):
		return "trigger", matches
	case target == "trae" && event == "Notification":
		return "notification_type", unanchoredMatches
	}
	return "", nil
}

// toolMatcherAny is the list of toolMatcher(target), for matcher.
func toolMatcherAny(target, matcher string) ([]string, string) {
	if target == "gemini" || target == "trae" || target == "augment" {
		return anyEmptyOrStar, strings.TrimSpace(matcher)
	}
	return anyEmptyOrStar, matcher
}

// jsonKind names the JSON type of a decoded value.
func jsonKind(v any) string {
	switch v.(type) {
	case nil:
		return "null"
	case bool:
		return "a boolean"
	case float64:
		return "a number"
	case []any:
		return "a list"
	case map[string]any:
		return "an object"
	}
	return "a string"
}

// FlagError is an error about the flags of the run, which holds
// whatever the target.
type FlagError string

func (e FlagError) Error() string { return string(e) }

// InputError is a flag mistake one target shows: the input the run was
// given builds no payload for that target's event. hook run names the
// target in front of it. A payload field that does not decode is one
// too, and keeps its cause.
type InputError struct {
	msg   string
	cause error
}

func (e InputError) Error() string { return e.msg }

func (e InputError) Unwrap() error { return e.cause }

func inputErrorf(format string, args ...any) error {
	return InputError{msg: fmt.Sprintf(format, args...)}
}

// payloadDecodeError marks a payload an evaluator cannot decode as an
// input mistake, keeping the JSON cause. A broken rule stays a plain
// error.
func payloadDecodeError(what string, err error) error {
	return InputError{msg: fmt.Sprintf("read the payload for %s: %v", what, err), cause: err}
}

// inputKinds says which of --edit, --bash and --prompt an event builds
// from.
type inputKinds struct{ edit, bash, prompt bool }

// rejectUnused refuses an input the event does not take, so every
// target treats a stray --edit, --bash or --prompt the same way rather
// than some ignoring it.
func rejectUnused(event string, in Input, takes inputKinds) error {
	switch {
	case in.Edit != "" && !takes.edit:
		return inputErrorf("--edit does not build %s", event)
	case in.Bash != "" && !takes.bash:
		return inputErrorf("--bash does not build %s", event)
	case in.HasPrompt() && !takes.prompt:
		return inputErrorf("--prompt does not build %s", event)
	}
	return nil
}

// checkInput rejects an input the event has no builder for. pre and post
// are the target's tool events and prompt its prompt event, "" when it
// has none.
func checkInput(target, event, pre, post, prompt string, in Input) error {
	isTool := event == pre || event == post
	switch {
	case !isTool && event != "SessionStart" && event != subagentEvents[target] && (prompt == "" || event != prompt):
		return inputErrorf("hook run builds no %s %s payload; pass --payload <file>", target, event)
	case !isTool && (in.Edit != "" || in.Bash != ""):
		return inputErrorf("--edit and --bash build tool events, not %s", event)
	case in.HasPrompt() && prompt == "":
		return inputErrorf("%s has no prompt event; --prompt does not apply", target)
	case in.HasPrompt() && event != prompt:
		return inputErrorf("--prompt builds %s, not %s", prompt, event)
	case isTool && in.Edit == "" && in.Bash == "":
		return FlagError(event + " needs --edit <path>, --bash <command>, or --payload <file>")
	case in.Edit != "" && in.Bash != "":
		return FlagError("--edit and --bash are mutually exclusive")
	}
	return nil
}

type matchFunc func(matcher, value string) (bool, error)

func toolCall(doc map[string]any, p *Payload, target string, post bool, matcher, root string, in Input) error {
	match := toolMatcher(target)
	file := in.Edit
	if !filepath.IsAbs(file) {
		file = filepath.Join(root, file)
	}
	var input, response map[string]any
	var err error
	switch {
	case in.Bash != "" && target == "gemini":
		p.Trigger = "run_shell_command"
		p.Fires, err = match(matcher, p.Trigger)
		input = map[string]any{"command": in.Bash}
		response = map[string]any{"llmContent": "", "returnDisplay": ""}
	case in.Bash != "":
		p.Trigger = "Bash"
		p.Fires, err = match(matcher, "Bash")
		input = map[string]any{"command": in.Bash}
		response = map[string]any{"stdout": "", "stderr": "", "interrupted": false}
	case target == "claude" || target == "codebuddy":
		p.Trigger, p.Fires, err = firstMatch(match, matcher, []string{"Write", "Edit", "MultiEdit"})
		input = map[string]any{"file_path": file}
		switch p.Trigger {
		case "Write":
			input["content"] = ""
		case "Edit":
			input["old_string"], input["new_string"] = "", ""
		case "MultiEdit":
			input["edits"] = []any{}
		}
		response = map[string]any{"filePath": file, "success": true}
	case target == "gemini":
		// EDIT_TOOL_NAMES in packages/core/src/tools/tool-names.ts.
		p.Trigger, p.Fires, err = firstMatch(match, matcher, []string{"write_file", "replace"})
		input = map[string]any{"file_path": file}
		if p.Trigger == "write_file" {
			input["content"] = ""
		} else {
			input["old_string"], input["new_string"] = "", ""
		}
		response = map[string]any{"llmContent": "", "returnDisplay": ""}
	default:
		// Codex reports every edit as apply_patch and takes Edit and
		// Write as matcher aliases for it.
		p.Trigger = "apply_patch"
		_, p.Fires, err = firstMatch(match, matcher, []string{"apply_patch", "Edit", "Write"})
		input = map[string]any{"command": patch(root, in.Edit)}
		response = map[string]any{}
	}
	if err != nil {
		return err
	}
	doc["tool_name"] = p.Trigger
	doc["tool_input"] = input
	if target != "gemini" {
		doc["tool_use_id"] = toolUseID
	}
	if post {
		doc["tool_response"] = response
	}
	return nil
}

// patch adds a file that does not exist yet and updates one that does.
func patch(root, path string) string {
	abs := path
	if !filepath.IsAbs(abs) {
		abs = filepath.Join(root, abs)
	}
	header := "*** Add File: "
	if _, err := os.Stat(abs); err == nil {
		header = "*** Update File: "
	}
	if rel, err := filepath.Rel(root, abs); err == nil && !strings.HasPrefix(rel, "..") {
		path = rel
	}
	return "*** Begin Patch\n" + header + filepath.ToSlash(path) + "\n+\n*** End Patch\n"
}

// firstMatch returns the first candidate matcher matches, or the first
// candidate and false when it matches none.
func firstMatch(match matchFunc, matcher string, candidates []string) (string, bool, error) {
	for _, c := range candidates {
		ok, err := match(matcher, c)
		if err != nil || ok {
			return c, ok, err
		}
	}
	return candidates[0], false, nil
}

// Matches reports whether a Claude-style matcher fires for a tool name.
func Matches(matcher, value string) (bool, error) { return matches(matcher, value) }

var exactMatcher = regexp.MustCompile(`^[A-Za-z0-9_\-, |]+$`)

// matches follows Claude Code's matcher rules, which Codex shares: empty
// or `*` matches everything; letters, digits, `_`, `-`, spaces, `,`, and
// `|` list exact names separated by `|` or `,`; anything else is a
// regular expression.
func matches(matcher, value string) (bool, error) {
	if matcher == "" || matcher == "*" {
		return true, nil
	}
	if exactMatcher.MatchString(matcher) {
		names := strings.FieldsFunc(matcher, func(r rune) bool { return r == '|' || r == ',' })
		return slices.ContainsFunc(names, func(n string) bool { return strings.TrimSpace(n) == value }), nil
	}
	re, err := regexp.Compile(matcher)
	if err != nil {
		return false, errors.Join(fmt.Errorf("matcher %q", matcher), err)
	}
	return re.MatchString(value), nil
}

func toolMatcher(target string) matchFunc {
	switch target {
	case "gemini", "trae":
		return geminiToolMatches
	case "augment":
		return augmentToolMatches
	case "openhands":
		return func(matcher, value string) (bool, error) { return openHandsMatches(matcher, value) }
	}
	return matches
}

func sourceMatcher(target string) matchFunc {
	if target == "gemini" {
		return geminiSourceMatches
	}
	return matches
}

// geminiToolMatches follows gemini-cli c6bccb7 hookPlanner.ts: the
// trimmed matcher is an unanchored regular expression, and one that does
// not compile is compared as a literal name.
func geminiToolMatches(matcher, value string) (bool, error) {
	matcher = strings.TrimSpace(matcher)
	if matcher == "" || matcher == "*" {
		return true, nil
	}
	re, err := regexp.Compile(matcher)
	if err != nil {
		return matcher == value, nil
	}
	return re.MatchString(value), nil
}

// geminiSourceMatches compares a lifecycle source exactly.
func geminiSourceMatches(matcher, value string) (bool, error) {
	matcher = strings.TrimSpace(matcher)
	return matcher == "" || matcher == "*" || matcher == value, nil
}
