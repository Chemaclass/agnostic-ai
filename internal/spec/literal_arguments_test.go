package spec

import (
	"reflect"
	"testing"
)

// A program reads its arguments as text, so a port or a flag written
// without quotes stays what the author typed. Adapters keep only
// strings from `args`, and used to drop the rest.
func TestParseYAMLBytes_KeepsUnquotedArgumentsAsText(t *testing.T) {
	t.Parallel()
	entry, err := ParseYAMLBytes(KindMCP, []byte(`name: db
command: npx
args: [-y, server, --port, 8080, --verbose, true, --ratio, 1.10, --mode, 0755, ~]
env:
  PORT: 8080
  RATIO: 1.10
  DEBUG: true
  QUOTED: "9"
  NAME: x
timeout: 30
x-claude:
  args: [--retries, 3]
`))
	if err != nil {
		t.Fatal(err)
	}
	wantArgs := []any{"-y", "server", "--port", "8080", "--verbose", "true", "--ratio", "1.10", "--mode", "0755", nil}
	if got := entry.Meta["args"]; !reflect.DeepEqual(got, wantArgs) {
		t.Errorf("args = %#v, want %#v", got, wantArgs)
	}
	if got := entry.Meta["timeout"]; got != 30 {
		t.Errorf("timeout = %#v, want the number 30", got)
	}
	// An env value is text to the program too, and a number is no
	// secret, so it counts as a plain setting.
	if got := entry.Meta["env"]; !reflect.DeepEqual(got, map[string]any{"PORT": "8080", "RATIO": "1.10", "DEBUG": "true", "QUOTED": "9", "NAME": "x"}) {
		t.Errorf("env = %#v, want each value as written", got)
	}
	for key, want := range map[string]bool{"PORT": true, "RATIO": true, "DEBUG": true, "QUOTED": false, "NAME": false} {
		if got := entry.MarkedLiteral("env", key); got != want {
			t.Errorf("MarkedLiteral(env, %s) = %v, want %v", key, got, want)
		}
	}
	nested, _ := entry.Meta["x-claude"].(map[string]any)
	if got := nested["args"]; !reflect.DeepEqual(got, []any{"--retries", "3"}) {
		t.Errorf("x-claude.args = %#v", got)
	}
}
