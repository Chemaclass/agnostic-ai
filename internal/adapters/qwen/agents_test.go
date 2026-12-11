package qwen

import (
	"io"
	"os"
	"reflect"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/adapters/internal/adaptertest"
	"github.com/chemaclass/agnostic-ai/internal/adapters/internal/emit"
	"github.com/chemaclass/agnostic-ai/internal/spec"
	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

func TestEmitAgents_ReadonlyWritesDisallowedTools(t *testing.T) {
	testutil.TempCwd(t)
	err := New().EmitAgents(emit.NewSession(emit.NewNotes(io.Discard)), []spec.Entry{
		{Kind: spec.KindAgent, Name: "ro", Meta: map[string]any{"description": "d", "readonly": true}},
		{Kind: spec.KindAgent, Name: "rw", Meta: map[string]any{"description": "d", "readonly": false}},
		{Kind: spec.KindAgent, Name: "native", Meta: map[string]any{"description": "d", "readonly": true, "x-qwen": map[string]any{"disallowedTools": []any{"write_file"}}}},
		{Kind: spec.KindAgent, Name: "cleared", Meta: map[string]any{"description": "d", "readonly": true, "x-qwen": map[string]any{"disallowedTools": nil}}},
	}, ".qwen/agents", false)
	if err != nil {
		t.Fatalf("emit: %v", err)
	}
	want := map[string]any{
		"ro":      []any{"write_file", "edit", "notebook_edit"},
		"rw":      nil,
		"native":  []any{"write_file"},
		"cleared": nil,
	}
	for name, tools := range want {
		raw, err := os.ReadFile(".qwen/agents/" + name + ".md")
		if err != nil {
			t.Fatal(err)
		}
		entry, err := spec.ParseMarkdownBytes(spec.KindAgent, raw)
		if err != nil {
			t.Fatalf("parse: %v\n%s", err, raw)
		}
		if !reflect.DeepEqual(entry.Meta["disallowedTools"], tools) {
			t.Errorf("%s disallowedTools = %#v, want %#v\n%s", name, entry.Meta["disallowedTools"], tools, raw)
		}
		if _, ok := entry.Meta["readonly"]; ok {
			t.Errorf("%s wrote readonly:\n%s", name, raw)
		}
	}
}

func TestEmitAgents_WritesBackgroundAndHooks(t *testing.T) {
	testutil.TempCwd(t)
	hooks := map[string]any{"PreToolUse": []any{map[string]any{
		"matcher": "Bash",
		"hooks":   []any{map[string]any{"type": "command", "command": "./guard.sh"}},
	}}}
	err := New().EmitAgents(emit.NewSession(emit.NewNotes(io.Discard)), []spec.Entry{{
		Kind: spec.KindAgent, Name: "rev",
		Meta: map[string]any{"description": "Reviewer", "background": true, "hooks": hooks},
		Body: "Review.",
	}}, ".qwen/agents", false)
	if err != nil {
		t.Fatalf("emit: %v", err)
	}
	raw, err := os.ReadFile(".qwen/agents/rev.md")
	if err != nil {
		t.Fatal(err)
	}
	entry, err := spec.ParseMarkdownBytes(spec.KindAgent, raw)
	if err != nil {
		t.Fatalf("parse: %v\n%s", err, raw)
	}
	if entry.Meta["background"] != true {
		t.Errorf("background missing:\n%s", raw)
	}
	if !reflect.DeepEqual(entry.Meta["hooks"], hooks) {
		t.Errorf("hooks = %#v, want %#v\n%s", entry.Meta["hooks"], hooks, raw)
	}
}

func TestEmitAgents_SharedStopHookBecomesSubagentStop(t *testing.T) {
	testutil.TempCwd(t)
	stop := []any{map[string]any{"hooks": []any{map[string]any{"type": "command", "command": "./done.sh"}}}}
	native := []any{map[string]any{"hooks": []any{map[string]any{"type": "command", "command": "./native.sh"}}}}
	err := New().EmitAgents(emit.NewSession(emit.NewNotes(io.Discard)), []spec.Entry{
		{Kind: spec.KindAgent, Name: "shared", Meta: map[string]any{"description": "d", "hooks": map[string]any{"Stop": stop}}},
		{Kind: spec.KindAgent, Name: "native", Meta: map[string]any{"description": "d", "x-qwen": map[string]any{"hooks": map[string]any{"Stop": native}}}},
	}, ".qwen/agents", false)
	if err != nil {
		t.Fatalf("emit: %v", err)
	}
	for name, want := range map[string]map[string]any{
		"shared": {"SubagentStop": stop},
		"native": {"Stop": native},
	} {
		raw, err := os.ReadFile(".qwen/agents/" + name + ".md")
		if err != nil {
			t.Fatal(err)
		}
		entry, err := spec.ParseMarkdownBytes(spec.KindAgent, raw)
		if err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(entry.Meta["hooks"], want) {
			t.Errorf("%s hooks = %#v, want %#v", name, entry.Meta["hooks"], want)
		}
	}
}

func TestEmitAgents_NotesAgentHookEventQwenSkips(t *testing.T) {
	testutil.TempCwd(t)
	collector, notes := adaptertest.NewNotes()
	group := []any{map[string]any{"hooks": []any{map[string]any{"type": "command", "command": "./x.sh"}}}}
	err := New().EmitAgents(emit.NewSession(collector), []spec.Entry{{
		Kind: spec.KindAgent, Name: "rev",
		Meta: map[string]any{"description": "d", "hooks": map[string]any{"TaskCompleted": group, "FileChanged": group}},
	}}, ".qwen/agents", false)
	if err != nil {
		t.Fatal(err)
	}
	collector.FlushCoverageNotes()
	for _, event := range []string{"TaskCompleted", "FileChanged"} {
		if !strings.Contains(notes.String(), event) {
			t.Errorf("note must name the skipped event %s: %q", event, notes.String())
		}
	}
}

func TestEmitAgents_WritesPlanUnlessNativeModeIsSet(t *testing.T) {
	testutil.TempCwd(t)
	agents := []spec.Entry{
		{Kind: spec.KindAgent, Name: "planner", Meta: map[string]any{"permissionMode": "plan"}},
		{Kind: spec.KindAgent, Name: "native-mode", Meta: map[string]any{"permissionMode": "plan", "x-qwen": map[string]any{"approvalMode": "default"}}},
		{Kind: spec.KindAgent, Name: "native-alias", Meta: map[string]any{"permissionMode": "plan", "x-qwen": map[string]any{"permissionMode": "default"}}},
	}
	if err := New().EmitAgents(emit.NewSession(emit.NewNotes(io.Discard)), agents, ".qwen/agents", false); err != nil {
		t.Fatal(err)
	}
	for i, field := range []string{"approvalMode: plan", "approvalMode: default", "permissionMode: default"} {
		data, err := os.ReadFile(".qwen/agents/" + agents[i].Name + ".md")
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(data), field) || i != 0 && strings.Contains(string(data), "approvalMode: plan") {
			t.Errorf("%s: expected %q, got %s", agents[i].Name, field, data)
		}
	}
}
