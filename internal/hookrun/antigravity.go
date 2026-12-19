package hookrun

import (
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"regexp"
	"slices"
	"strings"
	"time"
)

// Sources: antigravity.google/docs/hooks?tab=ide (rechecked 2026-12-14) and
// the CLI v1.5.4 entry of antigravity.google/docs/changelog (2026-11-10).
// Documented there:
//   - Payload: "Hooks receive input through stdin as JSON and return
//     output through stdout as JSON. Field names use camelCase." Every
//     hook gets conversationId, workspacePaths, transcriptPath,
//     artifactDirectoryPath, modelName, and lastUserInput (the hooks
//     page); PreToolUse and PostToolUse add toolCall (name, args) and
//     stepIdx, and PostToolUse an optional error. The changelog says
//     v1.5.4 "Added hookEventName, cwd, and toolCall.id to the JSON
//     input"; the hooks page does not list them yet. hookEventName is the
//     event name itself, which is already Antigravity's native one, and
//     toolCall.id is the fixed toolUseID, so a PostToolUse call matches
//     its PreToolUse call.
//   - Tools: "run_command : Execute a shell command. Arguments :
//     CommandLine , WaitMsBeforeAsync , IsDaemon (optional), ..."; "write_file
//     : Create, overwrite, or append to a file. Arguments : Path , Content ,
//     Overwrite (optional), Append (optional)"; "edit_file : Replace text in
//     an existing file. Arguments : Path , Target , Replacement".
//   - Tool names: "Hook matchers compare against the active tool name
//     verbatim ( read_file , write_file , edit_file ) and do not rewrite
//     retired legacy names ( view_file , write_to_file ,
//     replace_file_content )." The page names no release that still sends a
//     retired name, so hook run builds only the current ones.
//   - Matcher: "you can use a regular expression in the matcher field";
//     `""` or `"*"` match all tools, and `"run_command"` matches "exactly
//     run_command", so hook run anchors it.
//   - Timeout: "Timeout in seconds. Defaults to 30."
//   - Shell (IDE tab, rechecked 2026-12-19): "Antigravity runs it through
//     sh on macOS and Linux and through cmd.exe on Windows", so hook run
//     starts a command with sh -c, or cmd.exe /d /s /c on Windows. The
//     page documents no args field, and no CLI page repeats the shell.
//   - Replies: see readAntigravity.
//
// Not documented, so hook run assumes them or does not count the result:
//   - The cmd.exe flags: the page names cmd.exe only, so hook run assumes
//     /d /s /c on Windows and reports it.
//   - The working directory a command runs in.
//   - Whether a hook is organization-required, which stays fail-closed.
//
// Failures: "Execution failures (fail open)" for user and workspace hooks
// across all events are "logged and ignored", so a timeout, a hook that
// did not start, a non-zero exit, invalid JSON and an unrecognized
// PreToolUse decision read as allow, with a note. A PreToolUse reply with
// no decision "Defaults to allow". A gate must exit 0 and print deny.
const antigravityDocs = "https://antigravity.google/docs/hooks"

const antigravityDefaultTimeout = 30 * time.Second

// antigravityDecisions are PreToolUse's documented `decision` values.
var antigravityDecisions = []string{"allow", "auto_approve", "deny", "ask", "force_ask", "deny_unless_prior_grant"}

// antigravityEditTools are the file tools whose arguments the page lists,
// in the order --edit tries them.
var antigravityEditTools = []string{"write_file", "edit_file"}

// antigravityMatches anchors the matcher, since "run_command" matches
// "exactly run_command". A matcher that does not compile leaves the
// target unbuilt: the page does not say what Antigravity does with one.
func antigravityMatches(matcher, value string) (bool, error) {
	if matcher == "" || matcher == "*" {
		return true, nil
	}
	re, err := regexp.Compile("^(?:" + matcher + ")$")
	if err != nil {
		return false, Unbuilt{Reason: fmt.Sprintf("Antigravity does not document how it reads matcher %q, which hook run cannot compile: %v", matcher, err)}
	}
	return re.MatchString(value), nil
}

// buildAntigravity writes Antigravity's payload: --bash calls run_command,
// and --edit the first file tool the matcher matches, with the arguments
// the page lists for it. Antigravity has no prompt event.
func buildAntigravity(event, matcher, root string, in Input) (Payload, error) {
	if err := checkInput("antigravity", event, "PreToolUse", "PostToolUse", "", in); err != nil {
		return Payload{}, err
	}
	if event == "SessionStart" {
		return Payload{}, inputErrorf("hook run builds no antigravity %s payload; pass --payload <file>", event)
	}
	doc := map[string]any{
		"conversationId": SessionID, "workspacePaths": []string{root}, "transcriptPath": "",
		"artifactDirectoryPath": "", "modelName": "", "stepIdx": 0,
		"lastUserInput": "", "hookEventName": event,
	}
	p := Payload{}
	var args map[string]any
	var err error
	if in.Bash != "" {
		p.Trigger = "run_command"
		p.Fires, err = antigravityMatches(matcher, p.Trigger)
		args = map[string]any{"CommandLine": in.Bash, "WaitMsBeforeAsync": 0}
	} else {
		p.Trigger, p.Fires, err = firstMatch(antigravityMatches, matcher, antigravityEditTools)
		file := absPath(root, in.Edit)
		args = map[string]any{"Path": file}
		switch p.Trigger {
		case "write_file":
			_, statErr := os.Stat(file)
			args["Content"], args["Overwrite"], args["Append"] = "", statErr == nil, false
		default:
			args["Target"], args["Replacement"] = "", ""
		}
	}
	if err != nil {
		return Payload{}, err
	}
	doc["cwd"] = root
	doc["toolCall"] = map[string]any{"id": toolUseID, "name": p.Trigger, "args": args}
	if event == "PostToolUse" {
		doc["error"] = ""
	}
	return marshal(p, doc)
}

