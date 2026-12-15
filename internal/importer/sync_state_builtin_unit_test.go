package importer

import (
	"strings"
	"testing"
)

func TestMaterializedBuiltinPath(t *testing.T) {
	hash := strings.Repeat("a1", 32)
	for key, want := range map[string]bool{
		"/tmp/agnostic-ai-builtin-memory-123456/hooks/x.yaml":                   true,
		"/var/folders/T/agnostic-ai-builtin-handoff-hook-9/skills/a/SKILL.md":   true,
		"C:/Users/me/AppData/Local/Temp/agnostic-ai-builtin-rtk-77/rules/a.md":  true,
		"/Users/me/Library/Caches/agnostic-ai/builtins/" + hash + "/rules/a.md": true,
		".agnostic-ai/skills/agnostic-ai-builtin-notes/SKILL.md":                false,
		"/work/proj/.agnostic-ai/skills/agnostic-ai-builtin-notes/SKILL.md":     false,
		"/work/agnostic-ai/builtins/notes/a.md":                                 false,
		"/tmp/agnostic-ai-builtin-memory-12x/hooks/x.yaml":                      false,
	} {
		if got := materializedBuiltinPath(key); got != want {
			t.Errorf("materializedBuiltinPath(%q) = %v, want %v", key, got, want)
		}
	}
}
