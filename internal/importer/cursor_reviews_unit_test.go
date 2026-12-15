package importer

import (
	"strings"
	"testing"
)

func TestCursorReviewSpecName_DerivesFromScope(t *testing.T) {
	used := map[string]int{}
	var got []string
	for _, scope := range []string{"", "services/api", "review", "services-api"} {
		got = append(got, cursorReviewSpecName(used, scope))
	}
	want := []string{"review", "services-api", "review-2", "services-api-2"}
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Errorf("names = %v, want %v", got, want)
	}
}
