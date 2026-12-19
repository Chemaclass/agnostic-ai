package hookrun

import (
	"encoding/json"
	"errors"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestReadAntigravity_CountsOnlyTheDocumentedReplies(t *testing.T) {
	for name, tc := range map[string]struct {
		event     string
		r         Result
		want      Decision
		uncounted bool
	}{
		"allow defers to policy":                      {"PreToolUse", Result{Stdout: `{"decision":"allow"}`}, Allow, true},
		"auto_approve allows":                         {"PreToolUse", Result{Stdout: `{"decision":"auto_approve"}`}, Allow, false},
		"deny blocks":                                 {"PreToolUse", Result{Stdout: `{"decision":"deny","reason":"no"}`}, Block, false},
		"deny_unless_prior_grant hangs on a grant":    {"PreToolUse", Result{Stdout: `{"decision":"deny_unless_prior_grant"}`}, Block, true},
		"ask hangs on Always Allow":                   {"PreToolUse", Result{Stdout: `{"decision":"ask"}`}, Block, true},
		"force_ask blocks too":                        {"PreToolUse", Result{Stdout: `{"decision":"force_ask"}`}, Block, false},
		"string overrides are documented":             {"PreToolUse", Result{Stdout: `{"decision":"allow","permissionOverrides":["command(ls)"]}`}, Allow, true},
		"Stop continue keeps the agent running":       {"Stop", Result{Stdout: `{"decision":"continue"}`}, Block, false},
		"Stop with another value stops":               {"Stop", Result{Stdout: `{"decision":"done"}`}, Allow, false},
		"PostToolUse returns an empty object":         {"PostToolUse", Result{Stdout: `{}`}, Allow, false},
		"a non-zero exit fails open":                  {"PreToolUse", Result{Exit: 2}, Allow, false},
		"a non-zero exit with a deny reply":           {"PreToolUse", Result{Exit: 1, Stdout: `{"decision":"deny"}`}, Allow, false},
		"no output fails open":                        {"PreToolUse", Result{}, Allow, false},
		"plain text fails open":                       {"PostToolUse", Result{Stdout: "done"}, Allow, false},
		"invalid JSON fails open":                     {"PreToolUse", Result{Stdout: `{"decision":`}, Allow, false},
		"no decision defaults to allow":               {"PreToolUse", Result{Stdout: `{"reason":"x"}`}, Allow, false},
		"an empty object defaults to allow":           {"PreToolUse", Result{Stdout: `{}`}, Allow, false},
		"a decision that is not a string":             {"PreToolUse", Result{Stdout: `{"decision":true}`}, Error, true},
		"an undocumented decision fails open":         {"PreToolUse", Result{Stdout: `{"decision":"block"}`}, Allow, false},
		"a reason that is not a string":               {"PreToolUse", Result{Stdout: `{"decision":"allow","reason":1}`}, Error, true},
		"overrides that are not strings":              {"PreToolUse", Result{Stdout: `{"decision":"allow","permissionOverrides":[1]}`}, Error, true},
		"a Stop reply without decision":               {"Stop", Result{Stdout: `{}`}, Allow, false},
		"a Stop reason without decision":              {"Stop", Result{Stdout: `{"reason":"done"}`}, Allow, false},
		"a Stop decision that is not a string":        {"Stop", Result{Stdout: `{"decision":true}`}, Error, true},
		"a Stop reason that is not a string":          {"Stop", Result{Stdout: `{"reason":1}`}, Error, true},
		"a timeout fails open":                        {"PreToolUse", Result{TimedOut: true}, Allow, false},
		"an undocumented decision beats a bad reason": {"PreToolUse", Result{Stdout: `{"decision":"block","reason":1}`}, Allow, false},
		"a command that did not start fails open":     {"PreToolUse", Result{StartErr: errors.New("missing")}, Allow, false},
	} {
		t.Run(name, func(t *testing.T) {
			got := readAntigravity(tc.event, tc.r)
			if got.decision != tc.want || (got.uncounted != "") != tc.uncounted {
				t.Errorf("readAntigravity = %+v, want %s, uncounted %t", got, tc.want, tc.uncounted)
			}
			if DecideHandler("antigravity", tc.event, Handler{}, tc.r) != tc.want {
				t.Errorf("DecideHandler disagrees with readAntigravity")
			}
		})
	}
	for name, r := range map[string]Result{
		"exit":       {Exit: 3},
		"timeout":    {TimedOut: true},
		"start":      {StartErr: errors.New("missing")},
		"bad JSON":   {Stdout: "oops"},
		"no output":  {},
		"unlisted":   {Stdout: `{"decision":"block"}`},
		"no verdict": {Stdout: `{}`},
	} {
		if got := AntigravityUncounted("PreToolUse", r); got != "" {
			t.Errorf("%s: a fail-open result counts, got uncounted %q", name, got)
		}
		note := AntigravityNote("PreToolUse", r)
		if name == "no verdict" {
			if !strings.Contains(note, "defaults to allow") {
				t.Errorf("%s: note = %q", name, note)
			}
			continue
		}
		if !strings.Contains(note, "ignores a failed user or workspace hook") || !strings.Contains(note, "organization-required") {
			t.Errorf("%s: note = %q", name, note)
		}
	}
	for _, decision := range []string{"ask", "deny_unless_prior_grant"} {
		if got := AntigravityUncounted("PreToolUse", Result{Stdout: `{"decision":"` + decision + `"}`}); got != "replied "+decision+": the result depends on Antigravity's saved permissions" {
			t.Errorf("%s: AntigravityUncounted = %q", decision, got)
		}
	}
	if AntigravityNote("PreToolUse", Result{Stdout: `{"decision":"force_ask"}`}) == "" {
		t.Error("force_ask must explain why it reads as block")
	}
	for decision, want := range map[string]string{
		"auto_approve": "replied auto_approve: Antigravity approves a call the default policy would prompt for, and honors the user's own rules; read as allow",
	} {
		if got := AntigravityNote("PreToolUse", Result{Stdout: `{"decision":"` + decision + `"}`}); got != want {
			t.Errorf("%s: AntigravityNote = %q, want %q", decision, got, want)
		}
	}
	if got := AntigravityNote("Stop", Result{Stdout: `{"decision":"allow"}`}); got != "" {
		t.Errorf("only PreToolUse reads allow as a deferral: note = %q", got)
	}
}

func TestBuildAntigravity_WritesTheDocumentedPayloads(t *testing.T) {
	p, err := buildAntigravity("PreToolUse", "run_command", "/project", Input{Bash: "ls"})
	if err != nil || !p.Fires || p.Trigger != "run_command" {
		t.Fatalf("--bash calls run_command: %+v %v", p, err)
	}
	var doc struct {
		ConversationID string   `json:"conversationId"`
		WorkspacePaths []string `json:"workspacePaths"`
		StepIdx        *int     `json:"stepIdx"`
		Error          *string  `json:"error"`
		LastUserInput  *string  `json:"lastUserInput"`
		HookEventName  string   `json:"hookEventName"`
		Cwd            string   `json:"cwd"`
		ToolCall       struct {
			ID   string         `json:"id"`
			Name string         `json:"name"`
			Args map[string]any `json:"args"`
		} `json:"toolCall"`
	}
	if err := json.Unmarshal(p.Body, &doc); err != nil || doc.ConversationID == "" || len(doc.WorkspacePaths) != 1 || doc.StepIdx == nil ||
		doc.ToolCall.Args["CommandLine"] != "ls" || doc.Error != nil {
		t.Errorf("payload = %s", p.Body)
	}
	if _, retired := doc.ToolCall.Args["Cwd"]; retired {
		t.Errorf("run_command no longer takes Cwd: %s", p.Body)
	}
	if doc.LastUserInput == nil || *doc.LastUserInput != "" || doc.HookEventName != "PreToolUse" || doc.Cwd != "/project" || doc.ToolCall.ID != toolUseID {
		t.Errorf("payload lacks the lastUserInput, hookEventName, cwd and toolCall.id fields: %s", p.Body)
	}

	p, err = buildAntigravity("PostToolUse", "edit_file", "/project", Input{Edit: "a.go"})
	if err != nil || !p.Fires || p.Trigger != "edit_file" {
		t.Fatalf("--edit calls the edit tool the matcher matches: %+v %v", p, err)
	}
	doc.ToolCall.Args = nil
	if err := json.Unmarshal(p.Body, &doc); err != nil || doc.ToolCall.Name != "edit_file" || doc.Error == nil {
		t.Errorf("payload = %s", p.Body)
	}
	if got := doc.ToolCall.Args; len(got) != 3 || got["Path"] != filepath.Join("/project", "a.go") || got["Target"] != "" || got["Replacement"] != "" {
		t.Errorf("edit_file takes Path, Target and Replacement: %s", p.Body)
	}
	p, err = buildAntigravity("PreToolUse", "write_file|edit_file", "/project", Input{Edit: "a.go"})
	if err != nil || p.Trigger != "write_file" {
		t.Fatalf("--edit tries write_file first: %+v %v", p, err)
	}
	doc.ToolCall.Args = nil
	if err := json.Unmarshal(p.Body, &doc); err != nil {
		t.Fatal(err)
	}
	if got := doc.ToolCall.Args; got["Path"] != filepath.Join("/project", "a.go") || got["Content"] != "" || got["Overwrite"] != false || got["Append"] != false {
		t.Errorf("write_file takes Path, Content, Overwrite and Append: %s", p.Body)
	}
	for _, retired := range []string{"write_to_file", "replace_file_content", "multi_replace_file_content", "view_file"} {
		if p, _ := buildAntigravity("PreToolUse", retired, "/project", Input{Edit: "a.go"}); p.Fires {
			t.Errorf("Antigravity does not rewrite the retired name %s, so it matches nothing", retired)
		}
	}

	if p, _ := buildAntigravity("PreToolUse", "run", "/project", Input{Bash: "ls"}); p.Fires {
		t.Error("the matcher is anchored: run must not match run_command")
	}
	if p, _ := buildAntigravity("PreToolUse", "", "/project", Input{Edit: "a.go"}); !p.Fires || p.Trigger != "write_file" {
		t.Errorf("an empty matcher fires on write_file first: %+v", p)
	}
	var unbuilt Unbuilt
	if _, err := buildAntigravity("PreToolUse", "(", "/project", Input{Bash: "ls"}); !errors.As(err, &unbuilt) {
		t.Errorf("a matcher that does not compile must leave the target unbuilt: %v", err)
	}
	if _, err := buildAntigravity("Stop", "", "/project", Input{}); err == nil {
		t.Error("Stop needs --payload")
	}
}

func TestAntigravityRawPayload_MatchesToolCallName(t *testing.T) {
	p, err := Build("antigravity", "PreToolUse", "read_file", "/project", Input{Raw: []byte(`{"toolCall":{"name":"read_file","args":{}}}`)})
	if err != nil || !p.Fires || p.Trigger != "read_file" {
		t.Errorf("payload tool call = %+v %v", p, err)
	}
	p, err = Build("antigravity", "PreToolUse", "view_file", "/project", Input{Raw: []byte(`{"toolCall":{"name":"read_file","args":{}}}`)})
	if err != nil || p.Fires {
		t.Errorf("a retired matcher does not match the active tool name: %+v %v", p, err)
	}
	p, err = Build("antigravity", "Stop", "anything", "/project", Input{Raw: []byte(`{"executionNum":1}`)})
	if err != nil || !p.Fires {
		t.Errorf("Stop ignores the matcher: %+v %v", p, err)
	}
}

func TestAntigravityHooks_ReadsDefinitionsByName(t *testing.T) {
	body := []byte(`{
		"guard": {"PreToolUse": [{"matcher": "run_command", "hooks": [{"type": "command", "command": "./g.sh", "timeout": 5}]}]},
		"off": {"enabled": false, "PreToolUse": [{"matcher": "", "hooks": [{"type": "command", "command": "./off.sh"}]}]},
		"stop": {"Stop": [{"type": "command", "command": "./s.sh"}]}
	}`)
	handlers, err := HandlersFromDoc("antigravity", body)
	if err != nil || len(handlers) != 2 {
		t.Fatalf("handlers = %+v %v; want the enabled guard and stop", handlers, err)
	}
	drift, err := Drift("antigravity", body, "PreToolUse", "run_command", "darwin", []Handler{{Command: "./g.sh", Timeout: 5 * time.Second}}, func(n, s string) bool { return n == s })
	if err != nil || len(drift) != 0 {
		t.Errorf("drift = %+v %v", drift, err)
	}
	drift, _ = Drift("antigravity", body, "Stop", "", "darwin", []Handler{{Command: "./s.sh"}}, func(n, s string) bool { return n == s })
	if len(drift) != 0 {
		t.Errorf("Stop handlers sit directly under the event: %+v", drift)
	}
}

func TestReadAntigravity_DoesNotCountPolicyDependentAllow(t *testing.T) {
	r := Result{Stdout: `{"decision":"allow"}`}
	if got := AntigravityUncounted("PreToolUse", r); got == "" {
		t.Error("allow defers to unseen policy and must not count toward an expectation")
	}
}

func TestBuildAntigravity_PostToolUseSharesTheToolCallID(t *testing.T) {
	pre, _ := buildAntigravity("PreToolUse", "", "/project", Input{Bash: "ls"})
	post, err := buildAntigravity("PostToolUse", "", "/project", Input{Bash: "ls"})
	if err != nil {
		t.Fatal(err)
	}
	var a, b struct {
		HookEventName string `json:"hookEventName"`
		ToolCall      struct {
			ID string `json:"id"`
		} `json:"toolCall"`
	}
	if json.Unmarshal(pre.Body, &a) != nil || json.Unmarshal(post.Body, &b) != nil ||
		a.ToolCall.ID == "" || a.ToolCall.ID != b.ToolCall.ID || b.HookEventName != "PostToolUse" {
		t.Errorf("pre %s, post %s", pre.Body, post.Body)
	}
}

func TestArgv_AntigravityUsesTheDocumentedShell(t *testing.T) {
	h := Handler{Command: "[[ -n x ]] && echo yes"}
	for goos, want := range map[string][]string{
		"darwin":  {"sh", "-c", h.Command},
		"linux":   {"sh", "-c", h.Command},
		"windows": {"cmd.exe", "/d", "/s", "/c", h.Command},
	} {
		if got := Argv("antigravity", goos, h); !slices.Equal(got, want) {
			t.Errorf("%s = %q, want %q", goos, got, want)
		}
	}
}
