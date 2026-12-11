package openhands

import (
	"errors"
	"fmt"
	"slices"

	"github.com/chemaclass/agnostic-ai/internal/adapters/internal/emit"
)

// HookEntry is the native OpenHands SDK handler under a matcher group.
// A plugin loader supplies plugin_root and it is not part of this file mapping.
type HookEntry struct {
	Type          string   `json:"type"`
	Command       string   `json:"command,omitempty"`
	Timeout       *int     `json:"timeout,omitempty"`
	Async         bool     `json:"async,omitempty"`
	Name          string   `json:"name,omitempty"`
	Prompt        string   `json:"prompt,omitempty"`
	SystemPrompt  string   `json:"system_prompt,omitempty"`
	Tools         []string `json:"tools,omitempty"`
	MaxIterations *int     `json:"max_iterations,omitempty"`
}

// HookGroup is one OpenHands matcher and its ordered handlers.
type HookGroup struct {
	Matcher string      `json:"matcher"`
	Hooks   []HookEntry `json:"hooks"`
}

func (h HookEntry) IsModel() bool { return h.Type == "prompt" || h.Type == "agent" }

func (h HookEntry) ValidateModel() error {
	switch {
	case h.Command != "":
		return fmt.Errorf("OpenHands %s hooks require no command", h.Type)
	case h.Async:
		return fmt.Errorf("OpenHands %s hooks require async to be off", h.Type)
	case h.Type == "prompt" && h.Prompt == "":
		return errors.New("OpenHands prompt hooks require prompt text")
	}
	return nil
}

// ModelHookFromMeta reads either SDK model handler and its native fields.
func ModelHookFromMeta(meta map[string]any) (HookEntry, bool, error) {
	native, _ := meta["x-openhands"].(map[string]any)
	value, declared := native["type"]
	if !declared && (meta["target"] == target || slices.Contains(emit.StringSlice(meta["targets"]), target)) {
		value = meta["type"]
	}
	kind, _ := value.(string)
	h := HookEntry{Type: kind}
	if !h.IsModel() {
		return HookEntry{}, false, nil
	}
	resolved := emit.ResolveMeta(meta, target)
	h.Name, _ = native["name"].(string)
	h.Prompt, _ = resolved["prompt"].(string)
	h.SystemPrompt, _ = resolved["system_prompt"].(string)
	h.Tools = emit.StringSlice(resolved["tools"])
	if resolved["max_iterations"] != nil {
		h.MaxIterations = new(emit.HookIntMeta(resolved, "max_iterations"))
	}
	if resolved["timeout"] != nil {
		h.Timeout = new(emit.HookIntMeta(resolved, "timeout"))
	}
	h.Async = emit.HookBoolMeta(resolved, "async")
	if commands := emit.HookCommands(resolved["command"]); len(commands) > 0 {
		h.Command = commands[0]
	}
	return h, true, h.ValidateModel()
}
