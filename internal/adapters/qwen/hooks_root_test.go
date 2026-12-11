package qwen

import (
	"io"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/adapters/internal/emit"
	"github.com/chemaclass/agnostic-ai/internal/spec"
	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

func TestReportHookProjectRoot_ExecFormExpandsBracedRoot(t *testing.T) {
	testutil.TempCwd(t)
	for _, tc := range []struct {
		name  string
		meta  map[string]any
		wraps bool
		ok    bool
	}{
		{"braced arg", map[string]any{"event": "PreToolUse", "command": "node", "args": []any{"${CLAUDE_PROJECT_DIR}/.qwen/hooks/check.js"}}, false, true},
		{"braced command", map[string]any{"event": "PreToolUse", "command": "${CLAUDE_PROJECT_DIR}/bin/check", "args": []any{"--strict"}}, false, true},
		{"bare arg", map[string]any{"event": "PreToolUse", "command": "node", "args": []any{"$CLAUDE_PROJECT_DIR/.qwen/hooks/check.js"}}, false, false},
		{"decision wrapper", map[string]any{"event": "PreToolUse", "command": "node", "args": []any{"${CLAUDE_PROJECT_DIR}/check.js"}}, true, false},
	} {
		for _, userLevel := range []bool{false, true} {
			hook := spec.Entry{Kind: spec.KindHook, Name: "guard", Meta: tc.meta}
			if tc.wraps {
				hook.PortableOn, hook.PortableDecision = "before-tool", true
			}
			err := emit.NewNotes(io.Discard).ReportHookProjectRoot(target, []spec.Entry{hook}, emit.OnUnsupportedError, userLevel)
			if (err == nil) != tc.ok {
				t.Errorf("%s user=%v: err=%v, want ok=%v", tc.name, userLevel, err, tc.ok)
			}
		}
	}
}
