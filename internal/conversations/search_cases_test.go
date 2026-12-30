package conversations

import (
	"encoding/json"
	"os"
	"testing"
)

// companion/tests/model.test.js runs the same cases: the Companion narrows its loaded rows before the server answers.
func TestSearchCasesSharedWithTheCompanion(t *testing.T) {
	data, err := os.ReadFile("testdata/search_cases.json")
	if err != nil {
		t.Fatal(err)
	}
	var shared struct {
		Rows  map[string]Conversation
		Cases []struct {
			Row, Query string
			Matches    bool
		}
		WorkSearches []string
	}
	if err := json.Unmarshal(data, &shared); err != nil {
		t.Fatal(err)
	}
	if len(shared.Cases) == 0 || len(shared.WorkSearches) == 0 {
		t.Fatal("the shared cases are empty")
	}
	for _, c := range shared.Cases {
		row, ok := shared.Rows[c.Row]
		if !ok {
			t.Fatalf("no row named %q", c.Row)
		}
		if got := len(matching([]Conversation{row}, queryWords(c.Query))) == 1; got != c.Matches {
			t.Errorf("row %q, query %q: matches = %v, want %v", c.Row, c.Query, got, c.Matches)
		}
	}
	for _, query := range shared.WorkSearches {
		if _, ok := parseWorkSearch(query); !ok {
			t.Errorf("%q is not read as a pull request or branch search", query)
		}
	}
}
