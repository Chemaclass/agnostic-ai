package adapters

import (
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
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
			sess := NewSession()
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
	registry[a.Name()] = a
	t.Cleanup(func() { delete(registry, a.Name()) })

	if !WritesRulesFile(a.Name()) || IgnoresRulesFile(a.Name()) {
		t.Errorf("registered writer %s did not advertise rules-file support", a.Name())
	}
	if !slices.Contains(RulesFileWriters(), a.Name()) {
		t.Errorf("rules-file writers omitted %s", a.Name())
	}
}

func TestRulesFileSupportSnapshot(t *testing.T) {
	assertAdapterFlagSnapshot(t, "rules_file_support.txt", WritesRulesFile)
}

func assertAdapterFlagSnapshot(t *testing.T, name string, value func(string) bool) {
	t.Helper()
	path := filepath.Join("internal", "emit", name)
	var snapshot strings.Builder
	snapshot.WriteString("# Generated from adapter declarations by " + t.Name() + ".\n")
	for _, target := range Names() {
		snapshot.WriteString(target + "\t" + strconv.FormatBool(value(target)) + "\n")
	}
	want := snapshot.String()
	if os.Getenv("UPDATE_GOLDEN") == "1" {
		if err := os.WriteFile(path, []byte(want), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != want {
		t.Errorf("%s differs from adapter declarations. Run UPDATE_GOLDEN=1 go test ./internal/adapters -run '^%s$' from the repository root", name, t.Name())
	}
}
