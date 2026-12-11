package openhands

import (
	"encoding/json"

	"github.com/chemaclass/agnostic-ai/internal/adapters/internal/emit"
	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/spec"
)

// HooksFilePath is the file sync writes OpenHands hooks to.
func HooksFilePath(cfg *config.Config) string {
	return emit.OutputHooksFile(cfg, target, defaultHooksFile)
}

// HookDoc renders the hooks file sync writes for h alone, or nil when h
// produces no handler.
func HookDoc(h spec.Entry, notes *emit.Notes) ([]byte, error) {
	doc, err := buildHooks([]spec.Entry{h}, notes, func(h spec.Entry, command string) string {
		return emit.WrapPortableHook(h, target, emit.ShellHookCommand(command, target, h.Meta))
	})
	if err != nil || doc == nil {
		return nil, err
	}
	return json.Marshal(doc)
}

func (Adapter) HooksFile(cfg *config.Config, _, _ string) string {
	return HooksFilePath(cfg)
}

func (Adapter) HookRunDocument(_ *config.Config, h spec.Entry, notes *emit.Notes) ([]byte, error) {
	return HookDoc(h, notes)
}
