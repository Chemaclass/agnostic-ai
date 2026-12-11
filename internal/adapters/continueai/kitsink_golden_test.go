package continueai

import (
	"io"
	"os"
	"path/filepath"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/adapters/internal/emit"
	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

// TestKitSink_GoldenSnapshot pins the byte-exact emit footprint for
// a continue sync over the canonical kit-sink bundle (3 rules + 3
// agents + 3 skills + 3 MCPs) with assistants-dir opted in.
//
//	UPDATE_GOLDEN=1 go test ./internal/adapters/continueai/ -run TestKitSink_GoldenSnapshot
func TestKitSink_GoldenSnapshot(t *testing.T) {
	origCwd, err := os.Getwd()
	if err != nil {
		t.Fatalf("getwd: %v", err)
	}
	expectedDir := filepath.Join(origCwd, "testdata", "kitsink")

	dir := testutil.TempCwd(t)
	cfg := &config.Config{
		Outputs: map[string]config.Output{
			"continue": {AssistantsDir: ".continue/assistants"},
		},
	}
	notes := emit.NewNotes(io.Discard)
	b := kitSinkBundle()
	b.MCPs = Adapter{}.MCPEnvRefForms().RewriteMCPEnvRefs(target, Adapter{}.MCPLaunchView(), b.MCPs, notes)
	if err := New().Emit(emit.NewSession(notes), b, cfg, false); err != nil {
		t.Fatalf("emit: %v", err)
	}

	testutil.AssertGoldenTree(t, dir, expectedDir)
}
