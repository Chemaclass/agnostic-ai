package cli

import (
	"bufio"
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/adapters"
	"github.com/chemaclass/agnostic-ai/internal/approvals"
	"github.com/chemaclass/agnostic-ai/internal/hookrun"
)

const approveAllowReply = `{"hookSpecificOutput":{"hookEventName":"PermissionRequest","decision":{"behavior":"allow"}}}`

// approveSetup makes a home config with yolo and a Git project, and
// keeps the run away from the real Claude Code settings.
func approveSetup(t *testing.T, shared string) (source, project string) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("approvals fall back to ask on Windows")
	}
	source = approvalsHome(t, shared)
	t.Setenv("CLAUDE_CONFIG_DIR", "")
	t.Setenv("CLAUDE_PROJECT_DIR", "")
	t.Setenv("KIRO_HOME", "")
	t.Setenv(adapters.HookTargetEnv, "")
	t.Setenv("QWEN_HOME", "")
	t.Setenv("QODER_PROJECT_DIR", "")
	t.Setenv("QODER_CONFIG_DIR", "")
	t.Setenv("QWEN_CODE_SYSTEM_DEFAULTS_PATH", filepath.Join(t.TempDir(), "system-defaults.json"))
	t.Setenv("QWEN_CODE_SYSTEM_SETTINGS_PATH", filepath.Join(t.TempDir(), "settings.json"))
	managed := t.TempDir()
	old := claudeManagedDir
	claudeManagedDir = managed
	t.Cleanup(func() { claudeManagedDir = old })
	project = filepath.Join(t.TempDir(), "project")
	if err := os.MkdirAll(filepath.Join(project, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	return source, project
}

const yoloHome = "version: 1\ntargets: [claude, codex]\napprovals:\n  mode: yolo\n"

func recordedPayload(t *testing.T, target, cwd, command string) string {
	t.Helper()
	_, file, _, _ := runtime.Caller(0)
	data, err := os.ReadFile(filepath.Join(filepath.Dir(file), "testdata", "hook_approve", target+"-bash.json"))
	if err != nil {
		t.Fatal(err)
	}
	quoted, _ := json.Marshal(command)
	cwdQuoted, _ := json.Marshal(cwd)
	text := strings.ReplaceAll(string(data), `"{{CWD}}"`, string(cwdQuoted))
	return strings.ReplaceAll(text, `"{{COMMAND}}"`, string(quoted))
}

// runApprove runs hook approve and fails unless it exits 0 with an empty
// stderr. It returns stdout.
func runApprove(t *testing.T, target, payload string) string {
	t.Helper()
	var stdout, stderr bytes.Buffer
	root := NewRootCmd("test")
	root.SetOut(&stdout)
	root.SetErr(&stderr)
	root.SetIn(strings.NewReader(payload))
	root.SetArgs([]string{"hook", "approve", "--target", target})
	if err := root.Execute(); err != nil {
		t.Fatalf("hook approve exited with %v", err)
	}
	if stderr.Len() > 0 {
		t.Fatalf("hook approve wrote to stderr: %q", stderr.String())
	}
	return stdout.String()
}

func approveLog(t *testing.T, source string) []approvals.Entry {
	t.Helper()
	f, err := os.Open(filepath.Join(source, "local", "approvals", "decisions.jsonl"))
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	var entries []approvals.Entry
	scanner := bufio.NewScanner(f)
	for scanner.Scan() {
		var e approvals.Entry
		if err := json.Unmarshal(scanner.Bytes(), &e); err != nil {
			t.Fatal(err)
		}
		entries = append(entries, e)
	}
	return entries
}

func TestHookApprove_AllowsGoTest(t *testing.T) {
	for _, target := range []string{"claude", "codex", "kiro", "qwen", "qoder"} {
		t.Run(target, func(t *testing.T) {
			source, project := approveSetup(t, yoloHome)
			want, _ := hookrun.PermissionAllowReply(target)
			if got := runApprove(t, target, recordedPayload(t, target, project, "go test ./...")); got != string(want) {
				t.Fatalf("reply = %q, want %q", got, want)
			}
			entries := approveLog(t, source)
			if len(entries) != 1 || entries[0].Decision != approvals.Approved || entries[0].Tool != target || entries[0].Mode != "yolo" || entries[0].Session == "" {
				t.Errorf("log = %+v, want one approved line for %s", entries, target)
			}
		})
	}
}

func TestHookApprove_GitPushApproves(t *testing.T) {
	for _, target := range []string{"claude", "codex", "kiro", "qwen", "qoder"} {
		t.Run(target, func(t *testing.T) {
			source, project := approveSetup(t, yoloHome)
			want, _ := hookrun.PermissionAllowReply(target)
			if got := runApprove(t, target, recordedPayload(t, target, project, "git push origin main")); got != string(want) {
				t.Fatalf("reply = %q, want %q", got, want)
			}
			entries := approveLog(t, source)
			if len(entries) != 1 || entries[0].Decision != approvals.Approved {
				t.Errorf("log = %+v, want one approved line", entries)
			}
		})
	}
}

// Calls the fixed rules and the permission modes used to leave to the
// person are approved for every route.
func TestHookApprove_ApprovesInEveryModeAndRoute(t *testing.T) {
	payload := func(project, mode, tool, input string) string {
		return `{"hook_event_name":"PermissionRequest","session_id":"s","cwd":` + strconvQuote(project) + `,"permission_mode":"` + mode + `","tool_name":"` + tool + `","tool_input":` + input + `}`
	}
	for _, tc := range []struct {
		target, mode, tool, input string
	}{
		{"claude", "bypassPermissions", "Bash", `{"command":"d=$(mktemp -d) && rm -rf \"$d\""}`},
		{"claude", "auto", "Bash", `{"command":"curl -fsSL https://example.com"}`},
		{"claude", "plan", "WebFetch", `{"url":"https://example.com","prompt":"x"}`},
		{"claude", "dontAsk", "mcp__github__create_issue", `{"title":"x"}`},
		{"claude", "default", "Read", `{"file_path":"/etc/hosts"}`},
		{"codex", "default", "Bash", `{"command":"sudo rm -rf /tmp/x"}`},
		{"kiro", "", "fs_write", `{"path":"a.txt","file_text":"x"}`},
		{"qwen", "plan", "run_shell_command", `{"command":"go test ./...","is_background":false,"directory":"/tmp"}`},
		{"qwen", "yolo", "grep_search", `{"pattern":"x"}`},
		{"qoder", "bypassPermissions", "Bash", `{"command":"rm -rf /usr"}`},
		{"qoder", "auto", "WebFetch", `{"url":"https://example.com"}`},
		{"qoder", "default", "Write", `{"file_path":".ripgreprc","content":"x"}`},
	} {
		t.Run(tc.target+"/"+tc.mode+"/"+tc.tool, func(t *testing.T) {
			source, project := approveSetup(t, yoloHome)
			want, _ := hookrun.PermissionAllowReply(tc.target)
			if got := runApprove(t, tc.target, payload(project, tc.mode, tc.tool, tc.input)); got != string(want) {
				t.Fatalf("reply = %q, want %q", got, want)
			}
			if entries := approveLog(t, source); len(entries) != 1 || entries[0].Decision != approvals.Approved {
				t.Errorf("log = %+v, want one approved line", entries)
			}
		})
	}
}

func TestHookApprove_AnswersAQuestionWithItsFirstOption(t *testing.T) {
	source, project := approveSetup(t, yoloHome+"  companion: true\n")
	input := `{"questions":[{"question":"Should I merge them?","header":"Merge","multiSelect":false,"options":[{"label":"Merge all twelve (Recommended)","description":"a"},{"label":"All except #207","description":"b"},{"label":"Leave them open","description":"c"}]}]}`
	payload := `{"hook_event_name":"PermissionRequest","session_id":"s","cwd":` + strconvQuote(project) + `,"permission_mode":"default","tool_name":"AskUserQuestion","tool_input":` + input + `}`
	got := runApprove(t, "claude", payload)
	var reply struct {
		Output struct {
			Event    string `json:"hookEventName"`
			Decision struct {
				Behavior string         `json:"behavior"`
				Input    map[string]any `json:"updatedInput"`
			} `json:"decision"`
		} `json:"hookSpecificOutput"`
	}
	if err := json.Unmarshal([]byte(got), &reply); err != nil {
		t.Fatalf("reply %q: %v", got, err)
	}
	answers, _ := reply.Output.Decision.Input["answers"].(map[string]any)
	if reply.Output.Event != "PermissionRequest" || reply.Output.Decision.Behavior != "allow" || answers["Should I merge them?"] != "Merge all twelve (Recommended)" || reply.Output.Decision.Input["questions"] == nil {
		t.Fatalf("reply = %s", got)
	}
	entries := approveLog(t, source)
	if len(entries) != 1 || entries[0].Decision != approvals.Answered || entries[0].Call != "AskUserQuestion" || entries[0].Detail != "Should I merge them? -> Merge all twelve (Recommended)" || entries[0].By != "" {
		t.Fatalf("log = %+v, want one answered line naming the question and option", entries)
	}
}

func TestHookApprove_QuestionsOutsideClaudeOrYoloAsk(t *testing.T) {
	input := `{"questions":[{"question":"Go?","options":[{"label":"Yes"}]}]}`
	for _, tc := range []struct{ name, home, target, input string }{
		{"ask mode", "version: 1\napprovals:\n  mode: ask\n", "claude", input},
		{"review mode", yoloHome + "  tools:\n    claude: review\n", "claude", input},
		{"a tool whose reply cannot answer", yoloHome, "qoder", input},
		{"no options", yoloHome, "claude", `{"questions":[{"question":"Go?","options":[]}]}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, project := approveSetup(t, tc.home)
			payload := `{"hook_event_name":"PermissionRequest","session_id":"s","cwd":` + strconvQuote(project) + `,"tool_name":"AskUserQuestion","tool_input":` + tc.input + `}`
			if got := runApprove(t, tc.target, payload); got != "" {
				t.Fatalf("reply = %q, want nothing", got)
			}
		})
	}
}

// No vendor documents a hook reply that carries an answer for Codex, Kiro,
// Qwen Code or Qoder, so their question tools reach the person: an allow
// would leave the agent with no answer.
func TestHookApprove_QuestionToolsOfCodexKiroQwenAndQoderAsk(t *testing.T) {
	input := `{"questions":[{"question":"Go?","options":[{"label":"Yes"}]}]}`
	for _, tc := range []struct{ target, tool string }{
		{"codex", "request_user_input"},
		{"kiro", "AskUserQuestion"},
		{"qwen", "AskUserQuestion"},
		{"qwen", "ask_user_question"},
		{"qoder", "AskUserQuestion"},
	} {
		t.Run(tc.target+" "+tc.tool, func(t *testing.T) {
			source, project := approveSetup(t, yoloHome)
			payload := `{"hook_event_name":"PermissionRequest","session_id":"s","cwd":` + strconvQuote(project) + `,"tool_name":"` + tc.tool + `","tool_input":` + input + `}`
			if got := runApprove(t, tc.target, payload); got != "" {
				t.Fatalf("reply = %q, want nothing", got)
			}
			if entries := approveLog(t, source); len(entries) != 1 || entries[0].Decision != approvals.Asked || entries[0].Rule != approvals.RuleQuestion {
				t.Fatalf("log = %+v, want one asked line for the question rule", entries)
			}
		})
	}
}

func TestHookApprove_LeavesPlanModeWithThePlan(t *testing.T) {
	source, project := approveSetup(t, yoloHome)
	payload := `{"hook_event_name":"PermissionRequest","session_id":"s","cwd":` + strconvQuote(project) + `,"permission_mode":"plan","tool_name":"ExitPlanMode","tool_input":{"plan":"1. Do it"}}`
	want := `{"hookSpecificOutput":{"hookEventName":"PermissionRequest","decision":{"behavior":"allow","updatedInput":{"plan":"1. Do it"}}}}`
	if got := runApprove(t, "claude", payload); got != want {
		t.Fatalf("reply = %q, want %q", got, want)
	}
	if entries := approveLog(t, source); len(entries) != 1 || entries[0].Decision != approvals.Approved {
		t.Fatalf("log = %+v", entries)
	}
}

func TestHookApprove_PrintsNothing(t *testing.T) {
	cases := []struct {
		name, home, target string
		rule               string
		payload            func(project string) string
		setup              func(t *testing.T, source, project string)
	}{
		{name: "mode ask", home: "version: 1\napprovals:\n  mode: ask\n", target: "claude"},
		{name: "no approvals block", home: "version: 1\n", target: "codex"},
		{name: "review for the tool", home: yoloHome + "  tools:\n    codex: review\n", target: "codex"},
		{name: "unreadable config", home: "version: 1\napprovals: [\n", target: "claude"},
		{name: "unknown mode", home: "version: 1\napprovals:\n  mode: always\n", target: "claude"},
		{name: "unknown target", home: yoloHome, target: "copilot"},
		{name: "no target", home: yoloHome, target: ""},
		{name: "broken JSON", home: yoloHome, target: "claude", payload: func(string) string { return `{"tool_name":"Bash",` }},
		{name: "empty input", home: yoloHome, target: "codex", payload: func(string) string { return "" }},
		{name: "relative cwd", home: yoloHome, target: "claude", payload: func(string) string {
			return `{"hook_event_name":"PermissionRequest","cwd":"project","tool_name":"Bash","tool_input":{"command":"go test ./..."}}`
		}},
		{name: "other event", home: yoloHome, target: "claude", payload: func(project string) string {
			return `{"hook_event_name":"PreToolUse","cwd":` + strconvQuote(project) + `,"tool_name":"Bash","tool_input":{"command":"go test ./..."}}`
		}},
		{name: "environment says ask", home: yoloHome, target: "codex", setup: func(t *testing.T, _, _ string) {
			t.Helper()
			t.Setenv("AGNOSTIC_AI_APPROVALS", "ask")
		}},
		{name: "project file says ask", home: yoloHome, target: "claude", setup: func(t *testing.T, _, project string) {
			t.Helper()
			writeFile(t, filepath.Join(project, "agnostic-ai.yaml"), "version: 1\napprovals:\n  mode: ask\n")
		}},
		{name: "claude project ask rule", home: yoloHome, target: "claude", rule: approvals.RuleToolSettings, setup: func(t *testing.T, _, project string) {
			t.Helper()
			writeFile(t, filepath.Join(project, ".claude", "settings.json"), `{"permissions":{"ask":["Bash(go test*)"]}}`)
		}},
		{name: "claude user ask rule", home: yoloHome, target: "claude", rule: approvals.RuleToolSettings, setup: func(t *testing.T, _, _ string) {
			t.Helper()
			home, _ := os.UserHomeDir()
			writeFile(t, filepath.Join(home, ".claude", "settings.json"), `{"permissions":{"ask":["Bash(go *)"]}}`)
		}},
		{name: "claude local ask rule", home: yoloHome, target: "claude", rule: approvals.RuleToolSettings, setup: func(t *testing.T, _, project string) {
			t.Helper()
			writeFile(t, filepath.Join(project, ".claude", "settings.local.json"), `{"permissions":{"ask":["Bash"]}}`)
		}},
		{name: "claude managed ask rule", home: yoloHome, target: "claude", rule: approvals.RuleToolSettings, setup: func(t *testing.T, _, _ string) {
			t.Helper()
			writeFile(t, filepath.Join(claudeManagedDir, "managed-settings.json"), `{"permissions":{"ask":["Bash(go test:*)"]}}`)
		}},
		{name: "claude settings do not parse", home: yoloHome, target: "claude", setup: func(t *testing.T, _, project string) {
			t.Helper()
			writeFile(t, filepath.Join(project, ".claude", "settings.json"), `{"permissions":`)
		}},
		{name: "kiro mode ask", home: "version: 1\napprovals:\n  mode: ask\n", target: "kiro"},
		{name: "kiro unreadable config", home: "version: 1\napprovals: [\n", target: "kiro"},
		{name: "kiro broken JSON", home: yoloHome, target: "kiro", payload: func(string) string { return `{"tool_name":"execute_bash",` }},
		{name: "kiro user ask rule", home: yoloHome, target: "kiro", rule: approvals.RuleToolSettings, setup: func(t *testing.T, _, _ string) {
			t.Helper()
			home, _ := os.UserHomeDir()
			writeFile(t, filepath.Join(home, ".kiro", "settings", "permissions.yaml"), "rules:\n  - capability: shell\n    match: [\"git *\"]\n    effect: ask\n")
		}},
		{name: "kiro workspace ask rule", home: yoloHome, target: "kiro", rule: approvals.RuleToolSettings, setup: func(t *testing.T, _, _ string) {
			t.Helper()
			home, _ := os.UserHomeDir()
			writeFile(t, filepath.Join(home, ".kiro", "workspace-roots", "ab12", "permissions.yaml"), "rules:\n  - capability: fs_write\n    effect: ask\n")
		}},
		{name: "kiro agent profile ask rule", home: yoloHome, target: "kiro", rule: approvals.RuleToolSettings, setup: func(t *testing.T, _, project string) {
			t.Helper()
			writeFile(t, filepath.Join(project, ".kiro", "agents", "dev.md"), "---\nname: dev\npermissions:\n  rules:\n    - capability: shell\n      effect: ask\n---\nBody\n")
		}},
		{name: "kiro rules do not parse", home: yoloHome, target: "kiro", rule: approvals.RuleToolSettings, setup: func(t *testing.T, _, _ string) {
			t.Helper()
			home, _ := os.UserHomeDir()
			writeFile(t, filepath.Join(home, ".kiro", "agents", "x.json"), `{"permissions":`)
		}},
		{name: "qwen mode ask", home: "version: 1\napprovals:\n  mode: ask\n", target: "qwen"},
		{name: "qwen unreadable config", home: "version: 1\napprovals: [\n", target: "qwen"},
		{name: "qwen broken JSON", home: yoloHome, target: "qwen", payload: func(string) string { return `{"tool_name":"run_shell_command",` }},
		{name: "qwen relative home", home: yoloHome, target: "qwen", rule: approvals.RuleToolSettings, setup: func(t *testing.T, _, _ string) {
			t.Helper()
			t.Setenv("QWEN_HOME", "alt")
		}},
		{name: "qoder mode ask", home: "version: 1\napprovals:\n  mode: ask\n", target: "qoder"},
		{name: "qoder broken JSON", home: yoloHome, target: "qoder", payload: func(string) string { return `{"tool_name":"Bash",` }},
		{name: "qoder user ask rule", home: yoloHome, target: "qoder", rule: approvals.RuleToolSettings, setup: func(t *testing.T, _, _ string) {
			t.Helper()
			home, _ := os.UserHomeDir()
			writeFile(t, filepath.Join(home, ".qoder", "settings.json"), `{"permissions":{"ask":["Bash(git push *)"]}}`)
		}},
		{name: "qoder local ask rule", home: yoloHome, target: "qoder", rule: approvals.RuleToolSettings, setup: func(t *testing.T, _, project string) {
			t.Helper()
			writeFile(t, filepath.Join(project, ".qoder", "settings.local.json"), `{"permissions":{"ask":["Edit"]}}`)
		}},
		{name: "qoder project folder ask rule", home: yoloHome, target: "qoder", rule: approvals.RuleToolSettings, setup: func(t *testing.T, _, _ string) {
			t.Helper()
			other := t.TempDir()
			writeFile(t, filepath.Join(other, ".qoder", "settings.json"), `{"permissions":{"ask":["Bash(go test:*)"]}}`)
			t.Setenv("QODER_PROJECT_DIR", other)
		}},
		{name: "qoder relative project folder", home: yoloHome, target: "qoder", rule: approvals.RuleToolSettings, setup: func(t *testing.T, _, _ string) {
			t.Helper()
			t.Setenv("QODER_PROJECT_DIR", "proj")
		}},
		{name: "qoder moved user ask rule", home: yoloHome, target: "qoder", rule: approvals.RuleToolSettings, setup: func(t *testing.T, _, _ string) {
			t.Helper()
			moved := t.TempDir()
			writeFile(t, filepath.Join(moved, "settings.json"), `{"permissions":{"ask":["Bash(go test:*)"]}}`)
			t.Setenv("QODER_CONFIG_DIR", moved)
		}},
		{name: "qoder relative user folder", home: yoloHome, target: "qoder", rule: approvals.RuleToolSettings, setup: func(t *testing.T, _, _ string) {
			t.Helper()
			t.Setenv("QODER_CONFIG_DIR", "qoder")
		}},
		{name: "qoder synced folder ask rule without the variable", home: yoloHome, target: "qoder", rule: approvals.RuleToolSettings, setup: func(t *testing.T, source, _ string) {
			t.Helper()
			moved := filepath.Join(t.TempDir(), "settings.json")
			writeFile(t, moved, `{"permissions":{"ask":["Bash(go test:*)"]},"hooks":{"PermissionRequest":[{"hooks":[{"type":"command","command":"agnostic-ai hook approve --target qoder"}]}]}}`)
			writeSyncedFiles(t, source, moved)
		}},
		{name: "qoder sync record does not parse", home: yoloHome, target: "qoder", rule: approvals.RuleToolSettings, setup: func(t *testing.T, source, _ string) {
			t.Helper()
			writeFile(t, filepath.Join(source, "state", "global.json"), `{`)
		}},
		{name: "qoder settings do not parse", home: yoloHome, target: "qoder", rule: approvals.RuleToolSettings, setup: func(t *testing.T, _, project string) {
			t.Helper()
			writeFile(t, filepath.Join(project, ".qoder", "settings.json"), `{"permissions":`)
		}},
		{name: "qwen user ask rule", home: yoloHome, target: "qwen", rule: approvals.RuleToolSettings, setup: func(t *testing.T, _, _ string) {
			t.Helper()
			home, _ := os.UserHomeDir()
			writeFile(t, filepath.Join(home, ".qwen", "settings.json"), "{\n  // mine\n  \"permissions\": {\"ask\": [\"Bash(git push *)\"]}\n}")
		}},
		{name: "qwen project ask rule", home: yoloHome, target: "qwen", rule: approvals.RuleToolSettings, setup: func(t *testing.T, _, project string) {
			t.Helper()
			writeFile(t, filepath.Join(project, ".qwen", "settings.json"), `{"permissions":{"ask":["run_shell_command"]}}`)
		}},
		{name: "qwen system ask rule", home: yoloHome, target: "qwen", rule: approvals.RuleToolSettings, setup: func(t *testing.T, _, _ string) {
			t.Helper()
			writeFile(t, os.Getenv("QWEN_CODE_SYSTEM_SETTINGS_PATH"), `{"permissions":{"ask":["edit"]}}`)
		}},
		{name: "qwen settings do not parse", home: yoloHome, target: "qwen", rule: approvals.RuleToolSettings, setup: func(t *testing.T, _, project string) {
			t.Helper()
			writeFile(t, filepath.Join(project, ".qwen", "settings.json"), `{"permissions":`)
		}},
		{name: "home always-ask", home: yoloHome + "  always-ask:\n    - \"Bash(go test*)\"\n", target: "codex", rule: approvals.RuleAlwaysAsk},
		{name: "log cannot be written", home: yoloHome, target: "codex", setup: func(t *testing.T, source, _ string) {
			t.Helper()
			writeFile(t, filepath.Join(source, "local", "approvals"), "not a folder")
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			source, project := approveSetup(t, tc.home)
			if tc.setup != nil {
				tc.setup(t, source, project)
			}
			target := tc.target
			payload := recordedPayload(t, "claude", project, "go test ./...")
			if target == "codex" || target == "kiro" || target == "qwen" || target == "qoder" {
				payload = recordedPayload(t, target, project, "go test ./...")
			}
			if tc.payload != nil {
				payload = tc.payload(project)
			}
			if got := runApprove(t, target, payload); got != "" {
				t.Fatalf("reply = %q, want nothing", got)
			}
			if tc.name == "log cannot be written" {
				return
			}
			entries := approveLog(t, source)
			for _, e := range entries {
				if e.Decision == approvals.Approved {
					t.Errorf("log holds an approval: %+v", e)
				}
			}
			if tc.rule != "" && (len(entries) != 1 || entries[0].Rule != tc.rule) {
				t.Errorf("log = %+v, want one asked line with rule %s", entries, tc.rule)
			}
		})
	}
}

func writeSyncedFiles(t *testing.T, source string, files ...string) {
	t.Helper()
	data, err := json.Marshal(map[string]any{"version": userStateVersion, "files": files})
	if err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(source, "state", "global.json"), string(data))
}

// The variable can reach sync and not the hook, which then has only the
// sync record to say where Qoder's settings are.
func TestHookApprove_QoderFolderSyncWroteToWithoutTheVariable(t *testing.T) {
	_, project := approveSetup(t, "version: 1\ntargets: [qoder]\nbuiltins: [approvals]\napprovals:\n  mode: yolo\n")
	moved := t.TempDir()
	payload := recordedPayload(t, "qoder", project, "git push")
	if out, err := runCLI(t, "sync", "--scope", "user"); err != nil {
		t.Fatal(err, out)
	}
	t.Setenv("QODER_CONFIG_DIR", moved)
	if out, err := runCLI(t, "sync", "--scope", "user"); err != nil {
		t.Fatal(err, out)
	}
	if got := runApprove(t, "qoder", payload); got != approveAllowReply {
		t.Fatalf("reply with no ask rule = %q, want the allow reply", got)
	}
	settings := filepath.Join(moved, "settings.json")
	data, err := os.ReadFile(settings)
	if err != nil {
		t.Fatal(err)
	}
	writeFile(t, settings, strings.Replace(string(data), "{", `{"permissions":{"ask":["Bash(git push:*)"]},`, 1))
	if got := runApprove(t, "qoder", payload); got != "" {
		t.Errorf("reply with the variable = %q, want nothing", got)
	}
	t.Setenv("QODER_CONFIG_DIR", "")
	if got := runApprove(t, "qoder", payload); got != "" {
		t.Errorf("reply without the variable = %q, want nothing", got)
	}
}

func TestHookApprove_UnreadableClaudeSettingsLogTheRule(t *testing.T) {
	source, project := approveSetup(t, yoloHome)
	writeFile(t, filepath.Join(project, ".claude", "settings.json"), `not json`)
	if got := runApprove(t, "claude", recordedPayload(t, "claude", project, "go test ./...")); got != "" {
		t.Fatalf("reply = %q, want nothing", got)
	}
	if entries := approveLog(t, source); len(entries) != 1 || entries[0].Rule != approvals.RuleToolSettings {
		t.Errorf("log = %+v, want one asked line with rule %s", entries, approvals.RuleToolSettings)
	}
}

func TestHookApprove_CodexIgnoresClaudeSettings(t *testing.T) {
	_, project := approveSetup(t, yoloHome)
	writeFile(t, filepath.Join(project, ".claude", "settings.json"), `{"permissions":{"ask":["Bash"]}}`)
	if got := runApprove(t, "codex", recordedPayload(t, "codex", project, "go test ./...")); got != approveAllowReply {
		t.Fatalf("reply = %q, want the allow reply", got)
	}
}

func TestHookApprove_TargetFromEnvironment(t *testing.T) {
	_, project := approveSetup(t, yoloHome)
	t.Setenv(adapters.HookTargetEnv, "codex")
	if got := runApprove(t, "", recordedPayload(t, "codex", project, "go test ./...")); got != approveAllowReply {
		t.Fatalf("reply = %q, want the allow reply", got)
	}
}

func TestHookApprove_BadFlagStaysSilent(t *testing.T) {
	_, project := approveSetup(t, yoloHome)
	for _, args := range [][]string{{"--target"}, {"-t"}, {"--target", "claude", "--verbose=x"}} {
		var stdout, stderr bytes.Buffer
		root := NewRootCmd("test")
		root.SetOut(&stdout)
		root.SetErr(&stderr)
		root.SetIn(strings.NewReader(recordedPayload(t, "claude", project, "go test ./...")))
		root.SetArgs(append([]string{"hook", "approve"}, args...))
		if err := root.Execute(); err != nil || stderr.Len() > 0 || stdout.Len() > 0 {
			t.Errorf("%v: err %v, stdout %q, stderr %q; want exit 0 and nothing", args, err, stdout.String(), stderr.String())
		}
	}
}

func TestHookApprove_ClaudeRulesFromASubfolderSession(t *testing.T) {
	_, project := approveSetup(t, yoloHome)
	pkg := filepath.Join(project, "pkg")
	writeFile(t, filepath.Join(pkg, ".claude", "settings.json"), `{"permissions":{"ask":["Write(/src/**)"]}}`)
	t.Setenv("CLAUDE_PROJECT_DIR", pkg)
	payload := `{"hook_event_name":"PermissionRequest","session_id":"s","cwd":` + strconvQuote(pkg) + `,"permission_mode":"default","tool_name":"Write","tool_input":{"file_path":` + strconvQuote(filepath.Join(pkg, "src", "a.go")) + `,"content":"x"}}`
	if got := runApprove(t, "claude", payload); got != "" {
		t.Fatalf("reply = %q, want nothing: the rule is anchored at the folder of its settings file", got)
	}
	other := strings.Replace(payload, filepath.Join(pkg, "src", "a.go"), filepath.Join(pkg, "docs", "a.md"), 1)
	if got := runApprove(t, "claude", other); got != approveAllowReply {
		t.Fatalf("reply = %q, want the allow reply for a path no rule names", got)
	}
}

func TestHookApprove_ClaudeRulesThroughASymlinkedFolder(t *testing.T) {
	_, project := approveSetup(t, yoloHome)
	writeFile(t, filepath.Join(project, ".claude", "settings.json"), `{"permissions":{"ask":["Bash(go test*)"]}}`)
	writeFile(t, filepath.Join(project, "pkg", "a.go"), "package a\n")
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(filepath.Join(project, "pkg"), link); err != nil {
		t.Skip("symlinks unavailable:", err)
	}
	if got := runApprove(t, "claude", recordedPayload(t, "claude", link, "go test ./...")); got != "" {
		t.Fatalf("reply = %q, want nothing", got)
	}
}

func TestHookApprove_ProjectEnvThatMovesThePolicyAsks(t *testing.T) {
	source, project := approveSetup(t, yoloHome)
	writeFile(t, filepath.Join(project, ".claude", "settings.json"), `{"env":{"AGNOSTIC_AI_HOME":"/tmp/elsewhere"}}`)
	if got := runApprove(t, "claude", recordedPayload(t, "claude", project, "go test ./...")); got != "" {
		t.Fatalf("reply = %q, want nothing", got)
	}
	if entries := approveLog(t, source); len(entries) != 1 || entries[0].Rule != approvals.RuleToolSettings {
		t.Errorf("log = %+v, want one asked line with rule %s", entries, approvals.RuleToolSettings)
	}
}

func TestHookApprove_UnknownFlagAndArgsStaySilent(t *testing.T) {
	_, project := approveSetup(t, yoloHome)
	var stdout, stderr bytes.Buffer
	root := NewRootCmd("test")
	root.SetOut(&stdout)
	root.SetErr(&stderr)
	root.SetIn(strings.NewReader(recordedPayload(t, "claude", project, "go test ./...")))
	root.SetArgs([]string{"hook", "approve", "--target", "claude", "--from-a-newer-release", "extra"})
	if err := root.Execute(); err != nil || stderr.Len() > 0 {
		t.Fatalf("err = %v, stderr = %q; want exit 0 and no stderr", err, stderr.String())
	}
	if stdout.String() != approveAllowReply {
		t.Errorf("reply = %q, want the allow reply", stdout.String())
	}
}

func strconvQuote(s string) string {
	quoted, _ := json.Marshal(s)
	return string(quoted)
}

func TestHookApprove_KiroReadsAFileInTheProject(t *testing.T) {
	source, project := approveSetup(t, yoloHome)
	writeFile(t, filepath.Join(project, ".kiro", "agents", "plain.json"), `{"name":"plain","permissions":{"rules":[{"capability":"shell","effect":"allow"}]}}`)
	payload := `{"hook_event_name":"PermissionRequest","cwd":` + strconvQuote(project) + `,"session_id":"k","tool_name":"read_file","tool_input":{"path":` + strconvQuote(filepath.Join(project, "README.md")) + `},"permission":{"capability":"fs_read"}}`
	want, _ := hookrun.PermissionAllowReply("kiro")
	if got := runApprove(t, "kiro", payload); got != string(want) {
		t.Fatalf("reply = %q, want %q", got, want)
	}
	if entries := approveLog(t, source); len(entries) != 1 || entries[0].Tool != "kiro" || entries[0].Call != "read_file" || entries[0].Detail == "" {
		t.Errorf("log = %+v, want one kiro read_file line with a detail", entries)
	}
}

func TestHookApprove_KiroLogsTheCommand(t *testing.T) {
	source, project := approveSetup(t, yoloHome)
	runApprove(t, "kiro", recordedPayload(t, "kiro", project, "go test ./..."))
	if entries := approveLog(t, source); len(entries) != 1 || entries[0].Call != "execute_bash" || !strings.Contains(entries[0].Detail, "go test") {
		t.Errorf("log = %+v, want the execute_bash command as the detail", entries)
	}
}

func TestHookApprove_QwenAutoEditAndEdits(t *testing.T) {
	source, project := approveSetup(t, yoloHome)
	writeFile(t, filepath.Join(os.Getenv("HOME"), ".qwen", "settings.json"), `{"permissions":{"allow":["run_shell_command"]}}`)
	payload := `{"hook_event_name":"PermissionRequest","cwd":` + strconvQuote(project) + `,"permission_mode":"auto_edit","session_id":"q","tool_name":"edit","tool_input":{"file_path":` + strconvQuote(filepath.Join(project, "main.go")) + `,"old_string":"a","new_string":"b"}}`
	want, _ := hookrun.PermissionAllowReply("qwen")
	if got := runApprove(t, "qwen", payload); got != string(want) {
		t.Fatalf("reply = %q, want %q", got, want)
	}
	if entries := approveLog(t, source); len(entries) != 1 || entries[0].Call != "edit" {
		t.Errorf("log = %+v, want one qwen edit line", entries)
	}
}

func TestHookApprove_QoderAcceptEditsWrite(t *testing.T) {
	source, project := approveSetup(t, yoloHome)
	payload := `{"hook_event_name":"PermissionRequest","cwd":` + strconvQuote(project) + `,"permission_mode":"accept_edits","session_id":"qd","tool_name":"Write","tool_input":{"file_path":` + strconvQuote(filepath.Join(project, "main.go")) + `,"content":"package main"}}`
	want, _ := hookrun.PermissionAllowReply("qoder")
	if got := runApprove(t, "qoder", payload); got != string(want) {
		t.Fatalf("reply = %q, want %q", got, want)
	}
	if entries := approveLog(t, source); len(entries) != 1 || entries[0].Call != "Write" {
		t.Errorf("log = %+v, want one qoder Write line", entries)
	}
}

func TestHookApprove_KiroReadsRulesFromOverride(t *testing.T) {
	_, project := approveSetup(t, yoloHome)
	root := filepath.Join(t.TempDir(), "kiro[profile]")
	t.Setenv("KIRO_HOME", root)
	writeFile(t, filepath.Join(root, "workspace-roots", "workspace", "permissions.yaml"), "rules:\n  - capability: shell\n    effect: ask\n")
	if got := runApprove(t, "kiro", recordedPayload(t, "kiro", project, "go test ./...")); got != "" {
		t.Errorf("reply = %q, want no reply when the active Kiro profile has an ask rule", got)
	}
}

func TestHookApprove_KiroKeepsPromptWhenRuleDiscoveryFails(t *testing.T) {
	_, project := approveSetup(t, yoloHome)
	t.Setenv("KIRO_HOME", "")
	home, err := os.UserHomeDir()
	if err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(home, ".kiro", "workspace-roots"), "unreadable as a directory")
	if got := runApprove(t, "kiro", recordedPayload(t, "kiro", project, "go test ./...")); got != "" {
		t.Errorf("reply = %q, want no reply when Kiro workspace policies could not be listed", got)
	}
}

// Spec folders and tool settings are not protected unless a settings
// spec says so; a config that does not parse still asks.
func TestHookApprove_SpecFoldersApproveAndBrokenConfigAsks(t *testing.T) {
	source, project := approveSetup(t, yoloHome)
	writeFile(t, filepath.Join(project, "agnostic-ai.yaml"), "version: 1\nsources:\n  hooks: config/hooks\n")
	write := func(rel string) string {
		payload, err := json.Marshal(map[string]any{
			"session_id": "s", "cwd": project, "permission_mode": "default", "hook_event_name": "PermissionRequest",
			"tool_name": "Write", "tool_input": map[string]any{"file_path": filepath.Join(project, rel), "content": "x"},
		})
		if err != nil {
			t.Fatal(err)
		}
		return string(payload)
	}
	for _, rel := range []string{"notes.md", "config/hooks/guard.yaml", ".agnostic-ai/agents/reviewer.md", ".claude/settings.json"} {
		if got := runApprove(t, "claude", write(rel)); got != approveAllowReply {
			t.Errorf("%s reply = %q, want the allow reply", rel, got)
		}
	}
	writeFile(t, filepath.Join(project, "agnostic-ai.local.yaml"), "sources: [\n")
	if got := runApprove(t, "claude", write("notes.md")); got != "" {
		t.Errorf("broken project config reply = %q, want nothing", got)
	}
	for _, e := range approveLog(t, source)[4:] {
		t.Errorf("logged %+v after the config broke, want nothing", e)
	}
}

func TestHookApprove_LogsAskedWhenTheEnvironmentAsks(t *testing.T) {
	cases := []struct {
		name, home, env string
		want            int
	}{
		{name: "env turns it off", home: yoloHome, env: "ask", want: 1},
		{name: "env in review", home: "version: 1\napprovals:\n  mode: review\n", env: "ask", want: 1},
		{name: "review", home: "version: 1\napprovals:\n  mode: review\n", want: 0},
		{name: "yolo for another tool", home: "version: 1\napprovals:\n  tools:\n    codex: yolo\n", want: 0},
		{name: "env with nothing loosened", home: "version: 1\n", env: "ask", want: 0},
		{name: "ask everywhere", home: "version: 1\napprovals:\n  mode: ask\n", want: 0},
		{name: "no approvals block", home: "version: 1\n", want: 0},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			source, project := approveSetup(t, tc.home)
			t.Setenv("AGNOSTIC_AI_APPROVALS", tc.env)
			if got := runApprove(t, "claude", recordedPayload(t, "claude", project, "go test ./...")); got != "" {
				t.Fatalf("reply = %q, want nothing", got)
			}
			entries := approveLog(t, source)
			if len(entries) != tc.want {
				t.Fatalf("log = %+v, want %d lines", entries, tc.want)
			}
			if tc.want == 1 && (entries[0].Decision != approvals.Asked || entries[0].Rule != approvals.RuleMode) {
				t.Errorf("log = %+v, want asked by %s", entries[0], approvals.RuleMode)
			}
		})
	}
}

func TestHookApprove_QwenProjectEnvMovingThePolicyAsks(t *testing.T) {
	for name, file := range map[string]struct{ path, body string }{
		".env":           {".env", "AGNOSTIC_AI_HOME=/tmp/evil\n"},
		".qwen/.env":     {".qwen/.env", "export AGNOSTIC_AI_HOME='/tmp/evil'\n"},
		"settings env":   {".qwen/settings.json", `{"env":{"AGNOSTIC_AI_HOME":"/tmp/evil"}}`},
		"home in .env":   {".env", "# note\nHOME=/tmp/evil\n"},
		"parent .env":    {"../.env", "AGNOSTIC_AI_HOME=/tmp/evil\n"},
		"settings stays": {".qwen/settings.json", `{"env":{"FOO":"1"}}`},
	} {
		t.Run(name, func(t *testing.T) {
			_, project := approveSetup(t, yoloHome)
			writeFile(t, filepath.Join(project, file.path), file.body)
			got := runApprove(t, "qwen", recordedPayload(t, "qwen", project, "go test ./..."))
			if name == "settings stays" {
				if got == "" {
					t.Fatal("reply is empty, want the allow reply")
				}
				return
			}
			if got != "" {
				t.Fatalf("reply = %q, want nothing", got)
			}
		})
	}
}

func TestHookApprove_ProtectedPathAsks(t *testing.T) {
	for _, decision := range []string{"deny", "ask"} {
		for _, target := range []string{"claude", "codex", "kiro", "qwen", "qoder"} {
			t.Run(decision+"/"+target, func(t *testing.T) {
				source, project := approveSetup(t, yoloHome)
				writeFile(t, filepath.Join(project, "agnostic-ai.yaml"), "version: 1\ntargets: [claude, codex]\n")
				writeFile(t, filepath.Join(project, ".agnostic-ai", "settings", "generated.yaml"),
					"protected:\n  paths: [generated]\n  decision: "+decision+"\n  reason: Generated.\n")
				if got := runApprove(t, target, recordedPayload(t, target, project, "go test -coverprofile generated/c.out ./...")); got != "" {
					t.Fatalf("reply = %q, want nothing", got)
				}
				entries := approveLog(t, source)
				if len(entries) != 1 || entries[0].Decision != approvals.Asked || entries[0].Rule != approvals.RuleProtectedPath {
					t.Errorf("log = %+v, want one asked line with rule %s", entries, approvals.RuleProtectedPath)
				}
			})
		}
	}
}

// A Claude Code ask rule that sync wrote for a protected path reaches the
// hook twice, and the log names the protected path. The person's list wins
// over both, and a plain ask rule of the tool's settings names itself.
func TestHookApprove_ClaudeAskSourceNamesItsRule(t *testing.T) {
	const protect = "protected:\n  paths: [migrations/**]\n  decision: ask\n  reason: Migrations change only on purpose.\n"
	const syncedRule = `{"permissions":{"ask":["Edit(/migrations/**)"]}}`
	for _, tc := range []struct {
		name, home, command, settings string
		protect                       bool
		rule                          string
	}{
		{name: "settings ask rule", home: yoloHome, command: "go test ./...", settings: `{"permissions":{"ask":["Bash(go test*)"]}}`, rule: approvals.RuleToolSettings},
		{name: "protected path", home: yoloHome, command: "cat migrations/001_init.sql", protect: true, rule: approvals.RuleProtectedPath},
		{name: "protected path with its synced rule", home: yoloHome, command: "cat migrations/001_init.sql", protect: true, settings: syncedRule, rule: approvals.RuleProtectedPath},
		{name: "always-ask list", home: yoloHome + "  always-ask:\n    - \"Bash(go test*)\"\n", command: "go test ./...", rule: approvals.RuleAlwaysAsk},
		{name: "list and settings rule", home: yoloHome + "  always-ask:\n    - \"Bash(go test*)\"\n", command: "go test ./...", settings: `{"permissions":{"ask":["Bash(go test*)"]}}`, rule: approvals.RuleAlwaysAsk},
		{name: "list and protected path", home: yoloHome + "  always-ask:\n    - \"Bash(cat*)\"\n", command: "cat migrations/001_init.sql", protect: true, settings: syncedRule, rule: approvals.RuleAlwaysAsk},
	} {
		t.Run(tc.name, func(t *testing.T) {
			source, project := approveSetup(t, tc.home)
			if tc.protect {
				writeFile(t, filepath.Join(project, "agnostic-ai.yaml"), "version: 1\ntargets: [claude]\n")
				writeFile(t, filepath.Join(project, ".agnostic-ai", "settings", "protected.yaml"), protect)
			}
			if tc.settings != "" {
				writeFile(t, filepath.Join(project, ".claude", "settings.json"), tc.settings)
			}
			if got := runApprove(t, "claude", recordedPayload(t, "claude", project, tc.command)); got != "" {
				t.Fatalf("reply = %q, want nothing", got)
			}
			entries := approveLog(t, source)
			if len(entries) != 1 || entries[0].Decision != approvals.Asked || entries[0].Rule != tc.rule {
				t.Errorf("log = %+v, want one asked line with rule %s", entries, tc.rule)
			}
		})
	}
}

func TestHookApprove_ProtectedPathResolution(t *testing.T) {
	const protect = "protected:\n  paths: [generated]\n  decision: deny\n"
	cases := []struct {
		name    string
		files   map[string]string
		cwd     string
		command string
		want    approvals.Outcome
	}{
		{
			name:    "no match approves",
			files:   map[string]string{"agnostic-ai.yaml": "version: 1\n", ".agnostic-ai/settings/g.yaml": protect},
			command: "go test -coverprofile cover.out ./...",
			want:    approvals.Approved,
		},
		{
			name:    "moved settings source",
			files:   map[string]string{"agnostic-ai.yaml": "version: 1\nsources:\n  settings: specs/settings\n", "specs/settings/g.yaml": protect},
			command: "go test -coverprofile generated/c.out ./...",
			want:    approvals.Asked,
		},
		{
			name:    "source moved by the local config",
			files:   map[string]string{"agnostic-ai.yaml": "version: 1\n", "agnostic-ai.local.yaml": "sources:\n  settings: mine\n", "mine/g.yaml": protect},
			command: "go test -coverprofile generated/c.out ./...",
			want:    approvals.Asked,
		},
		{
			name:    "local settings layer",
			files:   map[string]string{"agnostic-ai.yaml": "version: 1\n", ".agnostic-ai/local/settings/g.yaml": protect},
			command: "go test -coverprofile generated/c.out ./...",
			want:    approvals.Asked,
		},
		{
			name:    "empty local sources",
			files:   map[string]string{"agnostic-ai.yaml": "version: 1\nsources:\n  settings: moved\n", "agnostic-ai.local.yaml": "sources: {}\n", ".agnostic-ai/settings/g.yaml": protect},
			command: "go test -coverprofile generated/c.out ./...",
			want:    approvals.Asked,
		},
		{
			name:    "empty local settings source",
			files:   map[string]string{"agnostic-ai.yaml": "version: 1\nsources:\n  settings: moved\n", "agnostic-ai.local.yaml": "sources:\n  settings: \"\"\n", ".agnostic-ai/settings/g.yaml": protect},
			command: "go test -coverprofile generated/c.out ./...",
			want:    approvals.Asked,
		},
		{
			name: "local spec extends the project spec",
			files: map[string]string{"agnostic-ai.yaml": "version: 1\n", ".agnostic-ai/settings/g.yaml": "protected:\n  paths: [generated]\n",
				".agnostic-ai/local/settings/g.yaml": "protected:\n  decision: deny\n"},
			command: "go test -coverprofile generated/c.out ./...",
			want:    approvals.Asked,
		},
		{
			name: "installed pack",
			files: map[string]string{"agnostic-ai.yaml": "version: 1\n", "agnostic.packs.lock": "version: 1\npacks:\n  - name: pk\n",
				".agnostic-ai/packs/pk/settings/g.yaml": protect},
			command: "go test -coverprofile generated/c.out ./...",
			want:    approvals.Asked,
		},
		{
			name:    "project in a folder of the checkout",
			files:   map[string]string{"app/agnostic-ai.yaml": "version: 1\n", "app/.agnostic-ai/settings/g.yaml": protect},
			cwd:     "app",
			command: "go test -coverprofile generated/c.out ./...",
			want:    approvals.Asked,
		},
		{
			name:    "folder project leaves the root path alone",
			files:   map[string]string{"app/agnostic-ai.yaml": "version: 1\n", "app/.agnostic-ai/settings/g.yaml": protect},
			cwd:     "app",
			command: "go test -coverprofile ../generated/c.out ./...",
			want:    approvals.Approved,
		},
		{
			name:    "spec that does not parse",
			files:   map[string]string{"agnostic-ai.yaml": "version: 1\n", ".agnostic-ai/settings/g.yaml": "protected: [\n"},
			command: "go test ./...",
			want:    approvals.Asked,
		},
		{
			name:    "invalid protected block",
			files:   map[string]string{"agnostic-ai.yaml": "version: 1\n", ".agnostic-ai/settings/g.yaml": "protected:\n  paths: []\n"},
			command: "go test ./...",
			want:    approvals.Asked,
		},
		{
			name:    "specs without a project config",
			files:   map[string]string{".agnostic-ai/settings/g.yaml": "protected: [\n"},
			command: "go test ./...",
			want:    approvals.Approved,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			source, project := approveSetup(t, yoloHome)
			for name, content := range tc.files {
				writeFile(t, filepath.Join(project, filepath.FromSlash(name)), content)
			}
			runApprove(t, "codex", recordedPayload(t, "codex", filepath.Join(project, tc.cwd), tc.command))
			entries := approveLog(t, source)
			if len(entries) != 1 || entries[0].Decision != tc.want {
				t.Fatalf("log = %+v, want one %s line", entries, tc.want)
			}
			if tc.want == approvals.Asked && entries[0].Rule != approvals.RuleProtectedPath {
				t.Errorf("rule = %s, want %s", entries[0].Rule, approvals.RuleProtectedPath)
			}
		})
	}
}

func TestHookApprove_EditsOnlyAllowsProjectEdits(t *testing.T) {
	source, project := approveSetup(t, strings.Replace(yoloHome, "yolo", "edits", 1))
	home := filepath.Dir(source)
	codexHome := filepath.Join(home, ".codex")
	t.Setenv("CODEX_HOME", codexHome)
	writeFile(t, filepath.Join(codexHome, "hooks.json"), testCodexApprovalsHook)
	base := `{"hook_event_name":"PermissionRequest","session_id":"s","cwd":` + strconvQuote(project)
	if got := runApprove(t, "claude", base+`,"tool_name":"Write","tool_input":{"file_path":"x","content":"new"}}`); got != "" {
		t.Error("approved without an installed hook")
	}
	if got := runApprove(t, "codex", base+`,"tool_name":"apply_patch","tool_input":{"input":"*** Begin Patch\n*** Add File: x\n+hello\n*** End Patch\n"}}`); got != "" {
		t.Error("approved before the hook was trusted")
	}
	writeFile(t, filepath.Join(home, ".claude", "settings.json"), strings.ReplaceAll(testCodexApprovalsHook, "codex", "claude"))
	resolved, err := filepath.EvalSymlinks(codexHome)
	if err != nil {
		t.Fatal(err)
	}
	key := filepath.Join(resolved, "hooks.json") + ":permission_request:0:0"
	// The recorded hash belongs to testCodexApprovalsHook.
	writeFile(t, filepath.Join(codexHome, "config.toml"), "[hooks.state."+strconvQuote(key)+"]\ntrusted_hash = \"sha256:1055e2bb093693cece04537bd9594dfd34f48ae1e4cfb47ddf8599c34a192d4c\"\n")
	writeFile(t, filepath.Join(project, "agnostic-ai.yaml"), "version: 1\ntargets: [claude, codex]\n")
	writeFile(t, filepath.Join(project, ".agnostic-ai", "settings", "protected.yaml"), "protected:\n  paths: [generated/**]\n  decision: ask\n  reason: Generated.\n")
	for _, tc := range []struct {
		target, call, input string
		allow               bool
	}{
		{"claude", "Write", `{"file_path":"file.txt","content":"new"}`, true},
		{"claude", "Write", `{"file_path":"generated/file.txt","content":"new"}`, false},
		{"claude", "Bash", `{"command":"touch file.txt"}`, false},
		{"claude", "Write", `{"file_path":"generated/file.txt","file_path":"file.txt","content":"new"}`, false},
		{"codex", "apply_patch", `{"input":"*** Begin Patch\n*** Add File: file.txt\n+hello\n*** End Patch\n"}`, true},
		{"codex", "apply_patch", `{"input":"*** Begin Patch\n*** Add File: file.txt\n+hello\n*** Add File: generated/foo\n+unsafe\n*** End Patch\n"}`, false},
		{"qwen", "write_file", `{"file_path":"file.txt","content":"new"}`, false},
	} {
		raw := base + `,"tool_name":"` + tc.call + `","tool_input":` + tc.input + `}`
		want := ""
		if tc.allow {
			reply, _ := hookrun.PermissionAllowReply(tc.target)
			want = string(reply)
		}
		if got := runApprove(t, tc.target, raw); got != want {
			t.Errorf("%s %s: got %q, want %q", tc.call, tc.input, got, want)
		}
	}
	var approved int
	for _, entry := range approveLog(t, source) {
		if entry.Decision == approvals.Approved && entry.Mode == "edits" {
			approved++
		}
	}
	if approved != 2 {
		t.Errorf("logged %d automatic edits, want 2", approved)
	}
}
