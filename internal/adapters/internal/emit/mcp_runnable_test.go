package emit

import (
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/spec"
)

func TestRunnableMCPs_LeavesOutAServerWithNoCommandOrURL(t *testing.T) {
	buf := &strings.Builder{}
	prev := Warner()
	SetWarner(buf)
	t.Cleanup(func() { SetWarner(prev) })
	ResetCoverageNotes()
	t.Cleanup(ResetCoverageNotes)

	mcp := func(name string, meta map[string]any) spec.Entry {
		return spec.Entry{Kind: spec.KindMCP, Name: name, Meta: meta}
	}
	in := []spec.Entry{
		mcp("stdio", map[string]any{"command": "npx"}),
		mcp("number", map[string]any{"command": 5}),
		mcp("remote", map[string]any{"url": "https://x.test/mcp", "type": "http"}),
		mcp("no-url", map[string]any{"type": "http", "url": 7}),
		mcp("native", map[string]any{"x-codex": map[string]any{"command": "native"}}),
		mcp("blank", map[string]any{"command": "  "}),
		mcp("untyped-url", map[string]any{"url": "https://x.test/mcp"}),
		mcp("url-list", map[string]any{"type": "http", "url": []any{"https://x.test/mcp"}}),
		mcp("words", map[string]any{"command": []any{"npx", "x"}}),
		mcp("off", map[string]any{"disabled": true}),
		mcp("on", map[string]any{"disabled": false}),
	}
	out := RunnableMCPs(nil, "codex", in)
	var names []string
	for _, e := range out {
		names = append(names, e.Name)
	}
	if got := strings.Join(names, ","); got != "stdio,remote,native,off" {
		t.Errorf("kept %s, want stdio,remote,native,off", got)
	}
	if len(in) != 11 {
		t.Error("the input must stay as it was")
	}
	if !OmittedEntry("codex", spec.KindMCP, "number") || OmittedEntry("codex", spec.KindMCP, "stdio") {
		t.Error("only a server left out must count as omitted for the read summary")
	}
	FlushCoverageNotes()
	got := buf.String()
	for _, want := range []string{`"number"`, `"no-url"`, `"blank"`, `"url-list"`, `"words"`, `"on"`, `"untyped-url"`, "6 "} {
		if !strings.Contains(got, want) {
			t.Errorf("note misses %s: %q", want, got)
		}
	}
}

func TestRunnableMCPs_KeepsEveryServerWhenAllAreUsable(t *testing.T) {
	in := []spec.Entry{{Kind: spec.KindMCP, Name: "a", Meta: map[string]any{"command": "npx"}}}
	if out := RunnableMCPs(nil, "claude", in); len(out) != 1 {
		t.Errorf("got %v", out)
	}
	if out := RunnableMCPs(nil, "pi", []spec.Entry{{Kind: spec.KindMCP, Name: "control", Meta: map[string]any{"lifecycle": "lazy"}}}); len(out) != 1 {
		t.Errorf("pi takes control-only entries, got %v", out)
	}
}

// Vibe reads a command list, so it keeps one that other tools lose.
func TestRunnableMCPs_VibeKeepsACommandList(t *testing.T) {
	ResetCoverageNotes()
	t.Cleanup(ResetCoverageNotes)
	in := []spec.Entry{{Kind: spec.KindMCP, Name: "words", Meta: map[string]any{"command": []any{"uvx", "server"}}}}
	if out := RunnableMCPs(nil, "vibe", in); len(out) != 1 {
		t.Errorf("vibe must keep the server, got %v", out)
	}
	if out := RunnableMCPs(nil, "codex", in); len(out) != 0 {
		t.Errorf("codex cannot read the list, got %v", out)
	}
}

// A url with no type reads as a stdio server with no command, so most
// targets write nothing or a bare entry for it. These four write the url.
func TestRunnableMCPs_KeepsAUntypedURLForTargetsThatReadItAsRemote(t *testing.T) {
	ResetCoverageNotes()
	t.Cleanup(ResetCoverageNotes)
	in := []spec.Entry{{Kind: spec.KindMCP, Name: "typeless", Meta: map[string]any{"url": "https://x.test/mcp"}}}
	for _, target := range []string{"grok", "kimi", "pi", "vibe"} {
		if out := RunnableMCPs(nil, target, in); len(out) != 1 {
			t.Errorf("%s must keep a url with no type, got %v", target, out)
		}
	}
}

func TestRunnableMCPs_NamesTheMissingTypeForAnUntypedURL(t *testing.T) {
	buf := &strings.Builder{}
	prev := Warner()
	SetWarner(buf)
	t.Cleanup(func() { SetWarner(prev) })
	ResetCoverageNotes()
	t.Cleanup(ResetCoverageNotes)
	in := []spec.Entry{
		{Kind: spec.KindMCP, Name: "typeless", Meta: map[string]any{"url": "https://x.test/mcp"}},
		{Kind: spec.KindMCP, Name: "typed", Meta: map[string]any{"url": "https://x.test/mcp", "type": "http"}},
		{Kind: spec.KindMCP, Name: "local", Meta: map[string]any{"command": "npx"}},
		{Kind: spec.KindMCP, Name: "native-url", Meta: map[string]any{"url": "https://x.test/mcp", "httpUrl": "https://x.test/http"}},
		{Kind: spec.KindMCP, Name: "native", Meta: map[string]any{"url": "https://x.test/mcp", "x-junie": map[string]any{"timeout": 1000}}},
	}
	for _, target := range []string{"junie", "claude", "cursor", "codex", "copilot", "opencode"} {
		out := RunnableMCPs(nil, target, in)
		var names []string
		for _, e := range out {
			names = append(names, e.Name)
		}
		want := "typed,local,native-url"
		if target == "junie" {
			want = "typed,local,native-url,native"
		}
		if got := strings.Join(names, ","); got != want {
			t.Errorf("%s kept %s, want %s", target, got, want)
		}
		if !OmittedEntry(target, spec.KindMCP, "typeless") {
			t.Errorf("%s: the omitted server must not count in the read summary", target)
		}
	}
	FlushCoverageNotes()
	got := buf.String()
	for _, want := range []string{`"typeless"`, "type: http", "sse", "ws"} {
		if !strings.Contains(got, want) {
			t.Errorf("note misses %s: %q", want, got)
		}
	}
	if strings.Contains(got, "needs a command or a url") {
		t.Errorf("an untyped url must not get the no-command note: %q", got)
	}
}
