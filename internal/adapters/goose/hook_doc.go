package goose

import (
	"encoding/json"
	"path/filepath"

	"github.com/chemaclass/agnostic-ai/internal/adapters/internal/emit"
	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/spec"
)

// HooksFilePath is the plugin hooks file sync writes Goose's hooks to.
func HooksFilePath(cfg *config.Config) string {
	return emit.OutputHooksFile(cfg, target, defaultHooksFile)
}

// PluginRoot is the plugin directory Goose sets PLUGIN_ROOT to.
func PluginRoot(cfg *config.Config) string {
	return filepath.ToSlash(filepath.Dir(filepath.Dir(HooksFilePath(cfg))))
}

// HookDoc renders the hooks file sync writes for h alone, or nil when h
// produces no handler.
func HookDoc(cfg *config.Config, h spec.Entry, notes *emit.Notes) ([]byte, error) {
	doc := buildHooksInto(notes, []spec.Entry{h}, filepath.ToSlash(filepath.Dir(HooksFilePath(cfg))))
	if doc == nil {
		return nil, nil
	}
	return json.Marshal(doc)
}

// UserHooksFile renders the user-level plugin hooks file, or nil when no
// hook produces a handler. Commands reference scripts in scriptsDir.
func UserHooksFile(hooks []spec.Entry, scriptsDir string, collectors ...*emit.Notes) ([]byte, error) {
	doc := buildHooksWith(emit.FirstNotes(collectors), hooks, func(command string, meta map[string]any) string {
		return emit.RewriteUserHookPath(command, target, scriptsDir, meta)
	}, func(path string) string {
		return emit.RewriteUserHookPath(path, target, scriptsDir)
	})
	if doc == nil {
		return nil, nil
	}
	body, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		return nil, err
	}
	return append(body, '\n'), nil
}

// UserPluginManifest renders the manifest for the user-level plugin
// named by the directory root.
func UserPluginManifest(root string) ([]byte, error) {
	body, err := json.MarshalIndent(map[string]string{
		"name":        filepath.Base(root),
		"version":     "1.0.0",
		"description": "Managed by agnostic-ai",
	}, "", "  ")
	if err != nil {
		return nil, err
	}
	return append(body, '\n'), nil
}

func (Adapter) HooksFile(cfg *config.Config, _, _ string) string {
	return HooksFilePath(cfg)
}

func (Adapter) HookRunDocument(cfg *config.Config, h spec.Entry, notes *emit.Notes) ([]byte, error) {
	return HookDoc(cfg, h, notes)
}
