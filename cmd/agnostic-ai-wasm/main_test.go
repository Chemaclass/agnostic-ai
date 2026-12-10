//go:build js && wasm

package main

import (
	"slices"
	"strings"
	"syscall/js"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/spec"
)

func TestRender_EmitsOneEntryOfEachKind(t *testing.T) {
	const markdownBody = "---\nname: example\ndescription: Review the sample.\n---\n\nReview the sample output.\n"
	cases := []struct {
		kind                 spec.Kind
		target, source, path string
		content              string
	}{
		{spec.KindAgent, "claude", markdownBody, ".claude/agents/example.md", "Review the sample output."},
		{spec.KindSkill, "claude", markdownBody, ".claude/skills/example/SKILL.md", "Review the sample output."},
		{spec.KindRule, "codex", markdownBody, "AGENTS.md", "Review the sample output."},
		{spec.KindHook, "claude", "name: example\nevent: PreToolUse\nmatcher: Write\ncommand: echo example\n", ".claude/settings.json", "echo example"},
		{spec.KindMCP, "claude", "name: example\ntype: stdio\ncommand: example-mcp\n", ".mcp.json", "example-mcp"},
		{spec.KindCommand, "claude", markdownBody, ".claude/commands/example.md", "Review the sample output."},
		{spec.KindSettings, "claude", "name: example\nmodel: sonnet\n", ".claude/settings.json", "sonnet"},
		{spec.KindReview, "codex", markdownBody, "AGENTS.md", "Review the sample output."},
		{spec.KindEnvironment, "copilot", "name: example\ninstall: npm ci\nx-copilot:\n  setup-steps: true\n", ".github/workflows/copilot-setup-steps.yml", "npm ci"},
		{spec.KindIgnore, "cursor", "---\nname: example\n---\n\nextras/\n", ".cursorignore", "extras/"},
	}
	wantPaths := map[spec.Kind][]string{
		spec.KindAgent:       {".claude/agents/example.md", "CLAUDE.md"},
		spec.KindSkill:       {".claude/skills/example/SKILL.md", "CLAUDE.md"},
		spec.KindRule:        {"AGENTS.md"},
		spec.KindHook:        {".claude/settings.json", "CLAUDE.md"},
		spec.KindMCP:         {".mcp.json", "CLAUDE.md"},
		spec.KindCommand:     {".claude/commands/example.md", "CLAUDE.md"},
		spec.KindSettings:    {".claude/settings.json", "CLAUDE.md"},
		spec.KindReview:      {"AGENTS.md"},
		spec.KindEnvironment: {".github/copilot-instructions.md", ".github/workflows/copilot-setup-steps.yml"},
		spec.KindIgnore:      {".cursorignore"},
	}
	for _, tc := range cases {
		t.Run(string(tc.kind), func(t *testing.T) {
			result := render(js.Undefined(), []js.Value{
				js.ValueOf(" " + strings.ToUpper(string(tc.kind)) + " "), js.ValueOf(tc.source), js.ValueOf([]any{tc.target}),
			}).(js.Value)
			if errs := result.Get("errors"); errs.Length() != 0 {
				t.Fatalf("render %s: %s", tc.kind, errs.Index(0).Get("message").String())
			}
			var paths []string
			matchedContent := false
			files := result.Get("files")
			for i := 0; i < files.Length(); i++ {
				file := files.Index(i)
				path := file.Get("path").String()
				paths = append(paths, path)
				if path == tc.path && strings.Contains(file.Get("content").String(), tc.content) {
					matchedContent = true
				}
			}
			slices.Sort(paths)
			if want := wantPaths[tc.kind]; !slices.Equal(paths, want) {
				t.Errorf("rendered files = %v, want %v", paths, want)
			}
			if !matchedContent {
				t.Errorf("no %s containing %q", tc.path, tc.content)
			}
		})
	}
}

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
