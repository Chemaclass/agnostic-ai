package cli

import (
	"maps"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/spec"
)

func objectMatcherHook(meta map[string]any) spec.Entry {
	base := map[string]any{"event": "PostToolUse"}
	maps.Copy(base, meta)
	return spec.Entry{Kind: spec.KindHook, Name: "scoped", Path: "hooks/scoped.yaml", Meta: base}
}

func TestLintObjectMatcher(t *testing.T) {
	support := kindSupport{spec.KindHook: setOf("kiro", "claude", "codex", "kimi", "grok")}
	object := map[string]any{"session_type": []any{"main"}}
	arrayMatcher := []any{"Edit"}
	const (
		kiroOnly = "only kiro reads it; move it to x-kiro.matcher"
		noOne    = "no target reads it"
	)
	tests := []struct {
		name    string
		meta    map[string]any
		targets []string
		list    string
		advice  string
	}{
		{"default targets", map[string]any{"matcher": object, "event": "SessionStart"}, []string{"kiro", "claude", "codex"}, "claude, codex do not read", kiroOnly},
		{"per-spec targets", map[string]any{"matcher": object, "event": "SessionStart", "targets": []any{"kiro", "codex"}}, []string{"kiro", "claude", "codex"}, "codex does not read", kiroOnly},
		{"object on a tool event", map[string]any{"matcher": object}, []string{"kiro", "claude", "codex"}, "claude, codex do not read", noOne},
		{"kiro only spec", map[string]any{"matcher": object, "targets": []any{"kiro"}}, []string{"kiro", "claude", "codex"}, "", ""},
		{"kiro only config", map[string]any{"matcher": object}, []string{"kiro"}, "", ""},
		{"string matcher", map[string]any{"matcher": "Edit"}, []string{"kiro", "claude"}, "", ""},
		{"x-kiro matcher", map[string]any{"x-kiro": map[string]any{"matcher": object}}, []string{"kiro", "claude"}, "", ""},
		{"target string matcher", map[string]any{"matcher": object, "x-claude": map[string]any{"matcher": "Edit"}}, []string{"kiro", "claude"}, "", ""},
		{"target string matcher keeps the others", map[string]any{"matcher": object, "x-claude": map[string]any{"matcher": "Edit"}}, []string{"kiro", "claude", "codex"}, "codex does not read", noOne},
		{"target object over a string", map[string]any{"matcher": "Edit", "x-claude": map[string]any{"matcher": object}}, []string{"kiro", "claude", "codex"}, "claude does not read", noOne},
		{"target without the event", map[string]any{"matcher": object, "event": "PostFileSave"}, []string{"kiro", "codex"}, "", ""},
		{"array matcher", map[string]any{"matcher": arrayMatcher}, []string{"kiro", "claude"}, "claude does not read", noOne},
		{"kimi and grok left out", map[string]any{"matcher": object}, []string{"kiro", "kimi", "grok"}, "", ""},
		{"target without hooks", map[string]any{"matcher": object}, []string{"kiro", "windsurf"}, "", ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := lintObjectMatcher(tt.targets, support, []spec.Entry{objectMatcherHook(tt.meta)})
			if tt.list == "" {
				if len(got) != 0 {
					t.Fatalf("expected no finding, got %v", got)
				}
				return
			}
			if len(got) != 1 || got[0].Code != "LINT074" || got[0].Severity != lintWarn || got[0].Path != "hooks/scoped.yaml" {
				t.Fatalf("expected one LINT074 warning, got %v", got)
			}
			if !strings.Contains(got[0].Message, "matcher that "+tt.list+", so") || !strings.Contains(got[0].Message, tt.advice) {
				t.Errorf("message %q lacks %q or %q", got[0].Message, tt.list, tt.advice)
			}
		})
	}
}

func TestLintHookMatcherMisuse_ObjectMatcherKeepsLINT005Quiet(t *testing.T) {
	hook := objectMatcherHook(map[string]any{"event": "Stop", "matcher": map[string]any{"session_type": []any{"main"}}})
	if got := lintHookMatcherMisuse([]spec.Entry{hook}); len(got) != 0 {
		t.Errorf("expected no LINT005 for an object matcher, got %v", got)
	}
}
