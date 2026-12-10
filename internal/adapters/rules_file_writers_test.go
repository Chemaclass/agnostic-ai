package adapters

import (
	"io"
	"path/filepath"
	"slices"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/spec"
	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

// Sync stops writing a target's entry point and delivering its rules once
// the target writes outputs.<target>.rules-file, so a target missing from
// the list loses its rule file and one listed without a writer ends up
// with no instructions file at all (#3295).
func TestRulesFileWriters_MatchAdapters(t *testing.T) {
	const rulesFile = "probe-rules.md"
	for _, name := range Names() {
		t.Run(name, func(t *testing.T) {
			testutil.Chdir(t, t.TempDir())
			b := spec.NewBundle([]spec.Entry{{Kind: spec.KindRule, Name: "style", Body: "Use tabs."}})
			cfg := &config.Config{
				Targets: []string{name},
				Outputs: map[string]config.Output{name: {RulesFile: rulesFile}},
			}
			a, _ := Get(name)
			sess := NewSession(NewNotes(io.Discard))
			sess.StartCapture()

			err := EmitWithProvenance(sess, a, b, cfg, false)

			files := sess.StopCapture()
			if err != nil {
				t.Fatalf("emit: %v", err)
			}
			writes := false
			for _, f := range files {
				if filepath.ToSlash(f.Path) == rulesFile {
					writes = true
				}
			}
			if writes != WritesRulesFile(name) || writes == IgnoresRulesFile(name) {
				t.Errorf("adapter writes rules-file: %v, WritesRulesFile: %v, IgnoresRulesFile: %v", writes, WritesRulesFile(name), IgnoresRulesFile(name))
			}
		})
	}
}

func TestRulesFileWriters_ListOnlyBuiltins(t *testing.T) {
	for _, name := range RulesFileWriters() {
		if _, ok := Get(name); !ok {
			t.Errorf("rules-file writers include external target %s", name)
		}
	}
	if IgnoresRulesFile("acme") || WritesRulesFile("acme") {
		t.Error("an external target must keep the key's meaning")
	}
}

type declaringRulesFileAdapter struct{ Adapter }

func (declaringRulesFileAdapter) Name() string          { return "rules-file-test" }
func (declaringRulesFileAdapter) WritesRulesFile() bool { return true }

func TestRulesFileWriters_UseTheRegisteredAdapterDeclaration(t *testing.T) {
	a := declaringRulesFileAdapter{registry["aider"]}
	registerTestDeclarations(t, a)

	if !WritesRulesFile(a.Name()) || IgnoresRulesFile(a.Name()) {
		t.Errorf("registered writer %s did not advertise rules-file support", a.Name())
	}
	if !slices.Contains(RulesFileWriters(), a.Name()) {
		t.Errorf("rules-file writers omitted %s", a.Name())
	}
}
