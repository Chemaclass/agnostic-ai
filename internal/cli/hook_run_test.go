package cli

import (
	"bytes"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/chemaclass/agnostic-ai/internal/adapters/augment"
	"github.com/chemaclass/agnostic-ai/internal/errs"
	"github.com/chemaclass/agnostic-ai/internal/spec"
	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

func skipWithoutPOSIXShell(t *testing.T) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("runs POSIX shell hooks")
	}
}

// hookRunProject writes a claude+codex project with one hook spec.
func hookRunProject(t *testing.T, hook string) string {
	t.Helper()
	dir := testutil.TempCwd(t)
	writeFile(t, filepath.Join(dir, "agnostic-ai.yaml"), "version: 1\ntargets: [claude, codex, cursor]\n")
	writeFile(t, filepath.Join(dir, ".agnostic-ai", "hooks", "guard.yaml"), hook)
	return dir
}

func runHookRun(t *testing.T, args ...string) (string, error) {
	t.Helper()
	var out bytes.Buffer
	root := NewRootCmd("test")
	root.SetOut(&out)
	root.SetErr(&out)
	root.SetArgs(append([]string{"hook", "run"}, args...))
	err := root.Execute()
	return out.String(), err
}

func TestHookRun_SharedEditHookAgreesAcrossTargets(t *testing.T) {
	skipWithoutPOSIXShell(t)
	hookRunProject(t, "name: guard\nevent: PreToolUse\nmatcher: Edit|Write\n"+
		`command: 'if grep -q "\.github/workflows/"; then echo "protected file" >&2; exit 2; fi'`+"\n")

	out, err := runHookRun(t, "guard", "--edit", ".github/workflows/tests.yml", "--expect", "block")
	if err != nil {
		t.Fatalf("err = %v\n%s", err, out)
	}
	for _, want := range []string{"claude: block (exit 2", "codex: block (exit 2", "stderr: protected file", "cursor: not run"} {
		if !strings.Contains(out, want) {
			t.Errorf("output misses %q:\n%s", want, out)
		}
	}
}

func TestHookRun_FailsWhenTargetsDecideDifferently(t *testing.T) {
	skipWithoutPOSIXShell(t)
	// Reads Claude Code's field, which a Codex patch never sends.
	hookRunProject(t, "name: guard\nevent: PreToolUse\nmatcher: Write\n"+
		`command: 'if grep -q "\"file_path\""; then exit 2; fi'`+"\n")

	out, err := runHookRun(t, "guard", "--edit", "src/app.go")
	if err == nil || !strings.Contains(err.Error(), "claude block, codex allow") {
		t.Fatalf("err = %v, want a divergence\n%s", err, out)
	}
}

func TestHookRun_ExpectFailsOnAnotherDecision(t *testing.T) {
	skipWithoutPOSIXShell(t)
	hookRunProject(t, "name: guard\nevent: PreToolUse\nmatcher: Bash\ncommand: 'cat >/dev/null'\n")

	out, err := runHookRun(t, "guard", "--bash", "git push --force", "--expect", "block")
	if err == nil || !strings.Contains(err.Error(), "expected block") {
		t.Fatalf("err = %v, want an expectation failure\n%s", err, out)
	}
}

func TestHookRun_GivesEachTargetTheEnvSyncGivesIt(t *testing.T) {
	skipWithoutPOSIXShell(t)
	hookRunProject(t, "name: guard\nevent: UserPromptSubmit\n"+
		`command: 'test -f agnostic-ai.yaml && printf "target=%s root=%s\n" "$AGNOSTIC_AI_TARGET" "${CLAUDE_PROJECT_DIR:-none}"'`+"\n")
	// A parent session's values must not leak into the run.
	t.Setenv("AGNOSTIC_AI_TARGET", "claude")
	t.Setenv("CLAUDE_PROJECT_DIR", "/elsewhere")

	out, err := runHookRun(t, "guard", "--prompt", "hi")
	if err != nil {
		t.Fatalf("err = %v\n%s", err, out)
	}
	root, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"target=claude root=" + root, "target=codex root=none"} {
		if !strings.Contains(out, want) {
			t.Errorf("output misses %q:\n%s", want, out)
		}
	}
}

