package integration

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/chemaclass/agnostic-ai/internal/overview"
)

func t3Command(t *testing.T, dir string, success bool, args ...string) string {
	t.Helper()
	binary := builtBinary(t)
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, binary, args...)
	cmd.Dir = dir
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if ctx.Err() != nil || (err == nil) != success {
		t.Fatalf("%v: %v\n%s\n%s", args, err, out, &stderr)
	}
	if !success && len(out) == 0 && strings.TrimSpace(stderr.String()) == "" {
		t.Errorf("%v: no diagnostic", args)
	}
	if args[0] == "serve" && !success && !strings.Contains(stderr.String(), "already in use") {
		t.Errorf("want a port conflict, got %s", &stderr)
	}
	return string(out)
}

func TestT3_PrintsActionsWithoutChangingTheProject(t *testing.T) {
	t.Setenv("AGNOSTIC_AI_HOME", t.TempDir())
	t.Setenv("AGNOSTIC_AI_NO_UPDATE_CHECK", "1")
	dir := t.TempDir()
	out := t3Command(t, dir, true, "t3")
	if !json.Valid([]byte(out)) || !strings.Contains(out, "agnostic-ai view --dir .") || !strings.HasSuffix(out, "\n") {
		t.Fatalf("unexpected template: %q", out)
	}
	if entries, err := os.ReadDir(dir); err != nil || len(entries) != 0 {
		t.Errorf("empty folder: %v, %v", entries, err)
	}
	const existing = "{ \"scripts\": [] }\n"
	writeProjectFile(t, dir, "t3.json", existing)
	writeProjectFile(t, dir, "agnostic-ai.yaml", "targets: [")
	if got := t3Command(t, dir, true, "t3", "--quiet"); got != out {
		t.Errorf("different template in invalid project: %s", got)
	}
	if got := t3Command(t, dir, false, "t3", "--preview-port=0"); got != "" {
		t.Errorf("invalid port wrote %q", got)
	}
	if got := readProjectFile(t, dir, "t3.json"); got != existing {
		t.Error("overwrote t3.json")
	}
	if entries, err := os.ReadDir(dir); err != nil || len(entries) != 2 {
		t.Errorf("project folder: %v, %v", entries, err)
	}
}

func t3Actions(t *testing.T, dir string, args ...string) [][]string {
	t.Helper()
	out := t3Command(t, dir, true, append([]string{"t3"}, args...)...)
	var file struct{ Scripts []struct{ Command string } }
	if err := json.Unmarshal([]byte(out), &file); err != nil || len(file.Scripts) < 3 {
		t.Fatalf("unexpected actions: %s (%v)", out, err)
	}
	var actions [][]string
	for _, s := range file.Scripts {
		fields := strings.Fields(s.Command)
		if len(fields) < 2 || fields[0] != "agnostic-ai" {
			t.Fatalf("invalid command %q", s.Command)
		}
		actions = append(actions, fields[1:])
	}
	return actions
}

func TestT3_ActionsUseTheThreadWorktree(t *testing.T) {
	home := t.TempDir()
	t.Setenv("AGNOSTIC_AI_HOME", home)
	t.Setenv("AGNOSTIC_AI_NO_UPDATE_CHECK", "1")
	writeProjectFile(t, home, "agnostic-ai.yaml", "targets: [cursor]\n")
	project := t.TempDir()
	writeProjectFile(t, project, "agnostic-ai.yaml", "version: 1\ntargets: [claude]\nbuiltins: []\n")
	writeProjectFile(t, project, ".agnostic-ai/rules/style.md", "---\nname: style\ndescription: Code style\n---\nUse clear names.\n")
	handoffGit(t, project, "init")
	handoffGit(t, project, "add", ".")
	handoffGit(t, project, "-c", "user.name=T3 Test", "-c", "user.email=t3@example.invalid", "-c", "commit.gpgsign=false", "commit", "-m", "fixture")
	linked := filepath.Join(t.TempDir(), "linked checkout")
	handoffGit(t, project, "worktree", "add", "--detach", linked)
	writeProjectFile(t, linked, "agnostic-ai.yaml", "version: 1\ntargets: [codex]\nbuiltins: []\n")
	actions := t3Actions(t, project)
	view := append(slices.Clone(actions[0]), "--json")
	for dir, target := range map[string]string{project: "claude", linked: "codex"} {
		out := t3Command(t, dir, true, view...)
		var page overview.View
		if err := json.Unmarshal([]byte(out), &page); err != nil || !slices.Equal(page.Snapshot.Targets, []string{target}) {
			t.Errorf("%s: targets %v, error %v", dir, page.Snapshot.Targets, err)
		}
		t3Command(t, dir, true, actions[1]...)
		t3Command(t, dir, true, "sync")
		t3Command(t, dir, true, actions[2]...)
	}
	nested := filepath.Join(project, "empty")
	must(t, os.Mkdir(nested, 0755))
	t3Command(t, nested, false, view...)
	t3Command(t, t.TempDir(), false, view...)
	edited := readProjectFile(t, linked, "AGENTS.md") + "Local edits.\n"
	writeProjectFile(t, linked, "AGENTS.md", edited)
	t3Command(t, linked, false, actions[2]...)
	writeProjectFile(t, linked, "agnostic-ai.yaml", "targets: [")
	t3Command(t, linked, false, actions[1]...)
	if got := readProjectFile(t, linked, "AGENTS.md"); got != edited {
		t.Error("checks overwrote local edits")
	}
	t3Command(t, project, true, actions[1]...)
	t3Command(t, project, true, actions[2]...)
}

