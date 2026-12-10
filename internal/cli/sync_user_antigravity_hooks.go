package cli

import (
	"slices"

	"github.com/chemaclass/agnostic-ai/internal/adapters/antigravity"
	"github.com/chemaclass/agnostic-ai/internal/jsonvalue"
	"github.com/chemaclass/agnostic-ai/internal/spec"
)

func explicitAntigravityHomeHook(h spec.Entry) bool {
	const target = "antigravity"
	if h.Layer == layerNameBuiltin || !h.EmitsTo(target) {
		return false
	}
	if h.Meta["target"] == target {
		return true
	}
	if targets, ok := h.Meta["targets"].([]string); ok {
		return slices.Contains(targets, target)
	}
	return slices.Contains(jsonvalue.StringSlice(h.Meta["targets"]), target)
}

func (p *userPlan) planAntigravityHooks(path, scriptsDir string, hooks []spec.Entry) error {
	const target = "antigravity"
	p.showsHooks(target)
	definitions := antigravity.UserHookDefinitions(hooks, scriptsDir, p.notes)
	var want []userSetting
	for _, hook := range hooks {
		if def, ok := definitions[hook.Name]; ok {
			p.showHook(target, hook.Name, def)
			want = append(want, userSetting{target: target, key: hook.Name, value: def, field: "name", source: hook.Path})
		}
	}
	previous := map[string]any{}
	for name, records := range p.old.Hooks[target] {
		if len(records) == 1 {
			previous[name] = records[0]
		}
	}
	if len(want) == 0 && len(previous) == 0 {
		return nil
	}
	snapshot, err := snapshotFile(path)
	if err != nil {
		return err
	}
	base := snapshot.data
	if snapshot.absent {
		base = []byte{}
	}
	current, err := settingsValues(path, flatJSONFormat, base)
	if err != nil {
		return err
	}
	comparison := userSettingsComparison{current: current, equal: sameAntigravityHomeHook}
	merge, err := mergeUserSettingsKeeping(path, flatJSONFormat, base, want, previous, nil, comparison)
	if err != nil {
		return err
	}
	for name, definition := range merge.owned {
		p.next.Hooks[target][name] = []any{definition}
	}
	if slices.Contains(p.old.Files, path) {
		p.next.Files = append(p.next.Files, path)
	}
	return p.placeEditFromSnapshot(path, merge, 0o600, snapshot)
}

func sameAntigravityHomeHook(a, b any) bool {
	canonical := func(raw any) any {
		definition, ok := jsonvalue.JSONRoundTrip(raw).(map[string]any)
		if !ok {
			return raw
		}
		_, group, handlers := antigravityHomeHookParts(definition)
		if len(handlers) == 0 {
			return raw
		}
		if definition["enabled"] == true {
			delete(definition, "enabled")
		}
		if group["matcher"] == "" {
			delete(group, "matcher")
		}
		for _, rawHandler := range handlers {
			handler, _ := rawHandler.(map[string]any)
			if handler["type"] == "command" {
				delete(handler, "type")
			}
			if handler["timeout"] == float64(30) {
				delete(handler, "timeout")
			}
		}
		return definition
	}
	return jsonvalue.SameSetting(canonical(a), canonical(b))
}

func antigravityHomeHookParts(definition map[string]any) (string, map[string]any, []any) {
	var event string
	for name := range definition {
		if name == "enabled" {
			continue
		}
		if _, known := hookEventsByTarget["antigravity"][name]; !known || event != "" {
			return "", nil, nil
		}
		event = name
	}
	payload, _ := definition[event].([]any)
	if event == "PreToolUse" || event == "PostToolUse" {
		if len(payload) != 1 {
			return "", nil, nil
		}
		group, _ := payload[0].(map[string]any)
		handlers, _ := group["hooks"].([]any)
		return event, group, handlers
	}
	return event, nil, payload
}
