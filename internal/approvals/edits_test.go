package approvals

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/spec"
)

func TestDecide_EditsOnlyApprovesCompleteNativeEdits(t *testing.T) {
	skipGateOnWindows(t)
	t.Parallel()
	p := testPolicy()
	p.Target, p.Mode, p.Resolve = "claude", ModeEdits, ResolveLinks
	p.ProjectRoot = t.TempDir()
	p.Protected = []spec.ProtectGroup{{Paths: []string{"private"}, Decision: spec.ProtectDeny}}
	p.AlwaysAsk = []string{"Edit(./locked.txt)"}
	p.ToolAsk = []string{"Edit(./review.txt)"}
	write := func(file string) map[string]any {
		return map[string]any{"file_path": file, "content": "text"}
	}
	for _, tc := range []struct {
		call    string
		input   map[string]any
		approve bool
	}{
		{"Write", write("pkg/new.txt"), true},
		{"Edit", map[string]any{"file_path": filepath.Join(p.ProjectRoot, "index.go"), "old_string": "a", "new_string": "b", "replace_all": false}, true},
		{"Write", write("private/file"), false},
		{"Write", write("locked.txt"), false},
		{"Write", write("review.txt"), false},
		{"Write", write("../file"), false},
		{"Write", write(filepath.Join(t.TempDir(), "file")), false},
		{"Write", write(".git/config"), false},
		{"Write", write("nested/.ENV.local"), false},
		{"Write", write(".ssh/config"), false},
		{"Write", write(".claude/hooks/entry"), false},
		{"Write", write(".codex/config.toml"), false},
		{"Write", write(".agnostic-ai/settings/path.yaml"), false},
		{"Write", write("agnostic-ai.local.yaml"), false},
		{"Write", write("~/.ssh/config"), false},
		{"Write", write(""), false},
		{"Write", map[string]any{"file_path": "test.txt"}, false},
		{"Write", map[string]any{"file_path": "test.txt", "content": "ok", "command": "rm"}, false},
		{"Edit", map[string]any{"file_path": "test.txt", "new_string": "ok"}, false},
		{"Edit", map[string]any{"file_path": "test.txt", "new_string": "ok", "old_string": "before", "replace_all": "true"}, false},
		{"Bash", map[string]any{"command": "echo value > index.go"}, false},
		{"Read", map[string]any{"file_path": "index.go"}, false},
		{"mcp__server__Write", write("index.go"), false},
		{"AskUserQuestion", map[string]any{}, false},
		{"ExitPlanMode", map[string]any{}, false},
		{"apply_patch", map[string]any{"patch": "*** Begin Patch\n*** Add File: index.go\n+text\n*** End Patch"}, false},
	} {
		got := Decide(Request{Call: tc.call, Input: tc.input, Cwd: p.ProjectRoot}, p)
		if (got.Outcome == Approved) != tc.approve || !tc.approve && got.Outcome != Asked {
			t.Errorf("%s %v = %+v, want approved %t", tc.call, tc.input, got, tc.approve)
		}
	}
	for _, target := range []string{"codex", "qwen", "unknown", ""} {
		p.Target = target
		if got := Decide(Request{Call: "Write", Input: write("index.go"), Cwd: p.ProjectRoot}, p); got.Outcome != Asked {
			t.Errorf("%s Write = %+v, want asked", p.Target, got)
		}
	}
}