func TestHookRun_TimeoutFails(t *testing.T) {
	skipWithoutPOSIXShell(t)
	hookRunProject(t, "name: guard\nevent: SessionStart\nmatcher: compact\ntarget: claude\ntimeout: 1\ncommand: 'sleep 10'\n")

	out, err := runHookRun(t, "guard")
	if err == nil || !strings.Contains(err.Error(), "timed out") {
		t.Fatalf("err = %v, want a timeout\n%s", err, out)
	}
	if !strings.Contains(out, "claude: timeout") {
		t.Errorf("output misses the timeout:\n%s", out)
	}
}

func TestHookRun_ATimeoutFailsEvenWhenAnotherCommandBlocks(t *testing.T) {
	skipWithoutPOSIXShell(t)
	hookRunProject(t, "name: guard\nevent: PreToolUse\nmatcher: Bash\ntarget: claude\ntimeout: 1\n"+
		"command: ['exit 2', 'sleep 10']\n")

	out, err := runHookRun(t, "guard", "--bash", "ls", "--expect", "block")
	if err == nil || !strings.Contains(err.Error(), "timed out on claude") {
		t.Fatalf("err = %v, want a timeout\n%s", err, out)
	}
}

func TestHookRun_AMissingScriptFails(t *testing.T) {
	skipWithoutPOSIXShell(t)
	hookRunProject(t, "name: guard\nevent: UserPromptSubmit\ncommand: .agnostic-ai/scripts/missing.sh\n")

	out, err := runHookRun(t, "guard")
	if err == nil || !strings.Contains(err.Error(), "failed on claude, codex") {
		t.Fatalf("err = %v, want a failure on both targets\n%s", err, out)
	}
}

func TestHookRun_SessionStartUsesTheMatchedSource(t *testing.T) {
	skipWithoutPOSIXShell(t)
	hookRunProject(t, "name: guard\nevent: SessionStart\nmatcher: compact\n"+
		`command: 'grep -q "\"source\":\"compact\"" && echo context-added'`+"\n")

	out, err := runHookRun(t, "guard", "--target", "codex", "--expect", "allow")
	if err != nil {
		t.Fatalf("err = %v\n%s", err, out)
	}
	if !strings.Contains(out, "stdout: context-added") || !strings.Contains(out, "context: codex adds the output") || strings.Contains(out, "claude:") {
		t.Errorf("output = %s", out)
	}
}

func TestHookRun_RawPayloadFile(t *testing.T) {
	skipWithoutPOSIXShell(t)
	dir := hookRunProject(t, "name: guard\nevent: Stop\ntarget: codex\n"+
		`command: 'grep -q stop_hook_active || exit 2'`+"\n")
	payload := filepath.Join(dir, "stop.json")
	if err := os.WriteFile(payload, []byte(`{"hook_event_name":"Stop","stop_hook_active":false}`), 0o644); err != nil {
		t.Fatal(err)
	}

	out, err := runHookRun(t, "guard", "--payload", payload, "--expect", "allow")
	if err != nil {
		t.Fatalf("err = %v\n%s", err, out)
	}
}

func TestHookRun_ATargetWithoutTheEventDoesNotRunIt(t *testing.T) {
	skipWithoutPOSIXShell(t)
	// Codex has no Notification event, so only Claude Code runs this.
	dir := hookRunProject(t, "name: guard\nevent: Notification\ncommand: 'exit 2'\n")
	payload := filepath.Join(dir, "note.json")
	if err := os.WriteFile(payload, []byte(`{"hook_event_name":"Notification"}`), 0o644); err != nil {
		t.Fatal(err)
	}

	out, err := runHookRun(t, "guard", "--payload", payload)
	if !strings.Contains(out, "codex: not run (codex has no Notification event)") {
		t.Errorf("output misses the codex skip:\n%s", out)
	}
	if err == nil || !strings.Contains(err.Error(), "failed on claude") || strings.Contains(err.Error(), "codex") {
		t.Errorf("err = %v, want only the claude failure", err)
	}
}

func TestHookRun_AnAsyncHookIsNotJudged(t *testing.T) {
	skipWithoutPOSIXShell(t)
	hookRunProject(t, "name: guard\nevent: PostToolUse\nmatcher: Bash\nasync: true\n"+
		`command: 'test "$AGNOSTIC_AI_TARGET" = claude && exit 2; exit 0'`+"\n")

	out, err := runHookRun(t, "guard", "--bash", "ls", "--expect", "block")
	if err != nil {
		t.Fatalf("err = %v, want async results kept out of --expect and divergence\n%s", err, out)
	}
	if !strings.Contains(out, "not judged") {
		t.Errorf("output does not say the async result is not judged:\n%s", out)
	}
}

