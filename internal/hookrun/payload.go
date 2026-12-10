// Package hookrun runs one hook command the way a target would: with
// that target's payload on stdin, its shell, and its timeout, and reads
// what the target does with the result.
package hookrun

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/chemaclass/agnostic-ai/internal/filealias"
	"github.com/chemaclass/agnostic-ai/internal/permrule"
)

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

type payloadRules struct {
	build       builder
	unbuilt     func(string) string
	raw         rawPayloadMatcher
	rawFields   map[string]rawMatchField
	toolMatch   matchFunc
	trimMatcher bool
	toolAliases map[string][]string
	vocabulary  vocabulary
	prepare     func(map[string]any, string)
	tools       payloadToolRules
}

type rawPayloadMatcher func(event, matcher string, doc map[string]any, p Payload) (Payload, error)

type rawMatchField struct {
	name  string
	match matchFunc
}

// vocabulary holds the documented events and the order in which matchers try session sources.
type vocabulary struct {
	pre, post, prompt, subagent string
	sources                     []string
}

// subagentTypes are the built-in agents a subagent-start matcher is tried against, in order.
var subagentTypes = []string{"general-purpose", "Explore", "Plan"}

// Build writes target's payload for event, from the fields each vendor
// documents: Claude Code (code.claude.com/docs/en/hooks), Codex
// (learn.chatgpt.com/docs/hooks), and Gemini CLI (gemini-cli c6bccb7,
// packages/core/src/hooks/hookEventHandler.ts). tool_response carries
// placeholder values.
func Build(target, event, matcher, root string, in Input) (Payload, error) {
	if !Supported(target) {
		return Payload{}, fmt.Errorf("hook run builds no %s payload", target)
	}
	rules := rulesFor(target).payload
	if rules.unbuilt != nil {
		if reason := rules.unbuilt(event); reason != "" {
			return Payload{}, Unbuilt{Reason: reason}
		}
	}
	if in.Raw != nil {
		return rules.rawPayload(event, matcher, in.Raw)
	}
	if rules.build != nil {
		return rules.build(event, matcher, root, in)
	}
	v := rules.vocabulary
	if err := checkInputForEvents(target, event, v.pre, v.post, v.prompt, v.subagent, in); err != nil {
		return Payload{}, err
	}
	doc := map[string]any{
		"session_id":      SessionID,
		"cwd":             root,
		"hook_event_name": event,
	}
	if rules.prepare != nil {
		rules.prepare(doc, event)
	}
	p := Payload{Fires: true}
	var err error
	switch event {
	case "SessionStart":
		p.Trigger, p.Fires, err = firstMatch(rules.rawFields[event].matcher(), matcher, v.sources)
		doc["source"] = p.Trigger
	case v.prompt:
		p.Trigger = "prompt"
		doc["prompt"] = in.Prompt
	case v.subagent:
		p.Trigger, p.Fires, err = firstMatch(Matches, matcher, subagentTypes)
		doc["agent_id"] = agentID
		doc["agent_type"] = p.Trigger
	default:
		err = rules.tools.call(doc, &p, rules.toolMatcher(), event == v.post, matcher, root, in)
	}
	if err != nil {
		return Payload{}, err
	}
	return marshal(p, doc)
}

func prepareClaudePayload(doc map[string]any, _ string) {
	doc["transcript_path"] = ""
	doc["permission_mode"] = "default"
}

func prepareCodexPayload(doc map[string]any, event string) {
	doc["transcript_path"] = nil
	doc["model"] = ""
	if event != "SessionStart" {
		doc["turn_id"] = turnID
	}
}

func prepareGeminiPayload(doc map[string]any, _ string) {
	doc["transcript_path"] = ""
	doc["timestamp"] = time.Now().UTC().Format(time.RFC3339Nano)
}

func rawPayload(target, event, matcher string, body []byte) (Payload, error) {
	return rulesFor(target).payload.rawPayload(event, matcher, body)
}

func (rules payloadRules) rawPayload(event, matcher string, body []byte) (Payload, error) {
	p := Payload{Body: body, Fires: true, Trigger: "--payload"}
	var doc map[string]any
	_ = json.Unmarshal(body, &doc)
	if rules.raw != nil {
		return rules.raw(event, matcher, doc, p)
	}
	trimmed := matcher
	if rules.trimMatcher {
		trimmed = strings.TrimSpace(trimmed)
	}
	if field, ok := rules.rawFields[event]; ok {
		value, err := matchValue(doc, anyEmptyOrStar, trimmed, true, field.name)
		if err != nil {
			return Payload{}, err
		}
		if value != "" {
			p.Trigger = value
		}
		p.Fires, err = field.matcher()(matcher, value)
		return p, err
	}
	if !permrule.ClaudeEvent(event) && event != "BeforeTool" && event != "AfterTool" && event != "PreToolUseResult" {
		return p, nil
	}
	match := rules.toolMatcher()
	tool, err := matchValue(doc, anyEmptyOrStar, trimmed, true, "tool_name")
	if err != nil {
		return Payload{}, err
	}
	p.Trigger = tool
	if aliases := rules.toolAliases[tool]; len(aliases) > 0 {
		_, p.Fires, err = firstMatch(match, matcher, aliases)
	} else {
		p.Fires, err = match(matcher, p.Trigger)
	}
	return p, err
}