func TestDecide_EditsChecksEveryPatchDestination(t *testing.T) {
	skipGateOnWindows(t)
	t.Parallel()
	p := testPolicy()
	p.Target, p.Mode, p.Resolve = "codex", ModeEdits, ResolveLinks
	p.ProjectRoot = t.TempDir()
	p.Protected = []spec.ProtectGroup{{Paths: []string{"private"}, Decision: spec.ProtectDeny}}
	p.AlwaysAsk = []string{"Edit(./locked.txt)"}
	const start = "*** Begin Patch\n*** Add File: a.txt\n+text\n"
	const end = "*** End Patch"
	for _, payload := range []map[string]any{{"tool": start + end}, {"patch": start + end, "input": "extra"}} {
		if got := Decide(Request{Call: "apply_patch", Input: payload, Cwd: p.ProjectRoot}, p); got.Outcome != Asked {
			t.Errorf("ambiguous %v = %+v, want asked", payload, got)
		}
	}
	for _, tc := range []struct {
		body    string
		approve bool
	}{
		{start + end, true},
		{start + "*** Update File: sub/b.txt\n@@\n-old\n+new\n" + end + "\n", true},
		{start + "*** Delete File: b.txt\n" + end, false},
		{start + "*** Update File: b.txt\n*** Move to: c.txt\n@@\n-a\n+b\n" + end, false},
		{start + "*** Add File: private/x\n+secret\n" + end, false},
		{start + "*** Add File: locked.txt\n+x\n" + end, false},
		{start + "*** Add File: ../file\n+x\n" + end, false},
		{start + "*** Add File: \n+x\n" + end, false},
		{start + "*** Add File: b.txt\n" + end, false},
		{start + "*** Update File: b.txt\n@@\n" + end, false},
		{start + "*** Update File: b.txt\ninvalid\n" + end, false},
		{start + "*** End Patch\n*** Begin Patch\n" + end, false},
		{start, false},
		{start + end + "\nsh script", false},
		{"apply_patch <<'PATCH'\n" + start + end + "\nPATCH", false},
	} {
		got := Decide(Request{Call: "apply_patch", Input: map[string]any{"command": tc.body}, Cwd: p.ProjectRoot}, p)
		if (got.Outcome == Approved) != tc.approve || !tc.approve && got.Outcome != Asked {
			t.Errorf("patch %q = %+v, want approved %t", tc.body, got, tc.approve)
		}
	}
}

func TestDecide_EditsAsksForLinkedFiles(t *testing.T) {
	skipGateOnWindows(t)
	t.Parallel()
	p := testPolicy()
	p.Target, p.Mode, p.Resolve = "claude", ModeEdits, ResolveLinks
	p.ProjectRoot = t.TempDir()
	outside := t.TempDir()
	if err := os.Symlink(outside, filepath.Join(p.ProjectRoot, "link")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(outside, "missing"), filepath.Join(p.ProjectRoot, "dangling")); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(outside, "file"), []byte("original"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Link(filepath.Join(outside, "file"), filepath.Join(p.ProjectRoot, "alias")); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"link/file", "link/../file", "dangling", "alias"} {
		got := Decide(Request{Call: "Write", Input: map[string]any{"file_path": path, "content": "new"}, Cwd: p.ProjectRoot}, p)
		if got.Outcome != Asked {
			t.Errorf("%s = %+v, want asked", path, got)
		}
	}
}

func TestDecide_EditsRequiresAProjectBelowTheFileSystemRoot(t *testing.T) {
	skipGateOnWindows(t)
	t.Parallel()
	p := testPolicy()
	p.Target, p.Mode, p.Resolve = "claude", ModeEdits, ResolveLinks
	p.Home = t.TempDir()
	for _, root := range []string{p.Home, "/"} {
		p.ProjectRoot = root
		if got := Decide(Request{Call: "Write", Input: map[string]any{"file_path": "file", "content": "new"}, Cwd: root}, p); got.Outcome != Asked {
			t.Errorf("under %s = %+v, want asked", root, got)
		}
	}
}

func TestDecide_EditsAsksInsideProtectedRoots(t *testing.T) {
	skipGateOnWindows(t)
	t.Parallel()
	p := testPolicy()
	p.Target, p.Mode, p.Resolve = "claude", ModeEdits, ResolveLinks
	p.Home = t.TempDir()
	ssh := filepath.Join(p.Home, ".ssh")
	nested := filepath.Join(ssh, "nested")
	if err := os.MkdirAll(nested, 0700); err != nil {
		t.Fatal(err)
	}
	alias := filepath.Join(p.Home, "alias")
	if err := os.Symlink(ssh, alias); err != nil {
		t.Fatal(err)
	}
	for _, root := range []string{ssh, nested, alias} {
		p.ProjectRoot = root
		got := Decide(Request{Call: "Write", Input: map[string]any{"file_path": "config", "content": "new"}, Cwd: root}, p)
		if got.Outcome != Asked {
			t.Errorf("under %s = %+v, want asked", root, got)
		}
	}
}