func TestT3_WorktreeSetupSyncsANewLinkedWorktree(t *testing.T) {
	t.Setenv("AGNOSTIC_AI_HOME", t.TempDir())
	t.Setenv("AGNOSTIC_AI_NO_UPDATE_CHECK", "1")
	project := t.TempDir()
	writeProjectFile(t, project, "agnostic-ai.yaml", "version: 1\ntargets: [codex]\nbuiltins: []\ngitignore:\n  enabled: true\n")
	writeProjectFile(t, project, ".agnostic-ai/rules/style.md", "---\nname: style\ndescription: Code style\n---\nUse clear names.\n")
	handoffGit(t, project, "init")
	// A CRLF checkout would give the linked worktree other bytes than the main one.
	handoffGit(t, project, "config", "core.autocrlf", "false")
	t3Command(t, project, true, "sync")
	handoffGit(t, project, "add", ".")
	handoffGit(t, project, "-c", "user.name=T3 Test", "-c", "user.email=t3@example.invalid", "-c", "commit.gpgsign=false", "commit", "-m", "fixture")
	if tracked := handoffGit(t, project, "ls-files", "AGENTS.md"); tracked != "" {
		t.Fatalf("the fixture needs an ignored AGENTS.md, but Git tracks %q", tracked)
	}
	generated := readProjectFile(t, project, "AGENTS.md")
	linked := filepath.Join(t.TempDir(), "linked checkout")
	handoffGit(t, project, "worktree", "add", "--detach", linked)
	actions := t3Actions(t, project, "--worktree-setup")
	if len(actions) != 4 {
		t.Fatalf("want the three manual actions and the setup action, got %v", actions)
	}
	check, setup := actions[2], actions[3]
	t3Command(t, linked, false, check...)
	for range 2 {
		t3Command(t, linked, true, setup...)
		t3Command(t, linked, true, check...)
	}
	if got := readProjectFile(t, linked, "AGENTS.md"); got != generated {
		t.Errorf("linked AGENTS.md = %q, want %q", got, generated)
	}
	if status := handoffGit(t, linked, "status", "--porcelain"); status != "" {
		t.Errorf("setup left changes to commit in the new worktree:\n%s", status)
	}
	if got := readProjectFile(t, project, "AGENTS.md"); got != generated {
		t.Error("setup in the linked worktree changed the main checkout")
	}
	nested := filepath.Join(project, "nested checkout")
	handoffGit(t, project, "worktree", "add", "--detach", nested)
	must(t, os.Remove(filepath.Join(nested, "agnostic-ai.yaml")))
	must(t, os.Remove(filepath.Join(project, "AGENTS.md")))
	t3Command(t, nested, false, setup...)
	if _, err := os.Stat(filepath.Join(project, "AGENTS.md")); !os.IsNotExist(err) {
		t.Errorf("setup in a worktree without a config synced the checkout around it: %v", err)
	}
}

func TestT3_PreviewPortConflictLeavesOriginalServerInPlace(t *testing.T) {
	t.Setenv("AGNOSTIC_AI_HOME", t.TempDir())
	t.Setenv("AGNOSTIC_AI_NO_UPDATE_CHECK", "1")
	first, second := t.TempDir(), t.TempDir()
	for _, dir := range []string{first, second} {
		writeProjectFile(t, dir, "agnostic-ai.yaml", "version: 1\ntargets: [codex]\nbuiltins: []\n")
	}
	address := startInstalledServe(t, builtBinary(t), first)
	u, err := url.Parse(address)
	must(t, err)
	actions := t3Actions(t, second, "--preview-port", u.Port())
	t3Command(t, second, false, actions[0]...)
	client := &http.Client{Timeout: 10 * time.Second}
	response, err := client.Get(address + "api/health")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = response.Body.Close() }()
	var status struct {
		Root       string
		OK, Global bool
	}
	must(t, json.NewDecoder(response.Body).Decode(&status))
	want, err := os.Stat(first)
	must(t, err)
	got, err := os.Stat(status.Root)
	must(t, err)
	if !status.OK || status.Global || !os.SameFile(got, want) {
		t.Errorf("original server changed: %+v", status)
	}
}