// antigravityRawPayload matches a --payload tool call's toolCall.name;
// the other events ignore the matcher.
func antigravityRawPayload(event, matcher string, doc map[string]any, p Payload) (Payload, error) {
	if event != "PreToolUse" && event != "PostToolUse" {
		return p, nil
	}
	name, err := matchValue(doc, anyEmptyOrStar, matcher, true, "toolCall", "name")
	if err != nil {
		return Payload{}, err
	}
	p.Trigger = name
	p.Fires, err = antigravityMatches(matcher, p.Trigger)
	return p, err
}

// antigravityRead is what hook run reads from one Antigravity result.
// Uncounted, when set, is why the result stays out of --expect and the
// comparison whatever --include-assumed says.
type antigravityRead struct {
	decision  Decision
	note      string
	uncounted string
}

// readAntigravity excludes outcomes that depend on unseen permissions or policy.
func readAntigravity(event string, r Result) antigravityRead {
	failure := ""
	var reply map[string]json.RawMessage
	out := strings.TrimSpace(r.Stdout)
	switch {
	case r.TimedOut:
		failure = "the hook timed out"
	case r.StartErr != nil:
		failure = "the hook did not start"
	case r.Exit != 0:
		failure = fmt.Sprintf("the hook exited %d", r.Exit)
	case !strings.HasPrefix(out, "{") || json.Unmarshal([]byte(out), &reply) != nil:
		failure = "the reply is not a JSON object"
	}
	if failure != "" {
		return antigravityRead{decision: Allow, note: antigravityFailOpen(failure)}
	}
	var decision string
	decisionIsString := json.Unmarshal(reply["decision"], &decision) == nil
	if event == "PreToolUse" && decisionIsString && !slices.Contains(antigravityDecisions, decision) {
		return antigravityRead{decision: Allow, note: antigravityFailOpen(fmt.Sprintf("decision %q is not one of %s", decision, strings.Join(antigravityDecisions, ", ")))}
	}
	if problem := antigravityFieldProblem(event, reply); problem != "" {
		return antigravityRead{decision: Error, uncounted: problem}
	}
	if _, present := reply["decision"]; event == "PreToolUse" && !present {
		return antigravityRead{decision: Allow, note: "no decision: Antigravity defaults to allow"}
	}
	switch {
	case event == "Stop" && decision == "continue":
		return antigravityRead{decision: Block, note: `replied "continue": Antigravity keeps the agent running; read as block`}
	case event != "PreToolUse":
		return antigravityRead{decision: Allow}
	case decision == "deny":
		return antigravityRead{decision: Block}
	case decision == "deny_unless_prior_grant" || decision == "ask":
		// A saved grant or Always Allow setting lets the call run at once,
		// and hook run cannot see either.
		return antigravityRead{decision: Block, uncounted: "replied " + decision + ": the result depends on Antigravity's saved permissions"}
	case decision == "force_ask":
		return antigravityRead{decision: Block, note: "replied force_ask: Antigravity asks the user before the tool runs; read as block"}
	case decision == "allow":
		return antigravityRead{decision: Allow, uncounted: "replied allow: defers to the next hook or default policy; hook run cannot determine whether the tool runs"}
	case decision == "auto_approve":
		return antigravityRead{decision: Allow, note: "replied auto_approve: Antigravity approves a call the default policy would prompt for, and honors the user's own rules; read as allow"}
	}
	return antigravityRead{decision: Allow}
}

// antigravityFailOpen explains a failed hook: the vendor logs and ignores it
// for user and workspace hooks, and hook run cannot see an organization-required one.
func antigravityFailOpen(failure string) string {
	return failure + ": Antigravity ignores a failed user or workspace hook and the agent continues as if it produced no output; an organization-required PreToolUse hook stays fail-closed, which hook run cannot see"
}

