package adapters

import (
	"bytes"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/adapters/internal/adaptertest"
	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/spec"
	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

type declaringHookHandlerKeysAdapter struct{ Adapter }

func (declaringHookHandlerKeysAdapter) Name() string { return "native-hook-key-test" }
func (declaringHookHandlerKeysAdapter) NativeHookHandlerKeys() []string {
	return []string{"nativeOnly"}
}

func TestTargetHook_UsesRegisteredNativeHandlerKeys(t *testing.T) {
	a := declaringHookHandlerKeysAdapter{registry["claude"]}
	registry[a.Name()] = a
	t.Cleanup(func() { delete(registry, a.Name()) })

	hook := spec.Entry{Kind: spec.KindHook, Name: "guard", Meta: map[string]any{
		"x-" + a.Name(): map[string]any{"nativeOnly": "value"},
	}}
	if got := TargetHook(a.Name(), hook).Meta["nativeOnly"]; got != "value" {
		t.Errorf("nativeOnly = %v, want value from the declared target override", got)
	}
}

func TestEmitWithProvenance_ResolvesQoderNativeHookOverrides(t *testing.T) {
	testutil.TempCwd(t)
	var warnings bytes.Buffer
	notes := NewNotes(&warnings)
	bundle := spec.NewBundle([]spec.Entry{
		{Kind: spec.KindHook, Name: "guard", Meta: map[string]any{
			"event":   "PreToolUse",
			"command": "echo hi",
			"if":      "Bash(pwd)",
			"x-qoder": map[string]any{
				"if":          "Bash(git *)",
				"async":       "true",
				"asyncRewake": true,
				"shell":       "bash",
				"once":        true,
			},
		}},
		{Kind: spec.KindHook, Name: "fallback", Meta: map[string]any{
			"event":   "PreToolUse",
			"command": "echo fallback",
			"if":      "Bash(ls *)",
			"x-qoder": map[string]any{"if": 42},
		}},
	})
	if err := EmitWithProvenance(NewSession(notes), registry["qoder"], bundle, &config.Config{Targets: []string{"qoder"}}, false); err != nil {
		t.Fatal(err)
	}
	got := adaptertest.ReadFile(t, ".qoder/settings.json")
	adaptertest.AssertContainsAll(t, got,
		`"if": "Bash(git *)"`, `"async": true`, `"asyncRewake": true`,
		`"shell": "bash"`, `"once": true`, `"if": "Bash(ls *)"`,
	)
	if strings.Contains(got, "Bash(pwd)") {
		t.Errorf("portable filter survived a valid Qoder override:\n%s", got)
	}
	notes.FlushCoverageNotes()
	if !strings.Contains(warnings.String(), "Qoder only honors once for session-scoped hooks") {
		t.Errorf("missing settings-hook once note: %q", warnings.String())
	}
}