func TestHookRun_GeminiBlocksAnEditWithTheSyncedEnv(t *testing.T) {
	skipWithoutPOSIXShell(t)
	dir := testutil.TempCwd(t)
	writeFile(t, filepath.Join(dir, "agnostic-ai.yaml"), "version: 1\ntargets: [claude, gemini]\n")
	writeFile(t, filepath.Join(dir, ".agnostic-ai", "hooks", "guard.yaml"), "name: guard\nevent: BeforeTool\nmatcher: write_file|replace\ntarget: gemini\ntimeout: 5\n"+
		`command: 'test "$AGNOSTIC_AI_TARGET/$GEMINI_PROJECT_DIR" = "gemini/$(pwd -P)" || test "$AGNOSTIC_AI_TARGET/$GEMINI_PROJECT_DIR" = "gemini/$PWD" || exit 1; grep -q "\"file_path\":\"[^\"]*workflows" && { echo protected >&2; exit 2; }; exit 0'`+"\n")

	out, err := runHookRun(t, "guard", "--edit", ".github/workflows/tests.yml", "--expect", "block")
	if err != nil {
		t.Fatalf("err = %v\n%s", err, out)
	}
	for _, want := range []string{"gemini: block (exit 2", "event: BeforeTool (write_file)", "stderr: protected"} {
		if !strings.Contains(out, want) {
			t.Errorf("output misses %q:\n%s", want, out)
		}
	}
}

func TestHookRun_GeminiTimeoutIsMilliseconds(t *testing.T) {
	skipWithoutPOSIXShell(t)
	dir := testutil.TempCwd(t)
	writeFile(t, filepath.Join(dir, "agnostic-ai.yaml"), "version: 1\ntargets: [gemini]\n")
	writeFile(t, filepath.Join(dir, ".agnostic-ai", "hooks", "guard.yaml"),
		"name: guard\nevent: BeforeAgent\nx-gemini:\n  timeout: 300\ncommand: 'sleep 5'\n")

	out, err := runHookRun(t, "guard", "--prompt", "hi")
	if err == nil || !strings.Contains(err.Error(), "timed out on gemini") {
		t.Fatalf("err = %v, want a timeout at 300ms\n%s", err, out)
	}
}

// The union buildHooksJSON writes for two grouped matchers, read back from
// Codex, names Bash, exec and apply_patch, so hook run adds no note (#1733).
// A hook that does not fire on the tool run prints no note, so the Grep and
// mcp cases live in TestAcceptsHook.
func TestHookRun_CodexNotesMatcherOnlyWhenItNamesNoCodexTool(t *testing.T) {
	skipWithoutPOSIXShell(t)
	for matcher, wantNote := range map[string]bool{
		"'(?:^(Bash|exec)$)|(?:^(Bash|apply_patch)$)'": false,
	} {
		hookRunProject(t, "name: guard\nevent: PreToolUse\nmatcher: "+matcher+"\ncommand: 'true'\n")
		out, err := runHookRun(t, "guard", "--bash", "ls", "--target", "codex")
		if err != nil {
			t.Fatalf("%s: %v\n%s", matcher, err, out)
		}
		if got := strings.Contains(out, "Codex PreToolUse does not match"); got != wantNote {
			t.Errorf("%s: note = %v, want %v\n%s", matcher, got, wantNote, out)
		}
	}
}

func TestHookRun_UnknownHookAndTargetOutsideTheHook(t *testing.T) {
	hookRunProject(t, "name: guard\nevent: PreToolUse\ntarget: claude\ncommand: 'true'\n")

	if _, err := runHookRun(t, "missing", "--bash", "ls"); err == nil || !strings.Contains(err.Error(), "no hook named missing") {
		t.Errorf("err = %v", err)
	}
	if _, err := runHookRun(t, "guard", "--bash", "ls", "--target", "codex"); err == nil || !strings.Contains(err.Error(), "does not reach codex") {
		t.Errorf("err = %v", err)
	}
}

