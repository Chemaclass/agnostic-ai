package adapters

import (
	"strings"
	"testing"
)

type mcpCommandListAdapter struct{ Adapter }

func (mcpCommandListAdapter) Name() string                { return "test-command-list" }
func (mcpCommandListAdapter) AcceptsMCPCommandList() bool { return true }

func TestEmit_UsesDeclaredMCPCommandListSupport(t *testing.T) {
	a := mcpCommandListAdapter{registry["vibe"]}
	registry[a.Name()] = a
	t.Cleanup(func() { delete(registry, a.Name()) })

	mcps := mcpEntry("docs", map[string]any{"command": []any{"uvx", "server"}})
	got, _ := emitMCPEntries(t, a.Name(), mcps)
	if !strings.Contains(got, `command = ["uvx", "server"]`) {
		t.Errorf("missing native command list: %s", got)
	}
}
