//go:build js && wasm

package main

import (
	"syscall/js"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/spec"
)

func TestParseEntry_ReadsYAMLKindsWithoutFrontmatter(t *testing.T) {
	for _, kind := range []spec.Kind{spec.KindHook, spec.KindMCP, spec.KindSettings, spec.KindEnvironment} {
		entry, err := parseEntry(kind, "name: sample\nmodel: opus\n")
		if err != nil {
			t.Fatalf("%s: %v", kind, err)
		}
		if entry.Name != "sample" || entry.Meta["model"] != "opus" {
			t.Errorf("%s spec must parse as YAML, got name %q meta %v", kind, entry.Name, entry.Meta)
		}
	}
}

func TestRender_GooseHookCapturesPluginFiles(t *testing.T) {
	fs := js.Global().Get("fs")
	lstat := fs.Get("lstat")
	unavailable := js.FuncOf(func(_ js.Value, args []js.Value) any {
		err := js.Global().Get("Error").New("not implemented on js")
		err.Set("code", "ENOSYS")
		args[len(args)-1].Invoke(err)
		return nil
	})
	fs.Set("lstat", unavailable)
	defer func() {
		fs.Set("lstat", lstat)
		unavailable.Release()
	}()

	const hook = "name: grouped\nevent: PreToolUse\nmatcher: Read\ncommand: echo grouped\n"
	result := render(js.Undefined(), []js.Value{
		js.ValueOf("hook"), js.ValueOf(hook), js.ValueOf([]any{"goose"}),
	}).(js.Value)
	if errs := result.Get("errors"); errs.Length() != 0 {
		t.Fatalf("render Goose hook: %s", errs.Index(0).Get("message").String())
	}

	files := result.Get("files")
	paths := make(map[string]bool, files.Length())
	for i := 0; i < files.Length(); i++ {
		paths[files.Index(i).Get("path").String()] = true
	}
	for _, path := range []string{
		".agents/plugins/agnostic-ai/plugin.json",
		".agents/plugins/agnostic-ai/hooks/hooks.json",
	} {
		if !paths[path] {
			t.Errorf("missing rendered file %s", path)
		}
	}
}
