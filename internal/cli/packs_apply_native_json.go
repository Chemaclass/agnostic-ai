package cli

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/chemaclass/agnostic-ai/internal/adapters"
)

func parsePackApplyJSON(data []byte) (map[string]any, error) {
	data, _ = adapters.StripJSONC(bytes.TrimPrefix(data, []byte("\xef\xbb\xbf")))
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.UseNumber()
	value, err := readPackApplyJSONValue(decoder)
	if err != nil {
		return nil, err
	}
	if _, err := decoder.Token(); !errors.Is(err, io.EOF) {
		if err == nil {
			err = errors.New("extra value after the JSON object")
		}
		return nil, err
	}
	doc, ok := value.(map[string]any)
	if !ok {
		return nil, errors.New("expected a JSON object")
	}
	return doc, nil
}

func readPackApplyJSONValue(decoder *json.Decoder) (any, error) {
	token, err := decoder.Token()
	if err != nil {
		return nil, err
	}
	switch token {
	case json.Delim('{'):
		object := map[string]any{}
		for decoder.More() {
			keyToken, err := decoder.Token()
			if err != nil {
				return nil, err
			}
			key, ok := keyToken.(string)
			if !ok {
				return nil, errors.New("expected a JSON property name")
			}
			if _, present := object[key]; present {
				return nil, fmt.Errorf("duplicate JSON property %q", key)
			}
			value, err := readPackApplyJSONValue(decoder)
			if err != nil {
				return nil, err
			}
			object[key] = value
		}
		_, err := decoder.Token()
		return object, err
	case json.Delim('['):
		values := []any{}
		for decoder.More() {
			value, err := readPackApplyJSONValue(decoder)
			if err != nil {
				return nil, err
			}
			values = append(values, value)
		}
		_, err := decoder.Token()
		return values, err
	default:
		return token, nil
	}
}

func editPackApplyJSON(data []byte, entry packApplyMCP, remove bool) ([]byte, error) {
	if data == nil {
		data = []byte("{}\n")
	}
	text := string(data)
	open, members, closing, err := packApplyJSONRoot(text)
	if err != nil {
		return nil, fmt.Errorf("parse %s: %w", entry.path, err)
	}
	parent := lastJSONMember(members, entry.container)
	if entry.target == "copilot" && parent < 0 && len(members) != 0 {
		return nil, fmt.Errorf("%s: packs apply requires an %q object; keeping the existing Copilot CLI file", entry.path, entry.container)
	}
	unit := adapters.DetectJSONIndent(data)
	if unit == "" {
		unit = "  "
	}
	var desired []byte
	if !remove {
		doc, parseErr := parsePackApplyJSON(entry.value)
		if parseErr != nil || !json.Valid(entry.value) {
			return nil, fmt.Errorf("%s: invalid JSON for MCP server %q", entry.path, entry.name)
		}
		desired, err = json.Marshal(doc)
		if err != nil {
			return nil, fmt.Errorf("encode %s server %q: %w", entry.path, entry.name, err)
		}
	}
	if parent < 0 {
		text = insertPackApplyJSONMember(text, open, closing, members, entry.container, map[string]json.RawMessage{entry.name: entry.value}, unit)
	} else {
		open = members[parent].valueStart
		members, closing, err = scanJSONObject(text, open)
		if err != nil {
			return nil, fmt.Errorf("parse %s: %w", entry.path, err)
		}
		member := lastJSONMember(members, entry.name)
		switch {
		case remove:
			text = removePackApplyJSONMember(text, open, closing, members, member)
		case member < 0:
			text = insertPackApplyJSONMember(text, open, closing, members, entry.name, entry.value, unit)
		default:
			text, err = setJSONPath(text, open, []string{entry.name}, entry.value, unit)
			if err != nil {
				return nil, fmt.Errorf("edit %s: %w", entry.path, err)
			}
		}
	}
	changed := []byte(text)
	value, found, err := readPackApplyMCP(changed, entry)
	if err != nil {
		return nil, err
	}
	if remove && found || !remove && (!found || !bytes.Equal(value, desired)) {
		return nil, fmt.Errorf("%s: JSON edit did not produce the planned value for MCP server %q", entry.path, entry.name)
	}
	return changed, nil
}

func packApplyJSONRoot(text string) (int, []jsonMember, int, error) {
	open, err := jsonRootOpen(text)
	if err != nil {
		return 0, nil, 0, err
	}
	members, closing, err := scanJSONObject(text, open)
	return open, members, closing, err
}

func insertPackApplyJSONMember(text string, open, closing int, members []jsonMember, key string, value any, unit string) string {
	if len(members) == 0 {
		// Leave the original empty object's interior intact for removal.
		return text[:open+1] + jsonString(key) + ": " + jsonValueText(value, "", "") + text[open+1:]
	}
	return insertJSONMember(text, open, closing, members, key, value, unit)
}

func removePackApplyJSONMember(text string, open, closing int, members []jsonMember, i int) string {
	member := members[i]
	if len(members) != 1 || member.start != open+1 {
		return removeJSONMember(text, open, closing, members, i)
	}
	end := member.end
	if comma := skipJSONSpace(text, end); comma < closing && text[comma] == ',' {
		return text[:member.start] + text[end:comma] + text[comma+1:]
	}
	return text[:member.start] + text[end:]
}

func removeEmptyPackApplyMCPContainer(data []byte, entry packApplyMCP) ([]byte, error) {
	if data == nil || entry.container == packApplyTOMLContainer {
		return data, nil
	}
	servers, err := packApplyMCPServers(data, entry)
	if err != nil || servers == nil || len(servers) != 0 {
		return data, err
	}
	text := string(data)
	open, members, closing, err := packApplyJSONRoot(text)
	if err != nil {
		return nil, fmt.Errorf("parse %s: %w", entry.path, err)
	}
	i := lastJSONMember(members, entry.container)
	member := members[i]
	if strings.TrimSpace(text[member.valueStart+1:member.end-1]) != "" {
		return data, nil
	}
	return []byte(removePackApplyJSONMember(text, open, closing, members, i)), nil
}
