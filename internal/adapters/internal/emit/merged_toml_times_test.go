package emit

import (
	"testing"
	"time"
)

// The TOML encoder writes a local date or time from its UTC reading, so
// east of UTC a merge moved `2024-01-02` to `2024-01-01`, one more day
// each sync. The fake zones stand for the ones the decoder uses on a
// machine one hour ahead.
func TestKeepTOMLWallClock_ALocalTimeEncodesAsWritten(t *testing.T) {
	t.Parallel()
	ahead := func(name string) *time.Location { return time.FixedZone(name, 3600) }
	doc := map[string]any{
		"day":   time.Date(2024, 1, 2, 0, 0, 0, 0, ahead("date-local")),
		"stamp": time.Date(2024, 1, 2, 0, 30, 0, 0, ahead("datetime-local")),
		"table": map[string]any{"at": time.Date(0, 1, 1, 0, 30, 0, 0, ahead("time-local"))},
		"list":  []any{time.Date(2024, 1, 2, 0, 0, 0, 0, ahead("date-local"))},
		"rows":  []map[string]any{{"day": time.Date(2024, 1, 2, 0, 0, 0, 0, ahead("date-local"))}},
		"zoned": time.Date(2024, 1, 2, 0, 30, 0, 0, time.FixedZone("", 5*3600)),
	}
	keepTOMLWallClock(doc)

	utc := func(v any) string { return v.(time.Time).UTC().Format("2006-01-02T15:04:05") }
	for name, got := range map[string]string{
		"day":   utc(doc["day"]),
		"stamp": utc(doc["stamp"]),
		"table": utc(doc["table"].(map[string]any)["at"]),
		"list":  utc(doc["list"].([]any)[0]),
		"rows":  utc(doc["rows"].([]map[string]any)[0]["day"]),
	} {
		want := map[string]string{"day": "2024-01-02T00:00:00", "stamp": "2024-01-02T00:30:00", "table": "0000-01-01T00:30:00", "list": "2024-01-02T00:00:00", "rows": "2024-01-02T00:00:00"}[name]
		if got != want {
			t.Errorf("%s encodes as %s, want %s", name, got, want)
		}
	}
	if got := doc["zoned"].(time.Time).Format(time.RFC3339); got != "2024-01-02T00:30:00+05:00" {
		t.Errorf("a time with an offset changed to %s", got)
	}
	if name := doc["day"].(time.Time).Location().String(); name != "date-local" {
		t.Errorf("the local date lost its kind: %s", name)
	}
}
