package cli

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/chemaclass/agnostic-ai/internal/approvals"
)

func approvalsLogOutput(t *testing.T, a *approvalsRun, since time.Duration, asJSON bool) string {
	t.Helper()
	var stdout bytes.Buffer
	if err := runApprovalsLog(a.value(levelDefault, &stdout, &bytes.Buffer{}), since, asJSON); err != nil {
		t.Fatalf("approvals log: %v", err)
	}
	return stdout.String()
}

func TestApprovalsLog_PrintsDecisions(t *testing.T) {
	t.Parallel()
	a := newApprovalsRun(t, "")
	source := a.source
	if out := approvalsLogOutput(t, a, 0, false); !strings.Contains(out, "No approvals decisions") {
		t.Fatalf("empty log printed %q", out)
	}
	log := approvals.Log{Path: approvals.LogPath(source)}
	now := time.Now()
	for _, e := range []approvals.Entry{
		{Time: now.Add(-3 * time.Hour), Tool: "codex", Call: "Bash", Detail: "go vet ./...", Mode: "yolo", Decision: approvals.Approved},
		{Time: now.Add(-time.Minute), Tool: "claude", Session: "s1", Call: "Bash", Detail: "go test ./...", Mode: "yolo", Decision: approvals.Approved},
		{Time: now, Tool: "claude", Session: "s1", Call: "Bash", Detail: "git push", Mode: "yolo", Decision: approvals.Asked, Rule: approvals.RuleAlwaysAsk},
	} {
		if err := log.Append(e); err != nil {
			t.Fatal(err)
		}
	}

	out := approvalsLogOutput(t, a, 0, false)
	for _, want := range []string{"go vet ./...", "approved", "go test ./...", "asked (always-ask)", "git push"} {
		if !strings.Contains(out, want) {
			t.Errorf("log output misses %q:\n%s", want, out)
		}
	}

	out = approvalsLogOutput(t, a, time.Hour, true)
	var entries []approvals.Entry
	if err := json.Unmarshal([]byte(out), &entries); err != nil {
		t.Fatalf("--json output: %v\n%s", err, out)
	}
	if len(entries) != 2 || entries[0].Detail != "go test ./..." || entries[1].Rule != approvals.RuleAlwaysAsk {
		t.Errorf("--since 1h entries = %+v", entries)
	}
}

func TestApprovalsLog_AlignsTheCallColumn(t *testing.T) {
	t.Parallel()
	a := newApprovalsRun(t, "")
	source := a.source
	log := approvals.Log{Path: approvals.LogPath(source)}
	now := time.Now()
	for _, e := range []approvals.Entry{
		{Time: now.Add(-time.Minute), Tool: "claude", Call: "Bash", Detail: "ls -la", Mode: "yolo", Decision: approvals.Approved},
		{Time: now, Tool: "claude", Call: "Bash", Detail: "cat /etc/hosts", Mode: "yolo", Decision: approvals.Asked, Rule: approvals.RuleProtectedPath},
	} {
		if err := log.Append(e); err != nil {
			t.Fatal(err)
		}
	}

	lines := strings.Split(strings.TrimRight(approvalsLogOutput(t, a, 0, false), "\n"), "\n")
	if len(lines) != 2 {
		t.Fatalf("want 2 lines, got %q", lines)
	}
	first, second := strings.Index(lines[0], "Bash"), strings.Index(lines[1], "Bash")
	if first < 0 || first != second {
		t.Errorf("call column starts at %d and %d:\n%s\n%s", first, second, lines[0], lines[1])
	}
	if !strings.Contains(lines[1], "asked (protected-path) Bash") {
		t.Errorf("the widest decision is not followed by one space:\n%s", lines[1])
	}
}

