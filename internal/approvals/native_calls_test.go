package approvals

import "testing"

func TestNativeRequest_Kiro(t *testing.T) {
	skipGateOnWindows(t)
	r := NativeRequest("kiro", Request{Call: "execute_bash", Input: map[string]any{"command": "go test ./...", "summary": "Run tests"}, Cwd: testRoot})
	if r.Call != "Bash" || r.Input["description"] != "Run tests" || r.Input["summary"] != nil {
		t.Errorf("execute_bash = %+v", r)
	}
	if r := NativeRequest("kiro", Request{Call: "read_file", Input: map[string]any{"path": "a"}}); r.Call != "Read" || r.Input["file_path"] != "a" {
		t.Errorf("read_file = %+v", r)
	}
	for call, want := range map[string]string{"fs_write": "fs_write", "grep_search": "grep_search", "Bash": "kiro:Bash", "Write": "kiro:Write", "Grep": "kiro:Grep", "AskUserQuestion": "kiro:AskUserQuestion"} {
		r := NativeRequest("kiro", Request{Call: call, Input: map[string]any{"file_path": testRoot + "/a.go"}, Cwd: testRoot})
		if r.Call != want {
			t.Errorf("%s mapped to %q, want %q", call, r.Call, want)
		}
		want := ""
		if call == "AskUserQuestion" {
			want = RuleQuestion
		}
		wantDecision(t, Decide(r, testPolicy()), want)
	}
	p := testPolicy()
	p.AlwaysAsk = []string{"Read(./docs/private/**)"}
	read := NativeRequest("kiro", Request{Call: "read_file", Input: map[string]any{"path": "docs/private/a.md"}, Cwd: testRoot})
	wantDecision(t, Decide(read, p), RuleAlwaysAsk)
	protect("docs")(&p)
	write := NativeRequest("kiro", Request{Call: "fs_write", Input: map[string]any{"path": "docs/a.md", "file_text": "x"}, Cwd: testRoot})
	wantDecision(t, Decide(write, p), RuleProtectedPath)
	if r := NativeRequest("claude", Request{Call: "execute_bash"}); r.Call != "execute_bash" {
		t.Errorf("claude call mapped to %s", r.Call)
	}
}

// The routes map no mode, so no mode makes the hook ask, and calls the
// gate used to leave alone pass.
func TestNativeRequest_QwenAndQoderApprove(t *testing.T) {
	skipGateOnWindows(t)
	for _, target := range []string{"qwen", "qoder"} {
		for _, r := range []Request{
			{Call: "run_shell_command", Input: map[string]any{"command": "rm -rf build", "is_background": false, "directory": "/tmp"}},
			{Call: "Bash", Input: map[string]any{"command": "git push"}},
			{Call: "Write", Input: map[string]any{"file_path": testRoot + "/.qoder/settings.json"}},
			{Call: "write_file", Input: map[string]any{"file_path": testRoot + "/.env"}},
			{Call: "web_fetch", Input: map[string]any{"url": "https://example.com"}},
		} {
			r.Cwd = testRoot
			wantDecision(t, Decide(NativeRequest(target, r), testPolicy()), "")
		}
	}
	for call, want := range map[string]string{"run_shell_command": "Bash", "edit": "Edit", "write_file": "Write", "read_file": "Read", "grep_search": "grep_search", "Bash": "qwen:Bash", "web_fetch": "web_fetch"} {
		if r := NativeRequest("qwen", Request{Call: call}); r.Call != want {
			t.Errorf("qwen %s mapped to %q, want %q", call, r.Call, want)
		}
	}
	if r := NativeRequest("qoder", Request{Call: "Bash"}); r.Call != "Bash" {
		t.Errorf("qoder Bash mapped to %q", r.Call)
	}
}
