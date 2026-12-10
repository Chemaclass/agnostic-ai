package cursor

import (
	"fmt"

	"github.com/chemaclass/agnostic-ai/internal/adapters/internal/emit"
	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/hookrun"
	"github.com/chemaclass/agnostic-ai/internal/spec"
)

// HooksFilePath is the file sync writes Cursor's hooks to.
func HooksFilePath(cfg *config.Config) string {
	return emit.OutputHooksFile(cfg, target, defaultHooksFile)
}

// HookDoc renders the hooks file sync writes for h alone, or nil when h
// produces no handler.
func HookDoc(h spec.Entry) ([]byte, error) {
	byEvent := buildHooks([]spec.Entry{h}, false)
	if len(byEvent) == 0 {
		return nil, nil
	}
	return emit.MarshalJSONIndent(hooksDoc{Version: 1, Hooks: byEvent})
}

func (Adapter) HooksFile(cfg *config.Config, _, _ string) string {
	return HooksFilePath(cfg)
}

func (Adapter) HookRunHandlers(_ *config.Config, h spec.Entry, _ *emit.Notes) ([]hookrun.Handler, error) {
	doc, err := HookDoc(h)
	if err != nil {
		return nil, err
	}
	event, _ := h.Meta["event"].(string)
	handlers, err := hookrun.CursorHandlers(doc, event, HookTargetCommand)
	if err != nil {
		return nil, fmt.Errorf("parse %s: %w", h.Path, err)
	}
	return handlers, nil
}
