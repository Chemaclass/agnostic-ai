package cli

import (
	"slices"

	"github.com/chemaclass/agnostic-ai/internal/adapters/antigravity"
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
	return slices.Contains(stringSliceFromAny(h.Meta["targets"]), target)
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
	merge, err := mergeUserSettings(path, flatJSONFormat, base, want, previous)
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