func TestHookRun_CodexAcceptsForkSessionSource(t *testing.T) {
	skipWithoutPOSIXShell(t)
	for _, tc := range []struct {
		matcher string
		source  string
	}{
		{"fork", "fork"},
		{"^fork$", "fork"},
		{"startup|fork", "startup"},
	} {
		t.Run(tc.matcher, func(t *testing.T) {
			hookRunProject(t, "name: guard\nevent: SessionStart\nmatcher: '"+tc.matcher+"'\n"+
				`command: 'grep -q "\"source\":\"`+tc.source+`\"" && echo matched-source'`+"\n")
			out, err := runHookRun(t, "guard", "--target", "codex", "--expect", "allow")
			if err != nil {
				t.Fatalf("hook run: %v\n%s", err, out)
			}
			if !strings.Contains(out, "stdout: matched-source") || !strings.Contains(out, "event: SessionStart ("+tc.source+")") || strings.Contains(out, "does not match") {
				t.Errorf("matched source was not run:\n%s", out)
			}
		})
	}
}

func TestHookRun_CodexSessionEndCountsAuthoredAsyncFailure(t *testing.T) {
	skipWithoutPOSIXShell(t)
	dir := hookRunProject(t, "name: guard\nevent: SessionEnd\ntargets: [codex]\nasync: true\ncommand: exit 1\n")
	writeFile(t, filepath.Join(dir, "payload.json"), `{"hook_event_name":"SessionEnd","cwd":"`+filepath.ToSlash(dir)+`","session_id":"test","reason":"other"}`)
	out, err := runHookRun(t, "guard", "--target", "codex", "--payload", "payload.json", "--json")
	if err == nil {
		t.Errorf("expected synchronous failure: %s", out)
	}
	if !strings.Contains(out, `"async": false`) || !strings.Contains(out, `"counted": true`) {
		t.Errorf("SessionEnd must count: %s", out)
	}
}

func TestHookTimeout_CodexShutdownLimits(t *testing.T) {
	for _, event := range []string{"SessionEnd", "Interrupt"} {
		for _, tc := range []struct {
			seconds int
			want    time.Duration
		}{{0, time.Second}, {2, 2 * time.Second}, {10, 3 * time.Second}} {
			if got := hookTimeout("codex", map[string]any{"event": event, "timeout": tc.seconds}); got != tc.want {
				t.Errorf("%s timeout %d = %s, want %s", event, tc.seconds, got, tc.want)
			}
		}
	}
}

func TestHookRun_CodexShutdownUsesEffectiveHandlerTimeout(t *testing.T) {
	skipWithoutPOSIXShell(t)
	for _, tc := range []struct{ event, timeout, sleep string }{
		{"SessionEnd", "", "1.2"},
		{"Interrupt", "", "1.2"},
		{"Interrupt", "timeout: 10\n", "3.2"},
	} {
		t.Run(tc.event+tc.timeout, func(t *testing.T) {
			dir := hookRunProject(t, "name: guard\ntargets: [codex]\nevent: "+tc.event+"\n"+tc.timeout+"command: sleep "+tc.sleep+"\n")
			writeFile(t, filepath.Join(dir, "payload.json"), `{"hook_event_name":"`+tc.event+`","cwd":"`+filepath.ToSlash(dir)+`","session_id":"test","reason":"other"}`)
			out, err := runHookRun(t, "guard", "--target", "codex", "--payload", "payload.json", "--json")
			if err == nil || !strings.Contains(out, `"timed_out": true`) {
				t.Errorf("expected native timeout, err=%v: %s", err, out)
			}
		})
	}
}

func TestHookRunEvent_PerTarget(t *testing.T) {
	for name, tc := range map[string]struct {
		target, event, wantEvent, reason string
	}{
		"known event":           {"claude", "PreToolUse", "PreToolUse", ""},
		"unknown event":         {"claude", "Bogus", "Bogus", "claude has no Bogus event"},
		"crush canonical event": {"crush", "pretooluse", "PreToolUse", ""},
		"crush other event":     {"crush", "SessionStart", "SessionStart", "hook run builds only Crush's PreToolUse payload"},
		"crush unknown event":   {"crush", "Bogus", "Bogus", "crush has no Bogus event"},
		"augment prompt submit": {"augment", "UserPromptSubmit", "UserPromptSubmit", augment.UserPromptSubmitHint},
	} {
		t.Run(name, func(t *testing.T) {
			hook := spec.Entry{Meta: map[string]any{"event": tc.event, "matcher": "Bash"}}
			event, matcher, reason := hookRunEvent(tc.target, hook)
			if event != tc.wantEvent || matcher != "Bash" || reason != tc.reason {
				t.Errorf("= %q, %q, %q; want %q, %q, %q", event, matcher, reason, tc.wantEvent, "Bash", tc.reason)
			}
		})
	}
}

