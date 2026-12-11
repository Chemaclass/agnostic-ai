package windsurf

import (
	"io"
	"slices"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/adapters/internal/emit"
)

func TestHandoffGrantFormat_ParsesAllowedJSONCWriteRules(t *testing.T) {
	t.Parallel()
	const owned = "/owned/.agnostic-ai/local/handoffs"
	const existing = "/current/.agnostic-ai/local/handoffs"
	contents := []byte(`{
  // Devin stores write grants alongside other permission rules.
  "permissions": {
    "allow": [
      "Write(/z/.agnostic-ai/local/handoffs/**)",
      "Write(/owned/.agnostic-ai/local/handoffs/**)",
      "Write(/current/.agnostic-ai/local/handoffs/**)",
      "Write(/a/.agnostic-ai/local/handoffs/**)",
      "Write(/notes/**)",
      "Read(/read/.agnostic-ai/local/handoffs/**)",
    ],
    "deny": ["Write(/denied/.agnostic-ai/local/handoffs/**)"],
  },
}`)
	path := defaultConfigFile
	sess := emit.NewSession(emit.NewNotes(io.Discard))
	sess.SetPriorLedger(emit.PriorLedgerFuncs{Keys: func(file string) []emit.MergedKey {
		if file != path {
			return nil
		}
		return []emit.MergedKey{{Path: []string{"permissions", "allow"}, Items: []string{emit.ContentSum("Write(" + owned + "/**)")}}}
	}})

	if !handoffGrantFormat.HasEntry(contents, existing) {
		t.Errorf("missing write grant for %s", existing)
	}
	if handoffGrantFormat.HasEntry(contents, "/denied/.agnostic-ai/local/handoffs") {
		t.Error("counted a deny rule as a write grant")
	}
	want := []string{"/z/.agnostic-ai/local/handoffs", "/a/.agnostic-ai/local/handoffs"}
	if got := handoffGrantFormat.UserGrants(sess, path, contents, existing); !slices.Equal(got, want) {
		t.Errorf("user grants = %v, want %v", got, want)
	}
	if !handoffGrantFormat.OwnsConfig(sess, path, contents) {
		t.Error("the unchanged write grant should count as a claim on the config")
	}
	if handoffGrantFormat.OwnsConfig(emit.NewSession(emit.NewNotes(io.Discard)), path, contents) {
		t.Error("the user write grants should leave the config unclaimed")
	}
}