func gooseRawPayload(event, matcher string, doc map[string]any, p Payload) (Payload, error) {
	// Tool events always carry matcher_context; session and prompt events may leave it out.
	value, err := matchValue(doc, anyEmpty, matcher, gooseToolEvent(event), "matcher_context")
	if err != nil {
		return Payload{}, err
	}
	p.Fires, err = gooseMatches(matcher, value)
	p.Trigger = value
	if p.Trigger == "" {
		p.Trigger = "session"
	}
	return p, err
}

func cursorRawPayload(event, matcher string, doc map[string]any, p Payload) (Payload, error) {
	value := cursorFixedMatchValues[event]
	// An event with a matcher field is always tested, including on an empty value.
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

func crushRawPayload(_ string, matcher string, doc map[string]any, p Payload) (Payload, error) {
	value, err := matchValue(doc, anyEmpty, matcher, true, "tool_name")
	if err != nil {
		return Payload{}, err
	}
	p.Trigger = value
	p.Fires, err = crushMatches(matcher, value)
	return p, err
}

func matchClineRawPayload(_, _ string, _ map[string]any, p Payload) (Payload, error) {
	return clineRawPayload(p), nil
}

func copilotRawPayload(event, matcher string, doc map[string]any, p Payload) (Payload, error) {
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

func (f rawMatchField) matcher() matchFunc {
	if f.match != nil {
		return f.match
	}
	return Matches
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
	return "", inputErrorf("--payload %s is %s, not the string matcher %q tests", name, permrule.JSONKind(raw), matcher)
}

// Match-all filters do not need a value in the raw payload.
var (
	anyEmpty       = []string{""}
	anyEmptyOrStar = []string{"", "*"}
	anyCopilot     = []string{"", "*", "**"}
)

// FlagError is an error about the flags of the run, which holds
// whatever the target.
type FlagError string

func (e FlagError) Error() string { return string(e) }

type InputError = permrule.InputError

func inputErrorf(format string, args ...any) error {
	return permrule.InputErrorf(format, args...)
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
	return checkInputForEvents(target, event, pre, post, prompt, "", in)
}

func checkInputForEvents(target, event, pre, post, prompt, subagent string, in Input) error {
	isTool := event == pre || event == post
	switch {
	case !isTool && event != "SessionStart" && event != subagent && (prompt == "" || event != prompt):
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

type editPayloadBuilder func(p *Payload, match matchFunc, matcher, root, path string) (input, response map[string]any, err error)

type payloadToolRules struct {
	shellTool  string
	shellReply map[string]any
	edit       editPayloadBuilder
	omitUseID  bool
}

func (rules payloadToolRules) call(doc map[string]any, p *Payload, match matchFunc, post bool, matcher, root string, in Input) error {
	var input, response map[string]any
	var err error
	if in.Bash != "" {
		p.Trigger, response = rules.shellTool, rules.shellReply
		if p.Trigger == "" {
			p.Trigger = "Bash"
			response = map[string]any{"stdout": "", "stderr": "", "interrupted": false}
		}
		p.Fires, err = match(matcher, p.Trigger)
		input = map[string]any{"command": in.Bash}
	} else {
		input, response, err = rules.edit(p, match, matcher, root, in.Edit)
	}
	if err != nil {
		return err
	}
	doc["tool_name"] = p.Trigger
	doc["tool_input"] = input
	if !rules.omitUseID {
		doc["tool_use_id"] = toolUseID
	}
	if post {
		doc["tool_response"] = response
	}
	return nil
}

func claudeEditPayload(p *Payload, match matchFunc, matcher, root, path string) (map[string]any, map[string]any, error) {
	file := absPath(root, path)
	trigger, fires, err := firstMatch(match, matcher, []string{"Write", "Edit", "MultiEdit"})
	p.Trigger, p.Fires = trigger, fires
	input := map[string]any{"file_path": file}
	switch p.Trigger {
	case "Write":
		input["content"] = ""
	case "Edit":
		input["old_string"], input["new_string"] = "", ""
	case "MultiEdit":
		input["edits"] = []any{}
	}
	return input, map[string]any{"filePath": file, "success": true}, err
}

func geminiEditPayload(p *Payload, match matchFunc, matcher, root, path string) (map[string]any, map[string]any, error) {
	// EDIT_TOOL_NAMES in packages/core/src/tools/tool-names.ts.
	trigger, fires, err := firstMatch(match, matcher, []string{"write_file", "replace"})
	p.Trigger, p.Fires = trigger, fires
	input := map[string]any{"file_path": absPath(root, path)}
	if p.Trigger == "write_file" {
		input["content"] = ""
	} else {
		input["old_string"], input["new_string"] = "", ""
	}
	return input, map[string]any{"llmContent": "", "returnDisplay": ""}, err
}

func codexEditPayload(p *Payload, match matchFunc, matcher, root, path string) (map[string]any, map[string]any, error) {
	// Codex reports every edit as apply_patch and takes Edit and Write as matcher aliases for it.
	p.Trigger = "apply_patch"
	_, fires, err := firstMatch(match, matcher, []string{"apply_patch", "Edit", "Write"})
	p.Fires = fires
	return map[string]any{"command": patch(root, path)}, map[string]any{}, err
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
	if rel, ok := filealias.PathBelow(root, abs); ok {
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
func Matches(matcher, value string) (bool, error) { return permrule.Matches(matcher, value) }

func (rules payloadRules) toolMatcher() matchFunc {
	if rules.toolMatch != nil {
		return rules.toolMatch
	}
	return Matches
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