func TestHookRunsAsync_PerTarget(t *testing.T) {
	async := map[string]any{"async": true}
	for name, tc := range map[string]struct {
		target, event        string
		meta                 map[string]any
		async, fireAndForget bool
	}{
		"claude async":           {"claude", "PreToolUse", async, true, false},
		"claude waits":           {"claude", "PreToolUse", nil, false, false},
		"codex SessionEnd waits": {"codex", "SessionEnd", async, false, false},
		"codex async":            {"codex", "Stop", async, true, false},
		"qoder QueryEnd waits":   {"qoder", "QueryEnd", async, false, false},
		"qoder QueryEnd rewake":  {"qoder", "QueryEnd", map[string]any{"asyncRewake": true}, true, false},
		"qoder Stop async":       {"qoder", "Stop", async, true, false},
		"cursor fire and forget": {"cursor", "sessionStart", nil, true, true},
		"cursor ignores async":   {"cursor", "preToolUse", async, false, false},
	} {
		t.Run(name, func(t *testing.T) {
			gotAsync, gotFire := hookRunsAsync(tc.target, tc.event, tc.meta)
			if gotAsync != tc.async || gotFire != tc.fireAndForget {
				t.Errorf("= %v, %v; want %v, %v", gotAsync, gotFire, tc.async, tc.fireAndForget)
			}
		})
	}
}

// A raw SessionStart payload is tested against the matcher: another
// source skips the handler, and a malformed one is a flag mistake.
func TestHookRun_RawSessionStartPayloadIsMatchedOnItsSource(t *testing.T) {
	skipWithoutPOSIXShell(t)
	dir := hookRunProject(t, "name: guard\nevent: SessionStart\nmatcher: compact\ntarget: claude\ncommand: 'touch ran'\n")
	for body, wantErr := range map[string]bool{`{"source":"startup"}`: false, `{"source":1}`: true, `{}`: true} {
		payload := filepath.Join(dir, "session.json")
		writeFile(t, payload, body)

		out, err := runHookRun(t, "guard", "--payload", payload)

		if wantErr && errs.CodeOf(err) != errs.CodeFlagConflict {
			t.Errorf("%s: err = %v, want %s\n%s", body, err, errs.CodeFlagConflict, out)
		}
		if !wantErr && (err != nil || !strings.Contains(out, "does not match")) {
			t.Errorf("%s: err = %v, want the handler skipped\n%s", body, err, out)
		}
		if _, statErr := os.Stat(filepath.Join(dir, "ran")); !os.IsNotExist(statErr) {
			t.Fatalf("%s: the handler ran: %v", body, statErr)
		}
	}
}

// Trae tests a Notification matcher against notification_type, so a
// raw idle_prompt payload skips a permission_prompt hook.
func TestHookRun_TraeNotificationMatcherSkipsAnotherType(t *testing.T) {
	skipWithoutPOSIXShell(t)
	dir := hookRunProject(t, "name: guard\nevent: Notification\nmatcher: permission_prompt\ncommand: 'touch ran'\n")
	writeFile(t, filepath.Join(dir, "agnostic-ai.yaml"), "version: 1\ntargets: [trae]\n")
	payload := filepath.Join(dir, "notification.json")
	writeFile(t, payload, `{"hook_event_name":"Notification","notification_type":"idle_prompt"}`)

	out, err := runHookRun(t, "guard", "--payload", payload)

	if err != nil || !strings.Contains(out, "does not match idle_prompt") {
		t.Errorf("err = %v, want the hook skipped on idle_prompt\n%s", err, out)
	}
	if _, statErr := os.Stat(filepath.Join(dir, "ran")); !os.IsNotExist(statErr) {
		t.Errorf("the handler ran on another notification type: %v", statErr)
	}
}

