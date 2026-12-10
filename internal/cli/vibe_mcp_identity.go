package cli

import (
	"fmt"
	"maps"

	"github.com/chemaclass/agnostic-ai/internal/adapters"
	"github.com/chemaclass/agnostic-ai/internal/jsonvalue"
	"github.com/chemaclass/agnostic-ai/internal/textedit"
)

func validateVibeMCPDocument(path string, data []byte) error {
	doc, err := textedit.DecodeTOMLDocument(path, data)
	if err != nil {
		return err
	}
	records, err := textedit.NativeTOMLRecords(path, "mcp_servers", doc["mcp_servers"])
	if err != nil {
		return err
	}
	if _, err := adapters.UserMCPArrayIdentities("vibe", records); err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	return nil
}

func reconcileVibeMCPNames(path string, want map[string]map[string]any, current map[string]tomlArrayRecord, previous map[string]any, aliases map[string]string) (map[string]map[string]any, error) {
	desired := make([]map[string]any, 0, len(want))
	for name, r := range want {
		if r["name"] != name {
			return nil, fmt.Errorf("%s: desired MCP key %q disagrees with its native name", path, name)
		}
		desired = append(desired, r)
	}
	desiredIDs, err := adapters.UserMCPArrayIdentities("vibe", desired)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	present := make([]map[string]any, 0, len(current))
	for _, r := range current {
		present = append(present, r.value)
	}
	currentIDs, err := adapters.UserMCPArrayIdentities("vibe", present)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	prior := make([]map[string]any, 0, len(previous))
	for name, raw := range previous {
		record, ok := raw.(map[string]any)
		if !ok || record["name"] != name {
			return nil, fmt.Errorf("%s: owned MCP key %q disagrees with its native name", path, name)
		}
		prior = append(prior, record)
	}
	previousIDs, err := adapters.UserMCPArrayIdentities("vibe", prior)
	if err != nil {
		return nil, fmt.Errorf("%s: ownership state: %w", path, err)
	}
	for id, name := range previousIDs {
		if actual, ok := currentIDs[id]; ok && actual != name {
			return nil, fmt.Errorf("%s: owned MCP %q was renamed to native alias %q", path, name, actual)
		}
	}
	reconciled := make(map[string]map[string]any, len(want))
	for id, name := range desiredIDs {
		desired := want[name]
		if priorName, ok := previousIDs[id]; ok {
			prior, _ := previous[priorName].(map[string]any)
			if _, explicit := desired["sampling_enabled"]; !explicit && prior["sampling_enabled"] == true {
				return nil, fmt.Errorf("%s: owned MCP %q has sampling_enabled = true; set x-vibe.sampling_enabled to true to keep it or false to disable it", path, priorName)
			}
		}
		actual, exists := currentIDs[id]
		if !exists || actual == name {
			reconciled[name] = desired
			continue
		}
		if aliases != nil {
			aliases[name] = actual
		}
		have := current[actual].value
		if jsonvalue.SameSetting(adapters.CanonicalUserArrayRecord("vibe", "mcp_servers", have), adapters.CanonicalUserArrayRecord("vibe", "mcp_servers", desired)) {
			reconciled[actual] = have
		} else if old, ok := previous[actual]; ok && jsonvalue.SameSetting(have, old) {
			update := maps.Clone(desired)
			update["name"] = actual
			reconciled[actual] = update
		} else {
			return nil, fmt.Errorf("%s: MCP %q conflicts with native alias %q (identity %q)", path, name, actual, id)
		}
	}
	return reconciled, nil
}
