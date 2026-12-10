package cli

import (
	"encoding/json"
	"fmt"
	"strconv"
)

func grokHookEnvironment(path string) (map[string]any, error) {
	return importer{}.grokHookEnvironment(path)
}

func (im importer) grokHookEnvironment(path string) (map[string]any, error) {
	data, err := im.readRegular(path)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	var doc map[string]any
	if err := json.Unmarshal(data, &doc); err != nil {
		return nil, fmt.Errorf("parse %s: %w", path, err)
	}
	hooks, _ := doc["hooks"].(map[string]any)
	return grokHookEntries(hooks), nil
}
func grokHookEntries(hooks map[string]any) map[string]any {
	probe := map[string]any{}
	index := 0
	for _, raw := range hooks {
		groups, _ := raw.([]any)
		for _, rawGroup := range groups {
			group, _ := rawGroup.(map[string]any)
			handlers, _ := group["hooks"].([]any)
			for _, rawHandler := range handlers {
				handler, _ := rawHandler.(map[string]any)
				entry := map[string]any{}
				for _, field := range []string{"command", "url", "env", "headers"} {
					if value, ok := handler[field]; ok {
						entry[field] = value
					}
				}
				probe[strconv.Itoa(index)] = entry
				index++
			}
		}
	}
	return probe
}