// An if rule that tests a field the payload leaves out or sends as
// another type is a flag mistake, and no target is counted.
func TestHookRun_IfRuleFieldOfAnotherTypeIsAFlagError(t *testing.T) {
	skipWithoutPOSIXShell(t)
	for _, tc := range []struct{ targets, rule, body string }{
		{"[claude, qoder, codex]", "Bash(git:*)", `{"tool_name":"Bash","tool_input":{"command":1}}`},
		{"[claude, codex]", "Edit(src/**)", `{"tool_name":"Write","tool_input":{}}`},
		{"[qoder, codex]", "Bash(git*)", `{"tool_name":"Bash","tool_input":{}}`},
		{"[qoder, codex]", "Edit(*.ts)", `{"tool_name":"Edit","tool_input":{"file_path":["a.ts"]}}`},
		{"[claude, codex]", "Bash", `{}`},
		{"[claude, codex]", "Bash", `{"tool_name":null}`},
		{"[qoder, codex]", "Bash", `{}`},
		{"[qoder, codex]", "Bash", `{"tool_name":null}`},
	} {
		dir := hookRunProject(t, "name: guard\nevent: PreToolUse\nif: '"+tc.rule+"'\ncommand: 'touch ran'\n")
		writeFile(t, filepath.Join(dir, "agnostic-ai.yaml"), "version: 1\ntargets: "+tc.targets+"\n")
		payload := filepath.Join(dir, "call.json")
		writeFile(t, payload, tc.body)

		var stdout bytes.Buffer
		root := NewRootCmd("test")
		root.SetOut(&stdout)
		root.SetErr(io.Discard)
		root.SetArgs([]string{"hook", "run", "guard", "--payload", payload, "--format", "json"})
		err := root.Execute()

		if errs.CodeOf(err) != errs.CodeFlagConflict {
			t.Errorf("%s on %s: err = %v, want %s", tc.rule, tc.body, err, errs.CodeFlagConflict)
		}
		var report struct {
			Targets []struct {
				Target  string `json:"target"`
				Counted bool   `json:"counted"`
			} `json:"targets"`
		}
		if jsonErr := json.Unmarshal(stdout.Bytes(), &report); jsonErr != nil {
			t.Fatalf("%s: stdout must be one JSON object: %v\n%s", tc.rule, jsonErr, stdout.String())
		}
		for _, r := range report.Targets {
			if r.Counted {
				t.Errorf("%s on %s: %s was counted", tc.rule, tc.body, r.Target)
			}
		}
		if _, statErr := os.Stat(filepath.Join(dir, "ran")); !os.IsNotExist(statErr) {
			t.Errorf("%s on %s: a handler ran: %v", tc.rule, tc.body, statErr)
		}
	}
}

func TestHookRun_CodexCompactionMatchesPayloadTrigger(t *testing.T) {
	skipWithoutPOSIXShell(t)
	for _, event := range []string{"PreCompact", "PostCompact"} {
		for _, tc := range []struct {
			name, matcher, payload string
			runs, invalid          bool
		}{
			{"manual trigger", "manual", `{"trigger":"manual"}`, true, false},
			{"automatic trigger", "manual", `{"trigger":"auto"}`, false, false},
			{"missing trigger", "manual", `{}`, false, true},
			{"non-string trigger", "manual", `{"trigger":42}`, false, true},
			{"wildcard without trigger", "*", `{}`, true, false},
		} {
			t.Run(event+"/"+tc.name, func(t *testing.T) {
				dir := hookRunProject(t, "name: guard\nevent: "+event+"\nmatcher: '"+tc.matcher+"'\ncommand: 'touch ran'\n")
				payload := filepath.Join(dir, "compact.json")
				writeFile(t, payload, tc.payload)
				args := []string{"guard", "--payload", payload}
				// For bad input, also queue Claude's handler before checking Codex.
				if !tc.invalid {
					args = append(args, "--target", "codex")
				}
				out, err := runHookRun(t, args...)
				if tc.invalid {
					if errs.CodeOf(err) != errs.CodeFlagConflict || !strings.Contains(err.Error(), "trigger") {
						t.Errorf("err = %v, want %s naming trigger", err, errs.CodeFlagConflict)
					}
				} else if err != nil {
					t.Errorf("hook run: %v\n%s", err, out)
				} else if !tc.runs && !strings.Contains(out, "does not match auto") {
					t.Errorf("missing reason the handler was skipped: %s", out)
				}
				_, err = os.Stat(filepath.Join(dir, "ran"))
				if (tc.runs && err != nil) || (!tc.runs && !os.IsNotExist(err)) {
					t.Errorf("handler marker: %v, should run = %t", err, tc.runs)
				}
			})
		}
	}
}
