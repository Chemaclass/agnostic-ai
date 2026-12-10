package opencode

import (
	"io"
	"slices"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/adapters/internal/emit"
)

func TestHandoffGrantFormat_KeepsUserAndEditedGrants(t *testing.T) {
	const path = "opencode.json"
	data := []byte(`{
		// External directory actions may include user values sync did not write.
		"permission": {"external_directory": {
			"/z/.agnostic-ai/local/handoffs/**": "allow",
			"/unchanged/.agnostic-ai/local/handoffs/**": "allow",
			"/a/.agnostic-ai/local/handoffs/**": "deny",
			"/unknown/.agnostic-ai/local/handoffs/**": {"action": "ask"},
			"/excluded/.agnostic-ai/local/handoffs/**": "allow",
			"/unrelated/**": "allow",
		}},
	}`)
	sess := emit.NewSession(emit.NewNotes(io.Discard))
	sess.SetPriorLedger(emit.PriorLedgerFuncs{Keys: func(string) []emit.MergedKey {
		return []emit.MergedKey{
			{Path: []string{"permission", "external_directory", "/unchanged/.agnostic-ai/local/handoffs/**"}},
			{Path: []string{"permission", "external_directory", "/a/.agnostic-ai/local/handoffs/**"}},
		}
	}})
	want := []string{"/a/.agnostic-ai/local/handoffs", "/unknown/.agnostic-ai/local/handoffs", "/z/.agnostic-ai/local/handoffs"}
	if got := handoffGrantFormat.UserGrants(sess, path, data, "/excluded/.agnostic-ai/local/handoffs"); !slices.Equal(got, want) {
		t.Errorf("user grants = %q, want %q", got, want)
	}
	if !handoffGrantFormat.HasEntry(data, "/a/.agnostic-ai/local/handoffs") {
		t.Error("an existing deny still matches the on-disk grant pattern")
	}
	if !handoffGrantFormat.OwnsConfig(sess, path, data) {
		t.Error("the prior pattern claim permits updates to the shared config")
	}
}
