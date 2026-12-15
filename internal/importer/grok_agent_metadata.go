package importer

import (
	"errors"
	"fmt"
	"strings"

	"github.com/chemaclass/agnostic-ai/internal/jsonvalue"
	"github.com/chemaclass/agnostic-ai/internal/preview"
	"github.com/chemaclass/agnostic-ai/internal/textedit"
)

func importGrokAgentMetadata(data []byte) ([]byte, error) {
	if !strings.HasPrefix(string(data), "---") {
		return data, nil
	}
	mapping, _, ok := textedit.FrontmatterNode(data)
	if !ok {
		return nil, errors.New("invalid Grok agent frontmatter")
	}
	var meta map[string]any
	if err := mapping.Decode(&meta); err != nil {
		return nil, errors.New("invalid Grok agent frontmatter")
	}
	if err := validateGrokMetadataKeys(meta); err != nil {
		return nil, err
	}
	if raw, present := meta["mcpServers"]; present {
		refs, ok := raw.([]any)
		if !ok {
			return nil, errors.New("invalid Grok agent MCP metadata")
		}
		for _, raw := range refs {
			if _, named := raw.(string); named {
				continue
			}
			entry, ok := raw.(map[string]any)
			if !ok {
				return nil, errors.New("invalid Grok agent MCP metadata")
			}
			if len(entry) == 1 {
				for _, raw := range entry {
					entry, ok = raw.(map[string]any)
				}
			} else {
				_, ok = entry["name"].(string)
			}
			if !ok {
				return nil, errors.New("invalid Grok agent MCP metadata")
			}
			probe, _ := jsonvalue.JSONRoundTrip(entry).(map[string]any)
			if probe == nil {
				return nil, errors.New("invalid Grok agent MCP metadata")
			}
			for _, field := range []string{"env", "headers"} {
				if list, ok := probe[field].([]any); ok {
					values := map[string]any{}
					for _, raw := range list {
						pair, ok := raw.(map[string]any)
						if !ok {
							return nil, errors.New("invalid Grok agent MCP metadata")
						}
						name, ok := pair["name"].(string)
						if !ok {
							return nil, errors.New("invalid Grok agent MCP metadata")
						}
						values[name] = pair["value"]
					}
					probe[field] = values
				}
			}
			if err := validateRetainedCredentials(map[string]any{"inline": probe}); err != nil {
				return nil, err
			}
		}
	}
	if raw, present := meta["hooks"]; present {
		hooks, ok := raw.(map[string]any)
		if !ok {
			return nil, errors.New("invalid Grok agent hook metadata")
		}
		if err := validateRetainedCredentials(map[string]any{"inline": hooks}); err != nil {
			return nil, err
		}
		if err := ValidateGrokHookCredentials(grokHookEntries(hooks)); err != nil {
			return nil, err
		}
	}
	return data, nil
}

func validateGrokMetadataKeys(value any) error {
	if field := nonStringKeyPath(value, "", "metadata"); field != "" {
		return fmt.Errorf("%s has non-string YAML keys; quote the keys before importing", field)
	}
	return nil
}

func validateRetainedCredentials(entries map[string]any) error {
	unsafe := false
	jsonvalue.WalkStrings("", "", entries, func(_, key, value string) {
		if credentialSettingValue(key, value) {
			unsafe = true
		}
	})
	for _, raw := range entries {
		entry, _ := raw.(map[string]any)
		args := jsonvalue.StringSlice(entry["args"])
		for i, arg := range args {
			flag, value, hasValue := preview.CredentialFlag(arg)
			if flag == "" {
				continue
			}
			if !hasValue && i+1 < len(args) {
				value = args[i+1]
			}
			if credentialSettingValue(flag, value) {
				unsafe = true
			}
		}
	}
	if unsafe {
		return errors.New("native metadata contains a credential; remove literal credentials before importing")
	}
	return WithoutMCPCredentials("grok", withoutReferenceSettings(entries), func(_, _, _ string) error {
		return errors.New("native metadata contains a credential; remove literal credentials before importing")
	})
}

// withoutReferenceSettings returns a copy of entries with each `env` and
// `headers` value the shared setting rule reads as only references
// emptied, so the MCP filter, which reads `$NAME` as literal, checks the
// rest by the same rule.
func withoutReferenceSettings(entries map[string]any) map[string]any {
	probe, _ := jsonvalue.JSONRoundTrip(entries).(map[string]any)
	for _, raw := range probe {
		entry, _ := raw.(map[string]any)
		for _, field := range []string{"env", "headers"} {
			values, _ := entry[field].(map[string]any)
			for key, value := range values {
				if text, ok := value.(string); ok && !literalSettingValue(key, text) {
					values[key] = ""
				}
			}
		}
	}
	return probe
}

func ValidateGrokHookCredentials(entries map[string]any) error {
	if err := validateRetainedCredentials(entries); err != nil {
		return fmt.Errorf("%w; hook env values are literal, inherit credentials from the process and reference them in command or url", err)
	}
	return nil
}
