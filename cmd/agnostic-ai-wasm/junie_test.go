//go:build js && wasm

package main

import (
	"strings"
	"syscall/js"
	"testing"
)

func TestRender_JunieRuleWithoutFilesystem(t *testing.T) {
	fs := js.Global().Get("fs")
	open := fs.Get("open")
	unavailable := js.FuncOf(func(_ js.Value, args []js.Value) any {
		err := js.Global().Get("Error").New("not implemented on js")
		err.Set("code", "ENOSYS")
		args[len(args)-1].Invoke(err)
		return nil
	})
	fs.Set("open", unavailable)
	defer func() {
		fs.Set("open", open)
		unavailable.Release()
	}()

	const body = "Keep setup short."
	result := render(js.Undefined(), []js.Value{
		js.ValueOf("rule"),
		js.ValueOf("---\nname: setup-note\n---\n" + body + "\n"),
		js.ValueOf([]any{"junie"}),
	}).(js.Value)
	if errs := result.Get("errors"); errs.Length() != 0 {
		t.Fatalf("Junie render errors: %s", js.Global().Get("JSON").Call("stringify", errs).String())
	}
	files := result.Get("files")
	for i := 0; i < files.Length(); i++ {
		file := files.Index(i)
		if file.Get("target").String() == "junie" && file.Get("path").String() == ".junie/AGENTS.md" {
			if content := file.Get("content").String(); !strings.Contains(content, body) {
				t.Errorf(".junie/AGENTS.md is missing the rule body:\n%s", content)
			}
			return
		}
	}
	t.Error("Junie render did not return .junie/AGENTS.md")
}
