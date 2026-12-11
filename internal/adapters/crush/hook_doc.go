package crush

import (
	"fmt"

	"github.com/chemaclass/agnostic-ai/internal/adapters/internal/emit"
	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/hookrun"
	"github.com/chemaclass/agnostic-ai/internal/spec"
)

// HooksFilePath is the file sync writes Crush's hooks to.
func HooksFilePath(cfg *config.Config) string {
	return emit.OutputMCPFile(cfg, target, defaultMCPFile)
}

// HookDoc renders the crush.json hooks sync writes for h alone, or nil
// when h produces no handler.
func HookDoc(h spec.Entry, collectors ...*emit.Notes) ([]byte, error) {
	block, err := buildHooksBlock([]spec.Entry{h}, emit.FirstNotes(collectors))
	if err != nil {
		return nil, err
	}
	if block == nil {
		return nil, nil
	}
	return emit.MarshalJSONIndent(map[string]any{"hooks": block})
}

func (Adapter) HooksFile(cfg *config.Config, _, _ string) string {
	return HooksFilePath(cfg)
}

func (Adapter) HookRunHandlers(_ *config.Config, h spec.Entry, notes *emit.Notes) ([]hookrun.Handler, error) {
	doc, err := HookDoc(h, notes)
	if err != nil {
		return nil, err
	}
	handlers, err := hookrun.CrushHandlers(doc)
	if err != nil {
		return nil, fmt.Errorf("parse %s: %w", h.Path, err)
	}
	return handlers, nil
}
