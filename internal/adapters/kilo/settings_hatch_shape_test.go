package kilo

import (
	"encoding/json"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/adapters/internal/adaptertest"
	"github.com/chemaclass/agnostic-ai/internal/adapters/internal/emit"
	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/spec"
	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

// `x-kilo.permission` is excluded from the general merge because
// settingsPermission reads it itself, and it read a value of the wrong
// shape as absent. The author's policy did nothing, no note fired, and
// the translated rules shipped in its place (#976).
func TestEmit_SettingsCustomPermissionWrongShapeNotes(t *testing.T) {
	dir := testutil.TempCwd(t)
	buf := &strings.Builder{}
	notes := emit.NewNotes(buf)

	entries := []spec.Entry{{Kind: spec.KindSettings, Name: "base", Meta: map[string]any{
		"permissions": map[string]any{"deny": []any{"Bash(rm:*)"}},
		// Kilo's own key takes a map of tool name to rule.
		"x-kilo": map[string]any{"permission": []any{"bash"}},
	}}}
	if err := New().Emit(emit.NewSession(notes), spec.NewBundle(entries), &config.Config{}, false); err != nil {
		t.Fatal(err)
	}
	notes.FlushCoverageNotes()
	note := buf.String()
	if got := strings.Count(note, "`x-kilo.permission` on 1 settings"); got != 1 {
		t.Errorf("note printed %d times, want once:\n%s", got, note)
	}
	for _, want := range []string{"x-kilo.permission", "kilo", "an object"} {
		if !strings.Contains(note, want) {
			t.Errorf("expected the note to mention %q, got: %s", want, note)
		}
	}
	var got map[string]any
	if err := json.Unmarshal([]byte(adaptertest.ReadFile(t, filepath.Join(dir, "kilo.jsonc"))), &got); err != nil {
		t.Fatal(err)
	}
	permission, _ := got["permission"].(map[string]any)
	bash, _ := permission["bash"].(map[string]any)
	if bash["rm *"] != "deny" {
		t.Errorf("permission = %#v, want the translated deny rule", got["permission"])
	}
}

func TestTranslatePermissionContext_WrongShapedHatchLeavesTheSharedCollectorAlone(t *testing.T) {
	entry := spec.Entry{Kind: spec.KindSettings, Name: "base", Meta: map[string]any{
		"x-kilo": map[string]any{"permission": []any{"bash"}},
	}}
	got := (Adapter{}).TranslatePermissionContext("deny", "Bash(rm:*)", entry, []spec.Entry{entry}, &config.Config{})
	if want := []string{"bash(rm *)"}; !got.Supported || got.Override != "" || !slices.Equal(got.Native, want) {
		t.Errorf("permission translation = %+v, want %v with no override", got, want)
	}
	if count := emit.DiscardNotes.PendingCoverageNotesCount(); count != 0 {
		t.Errorf("the permission probe recorded %d coverage notes in the discard collector", count)
	}
}
