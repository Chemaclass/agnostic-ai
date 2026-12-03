package adapters

import (
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/spec"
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
