package copilot

import (
	"encoding/json"
	"fmt"

	"github.com/chemaclass/agnostic-ai/internal/adapters/internal/emit"
	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/hookrun"
	"github.com/chemaclass/agnostic-ai/internal/spec"
)

// HooksFilePath is the file sync writes Copilot's hooks to.
func HooksFilePath(cfg *config.Config) string {
	return emit.OutputHooksFile(cfg, target, defaultHooksFile)
}

// HookDoc renders the hooks file sync writes for h alone, or nil when h
// produces no entry.
func HookDoc(h spec.Entry, notes *emit.Notes) ([]byte, error) {
	doc := buildHooksAt(notes, []spec.Entry{h})
	if doc == nil {
		return nil, nil
	}
	return json.Marshal(doc)
}

func (Adapter) HooksFile(cfg *config.Config, _, _ string) string {
	return HooksFilePath(cfg)
}

func (Adapter) HookRunHandlers(_ *config.Config, h spec.Entry, notes *emit.Notes) ([]hookrun.Handler, error) {
	doc, err := HookDoc(h, notes)
	if err != nil {
		return nil, err
	}
	event, _ := h.Meta["event"].(string)
	handlers, err := hookrun.CopilotHandlers(doc, event)
	if err != nil {
		return nil, fmt.Errorf("parse %s: %w", h.Path, err)
	}
	return handlers, nil
}
