package emit

import "encoding/json"

// UserHookGroups decodes rendered hook groups, keyed by event, into the
// generic form a user-level hooks file merge compares.
func UserHookGroups(rendered any) (map[string][]any, error) {
	body, err := json.Marshal(rendered)
	if err != nil {
		return nil, err
	}
	var groups map[string][]any
	if err := json.Unmarshal(body, &groups); err != nil {
		return nil, err
	}
	return groups, nil
}
