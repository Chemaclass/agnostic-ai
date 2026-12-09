package qoder

import (
	"encoding/json"
	"fmt"

	"github.com/chemaclass/agnostic-ai/internal/adapters/internal/emit"
	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/hookrun"
	"github.com/chemaclass/agnostic-ai/internal/spec"
)

// SettingsFilePath is the file sync merges Qoder's hooks into.
func SettingsFilePath(cfg *config.Config) string {
	return emit.OutputMCPFile(cfg, target, defaultMCPFile)
}

// HookDoc renders the `{"hooks": ...}` block sync merges into
// `.qoder/settings.json` for h alone, or nil when h produces no handler.
func HookDoc(h spec.Entry, notes *emit.Notes) ([]byte, error) {
	block := buildHooksBlock([]spec.Entry{h}, notes)
	if block == nil {
		return nil, nil
	}
	return json.Marshal(map[string]any{qoderHooksKey: block})
}

func (Adapter) HooksFile(cfg *config.Config, _, _ string) string {
	return SettingsFilePath(cfg)
}

func (Adapter) HookRunHandlers(_ *config.Config, h spec.Entry, notes *emit.Notes) ([]hookrun.Handler, error) {
	doc, err := HookDoc(h, notes)
	if err != nil {
		return nil, err
	}
	event, _ := h.Meta["event"].(string)
	handlers, err := hookrun.QoderHandlers(doc, event)
	if err != nil {
		return nil, fmt.Errorf("parse %s: %w", h.Path, err)
	}
	return handlers, nil
}