// antigravityFieldProblem names the first reply field that is missing or
// not of its documented type, "" when the reply has the documented shape.
func antigravityFieldProblem(event string, reply map[string]json.RawMessage) string {
	isString := func(key string) bool {
		var text any
		if json.Unmarshal(reply[key], &text) != nil {
			return false
		}
		_, ok := text.(string)
		return ok
	}
	optionalString := func(key string) string {
		if _, present := reply[key]; present && !isString(key) {
			return fmt.Sprintf("Antigravity documents %s as a string, and this reply's is not", key)
		}
		return ""
	}
	switch event {
	case "PreToolUse", "Stop":
		if problem := optionalString("decision"); problem != "" {
			return problem
		}
		if event == "PreToolUse" {
			if raw, present := reply["permissionOverrides"]; present {
				var overrides []string
				if json.Unmarshal(raw, &overrides) != nil || overrides == nil {
					return "Antigravity documents permissionOverrides as an array of strings, and this reply's is not"
				}
			}
		}
		return optionalString("reason")
	case "PostInvocation":
		if problem := optionalString("terminationBehavior"); problem != "" {
			return problem
		}
	}
	return ""
}

// AntigravityNote is the note a reply earns, such as an ask read as
// block, or "" when it needs none.
func AntigravityNote(event string, r Result) string {
	return readAntigravity(event, r).note
}

// AntigravityUncounted is why a result stays out of --expect and the
// comparison even with --include-assumed, or "" when it counts: a reply
// whose fields have the documented types does.
func AntigravityUncounted(event string, r Result) string {
	return readAntigravity(event, r).uncounted
}

// antigravityAddsContext reports whether a reply adds to the session:
// injectSteps on PreInvocation and PostInvocation, and a Stop reason,
// which "is injected as a system message" with decision "continue".
func antigravityAddsContext(event string, r Result) bool {
	if readAntigravity(event, r).uncounted != "" {
		return false
	}
	var reply struct {
		InjectSteps []any  `json:"injectSteps"`
		Decision    string `json:"decision"`
		Reason      string `json:"reason"`
	}
	if json.Unmarshal([]byte(strings.TrimSpace(r.Stdout)), &reply) != nil {
		return false
	}
	switch event {
	case "PreInvocation", "PostInvocation":
		return len(reply.InjectSteps) > 0
	case "Stop":
		return reply.Decision == "continue" && reply.Reason != ""
	}
	return false
}

// antigravityHooks reads `.agents/hooks.json`, which is keyed by hook
// definition name, into matcher groups per event. PreToolUse and
// PostToolUse hold `{matcher, hooks}` groups; the other events list
// handlers directly, and "the matcher is ignored". A definition with
// `"enabled": false` does not run.
func antigravityHooks(body []byte) (map[string][]nativeGroup, error) {
	var defs map[string]map[string]json.RawMessage
	if err := json.Unmarshal(body, &defs); err != nil {
		return nil, err
	}
	names := slices.Sorted(maps.Keys(defs))
	events := map[string][]nativeGroup{}
	for _, name := range names {
		def := defs[name]
		var enabled *bool
		if raw, ok := def["enabled"]; ok {
			if err := json.Unmarshal(raw, &enabled); err != nil {
				return nil, fmt.Errorf("%s: enabled: %w", name, err)
			}
		}
		if enabled != nil && !*enabled {
			continue
		}
		for event, raw := range def {
			if event == "enabled" {
				continue
			}
			if event == "PreToolUse" || event == "PostToolUse" {
				var groups []nativeGroup
				if err := json.Unmarshal(raw, &groups); err != nil {
					return nil, fmt.Errorf("%s: %s: %w", name, event, err)
				}
				events[event] = append(events[event], groups...)
				continue
			}
			var handlers []nativeHandler
			if err := json.Unmarshal(raw, &handlers); err != nil {
				return nil, fmt.Errorf("%s: %s: %w", name, event, err)
			}
			events[event] = append(events[event], nativeGroup{Hooks: handlers})
		}
	}
	return events, nil
}

func antigravityAssumptions(goos string, _ Handler) ([]Assumption, string) {
	out := []Assumption{{Item: "working directory", Value: "project root", Reason: "Antigravity does not document the directory a hook command runs in"}}
	if goos == "windows" {
		out = append([]Assumption{{Item: "shell", Value: "cmd.exe /d /s /c", Reason: "Antigravity documents cmd.exe on Windows, not its flags"}}, out...)
	}
	return out, ""
}

func antigravityArgv(goos string, h Handler) []string {
	if goos == "windows" {
		return []string{"cmd.exe", "/d", "/s", "/c", h.Command}
	}
	return shArgv(goos, h)
}

var antigravityRules = targetRules{
	name:    "antigravity",
	payload: payloadRules{build: buildAntigravity, raw: antigravityRawPayload},
	runtime: runtimeRules{timeout: antigravityDefaultTimeout, argv: antigravityArgv, rawCmdLine: windowsShellForm, decideHandler: decisionForResult(antigravityDecision), addsContext: antigravityAddsContext, notes: antigravityResultNotes},
	native: nativeRules{
		parseHooks: antigravityHooks,
		contract:   assumedContract{name: "Antigravity", docs: antigravityDocs, assume: antigravityAssumptions},
	},
}