// A settings event and apply_patch are wider than the old tool and call
// columns, and shifted the columns after them.
func TestApprovalsLog_AlignsEveryColumn(t *testing.T) {
	t.Parallel()
	a := newApprovalsRun(t, "")
	source := a.source
	log := approvals.Log{Path: approvals.LogPath(source)}
	now := time.Now()
	for _, e := range []approvals.Entry{
		{Time: now.Add(-2 * time.Minute), Tool: "settings", Call: "Bash", Detail: "DETAIL", Mode: "yolo", Decision: approvals.Approved},
		{Time: now.Add(-time.Minute), Tool: "claude", Call: "apply_patch", Detail: "DETAIL", Mode: "yolo", Decision: approvals.Approved},
		{Time: now, Tool: "codex", Call: "Bash", Detail: "DETAIL", Mode: "yolo", Decision: approvals.Approved},
	} {
		if err := log.Append(e); err != nil {
			t.Fatal(err)
		}
	}
	lines := strings.Split(strings.TrimRight(approvalsLogOutput(t, a, 0, false), "\n"), "\n")
	if len(lines) != 3 {
		t.Fatalf("want 3 lines, got %q", lines)
	}
	for _, column := range []string{string(approvals.Approved), "DETAIL"} {
		at := strings.Index(lines[0], column)
		for _, line := range lines[1:] {
			if got := strings.Index(line, column); got != at {
				t.Errorf("%q starts at %d and %d:\n%s", column, at, got, strings.Join(lines, "\n"))
			}
		}
	}
}

// One damaged entry must not pad every other row to its width.
func TestApprovalsLog_BoundsTheColumnWidth(t *testing.T) {
	t.Parallel()
	a := newApprovalsRun(t, "")
	source := a.source
	log := approvals.Log{Path: approvals.LogPath(source)}
	now := time.Now()
	for _, e := range []approvals.Entry{
		{Time: now.Add(-time.Minute), Tool: "claude", Call: strings.Repeat("x", 5000), Detail: "long", Mode: "yolo", Decision: approvals.Approved},
		{Time: now, Tool: "claude", Call: "Bash", Detail: "short", Mode: "yolo", Decision: approvals.Approved},
	} {
		if err := log.Append(e); err != nil {
			t.Fatal(err)
		}
	}
	lines := strings.Split(strings.TrimRight(approvalsLogOutput(t, a, 0, false), "\n"), "\n")
	if len(lines) != 2 {
		t.Fatalf("want 2 lines, got %d", len(lines))
	}
	if !strings.Contains(lines[0], strings.Repeat("x", 5000)) {
		t.Error("the long call is cut")
	}
	if len(lines[1]) > 200 {
		t.Errorf("the ordinary row is %d bytes wide", len(lines[1]))
	}
}

func TestApprovalsLog_SaysWhenSinceLeavesNothing(t *testing.T) {
	t.Parallel()
	a := newApprovalsRun(t, "")
	source := a.source
	empty := approvalsLogOutput(t, a, time.Hour, false)
	if !strings.Contains(empty, "No approvals decisions logged.") {
		t.Errorf("empty log with --since printed %q", empty)
	}
	log := approvals.Log{Path: approvals.LogPath(source)}
	for _, age := range []time.Duration{3 * time.Hour, 2 * time.Hour} {
		if err := log.Append(approvals.Entry{Time: time.Now().Add(-age), Tool: "claude", Call: "Bash", Detail: "ls", Mode: "yolo", Decision: approvals.Approved}); err != nil {
			t.Fatal(err)
		}
	}

	out := approvalsLogOutput(t, a, time.Hour, false)
	if out != "No approvals decisions in the last 1h (2 older).\n" {
		t.Errorf("--since 1h over an older log printed %q", out)
	}
	if out := approvalsLogOutput(t, a, time.Hour, true); strings.TrimSpace(out) != "[]" {
		t.Errorf("--since 1h --json printed %q, want an empty array", out)
	}
}

func TestApprovalsLog_RejectsANegativeSince(t *testing.T) {
	t.Parallel()
	out, err := runCLI(t, "approvals", "log", "--since", "-1h")
	if err == nil || !strings.Contains(err.Error(), "--since") {
		t.Errorf("approvals log --since -1h: err = %v, want one that names --since\n%s", err, out)
	}
}

func TestApprovalsLog_SinceUsageNamesTheUnits(t *testing.T) {
	t.Parallel()
	usage := newApprovalsLogCmd().Flags().Lookup("since").Usage
	if !strings.Contains(usage, "s, m or h") {
		t.Errorf("--since usage does not name the units: %q", usage)
	}
}

func TestApprovalsLog_RejectsABadSince(t *testing.T) {
	t.Parallel()
	root := NewRootCmd("test")
	root.SetOut(&bytes.Buffer{})
	root.SetErr(&bytes.Buffer{})
	root.SetArgs([]string{"approvals", "log", "--since", "yesterday"})
	if err := root.Execute(); err == nil {
		t.Fatal("approvals log --since yesterday succeeded, want an error")
	}
}
