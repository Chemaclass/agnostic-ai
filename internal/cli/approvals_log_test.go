package cli

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/chemaclass/agnostic-ai/internal/approvals"
)

func runApprovalsLog(t *testing.T, args ...string) string {
	t.Helper()
	var stdout bytes.Buffer
	root := NewRootCmd("test")
	root.SetOut(&stdout)
	root.SetErr(&bytes.Buffer{})
	root.SetArgs(append([]string{"approvals", "log"}, args...))
	if err := root.Execute(); err != nil {
		t.Fatalf("approvals log: %v", err)
	}
	return stdout.String()
}

func TestApprovalsLog_PrintsDecisions(t *testing.T) {
	source := approvalsHome(t, "")
	if out := runApprovalsLog(t); !strings.Contains(out, "No approvals decisions") {
		t.Fatalf("empty log printed %q", out)
	}
	log := approvals.Log{Path: approvals.LogPath(source)}
	now := time.Now()
	for _, e := range []approvals.Entry{
		{Time: now.Add(-3 * time.Hour), Tool: "codex", Call: "Bash", Detail: "go vet ./...", Mode: "yolo", Decision: approvals.Approved},
		{Time: now.Add(-time.Minute), Tool: "claude", Session: "s1", Call: "Bash", Detail: "go test ./...", Mode: "yolo", Decision: approvals.Approved},
		{Time: now, Tool: "claude", Session: "s1", Call: "Bash", Detail: "git push", Mode: "yolo", Decision: approvals.Asked, Rule: approvals.RulePublish},
	} {
		if err := log.Append(e); err != nil {
			t.Fatal(err)
		}
	}

	out := runApprovalsLog(t)
	for _, want := range []string{"go vet ./...", "approved", "go test ./...", "asked (publish)", "git push"} {
		if !strings.Contains(out, want) {
			t.Errorf("log output misses %q:\n%s", want, out)
		}
	}

	out = runApprovalsLog(t, "--since", "1h", "--json")
	var entries []approvals.Entry
	if err := json.Unmarshal([]byte(out), &entries); err != nil {
		t.Fatalf("--json output: %v\n%s", err, out)
	}
	if len(entries) != 2 || entries[0].Detail != "go test ./..." || entries[1].Rule != approvals.RulePublish {
		t.Errorf("--since 1h entries = %+v", entries)
	}
}

func TestApprovalsLog_AlignsTheCallColumn(t *testing.T) {
	source := approvalsHome(t, "")
	log := approvals.Log{Path: approvals.LogPath(source)}
	now := time.Now()
	for _, e := range []approvals.Entry{
		{Time: now.Add(-time.Minute), Tool: "claude", Call: "Bash", Detail: "ls -la", Mode: "yolo", Decision: approvals.Approved},
		{Time: now, Tool: "claude", Call: "Bash", Detail: "cat /etc/hosts", Mode: "yolo", Decision: approvals.Asked, Rule: approvals.RuleOutsideProject},
	} {
		if err := log.Append(e); err != nil {
			t.Fatal(err)
		}
	}

	lines := strings.Split(strings.TrimRight(runApprovalsLog(t), "\n"), "\n")
	if len(lines) != 2 {
		t.Fatalf("want 2 lines, got %q", lines)
	}
	first, second := strings.Index(lines[0], "Bash"), strings.Index(lines[1], "Bash")
	if first < 0 || first != second {
		t.Errorf("call column starts at %d and %d:\n%s\n%s", first, second, lines[0], lines[1])
	}
	if !strings.Contains(lines[1], "asked (outside-project) Bash") {
		t.Errorf("the widest decision is not followed by one space:\n%s", lines[1])
	}
}

func TestApprovalsLog_RejectsABadSince(t *testing.T) {
	approvalsHome(t, "")
	root := NewRootCmd("test")
	root.SetOut(&bytes.Buffer{})
	root.SetErr(&bytes.Buffer{})
	root.SetArgs([]string{"approvals", "log", "--since", "yesterday"})
	if err := root.Execute(); err == nil {
		t.Fatal("approvals log --since yesterday succeeded, want an error")
	}
}
