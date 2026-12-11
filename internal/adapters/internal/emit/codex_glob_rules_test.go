package emit

import (
	"bytes"
	"fmt"
	"io"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/spec"
	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

func TestCodexGlobRules_FallbackNamesAlwaysLoadedRule(t *testing.T) {
	testutil.Chdir(t, t.TempDir())
	for _, selector := range []string{"Dockerfile", "src/api/**/*.ts", "Dockerfile,scripts/*.sh,.kamal/**", "**"} {
		t.Run(selector, func(t *testing.T) {
			legacy := DefaultNotes()
			legacy.ResetCoverageNotes()
			t.Cleanup(legacy.ResetCoverageNotes)
			var buf bytes.Buffer
			notes := NewNotes(&buf)
			b := spec.NewBundle([]spec.Entry{{Kind: spec.KindRule, Name: "deployment", Path: "rules/deployment.md", Body: "Deploy safely.", Meta: map[string]any{"globs": selector}}})
			cfg := &config.Config{Targets: []string{"codex"}, OnUnsupported: "warn"}
			out, files, err := PrepareScopedDocumentsInto(notes, b, cfg, "codex", nil, nil)
			if err != nil {
				t.Fatal(err)
			}
			if len(files) != 0 || len(out.Rules) != 1 {
				t.Errorf("fallback must keep the entire rule inline: %+v, %+v", out, files)
			}
			// Sync notes the fallback from the bytes a run writes, so
			// preparation keeps no note of its own.
			if n := notes.PendingCoverageNotesCount(); n != 0 {
				t.Errorf("preparation recorded %d notes, want none", n)
			}
			NoteCodexGlobFallbacks(notes, b, cfg, RenderRulesAppendix(out))
			if n := legacy.PendingCoverageNotesCount(); n != 0 {
				t.Errorf("fallback recorded %d global notes, want none", n)
			}
			notes.FlushCoverageNotes()
			if !strings.Contains(buf.String(), "deployment") || !strings.Contains(buf.String(), "always loaded from AGENTS.md") {
				t.Errorf("note lacks rule and destination: %s", buf.String())
			}
			cfg.OnUnsupported = "error"
			_, _, err = PrepareScopedDocumentsInto(notes, b, cfg, "codex", nil, nil)
			if err == nil || !strings.Contains(err.Error(), "deployment") || !strings.Contains(err.Error(), "always loaded") {
				t.Errorf("expected named always-loaded error, got %v", err)
			}
		})
	}
}

func TestCodexGlobRules_RootDeliveryRemainsIntentional(t *testing.T) {
	testutil.Chdir(t, t.TempDir())
	no := false
	for _, tc := range []struct {
		name string
		cfg  config.Config
		meta map[string]any
		note bool
	}{
		{"always apply", config.Config{Targets: []string{"codex"}}, map[string]any{"globs": "src/**", "alwaysApply": true}, false},
		{"opt out", config.Config{Targets: []string{"codex"}, Outputs: map[string]config.Output{"codex": {NestedGlobRules: &no}}}, map[string]any{"globs": "src/**"}, false},
		{"legacy rules file", config.Config{Targets: []string{"codex"}, Outputs: map[string]config.Output{"codex": {RulesFile: "legacy.md"}}}, map[string]any{"globs": "src/**"}, true},
		{"custom root file", config.Config{Targets: []string{"codex"}, Outputs: map[string]config.Output{"codex": {File: "custom.md"}}}, map[string]any{"globs": "src/**"}, true},
		{"custom cursor rules directory", config.Config{Targets: []string{"codex", "cursor"}, Outputs: map[string]config.Output{"cursor": {RulesDir: ".cursor/custom-rules"}}}, map[string]any{"globs": "src/**"}, true},
		{"shared always-on reader", config.Config{Targets: []string{"codex", "crush"}}, map[string]any{"globs": "src/**"}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			notes := NewNotes(io.Discard)
			b := spec.NewBundle([]spec.Entry{{Kind: spec.KindRule, Name: "rule", Body: "Keep convention.", Meta: tc.meta}})
			out, files, err := PrepareScopedDocumentsInto(notes, b, &tc.cfg, "codex", nil, nil)
			if err != nil {
				t.Fatal(err)
			}
			if len(out.Rules) != 1 || len(files) != 0 || len(EntryPointRules(b, "codex", &tc.cfg).Rules) != 1 {
				t.Errorf("root delivery changed: %+v, %+v", out, files)
			}
			if n := notes.PendingCoverageNotesCount(); n != 0 {
				t.Errorf("preparation recorded %d notes, want none", n)
			}
			NoteCodexGlobFallbacks(notes, b, &tc.cfg, RenderRulesAppendix(out))
			if got := notes.PendingCoverageNotesCount() > 0; got != tc.note {
				t.Errorf("note = %t, want %t", got, tc.note)
			}
		})
	}
}

// BenchmarkNoteCodexGlobFallbacks checks a large instructions file holding
// every rule of a large bundle, few of which can fall back.
func BenchmarkNoteCodexGlobFallbacks(b *testing.B) {
	b.Chdir(b.TempDir())
	body := strings.Repeat("Keep the convention in mind. ", 36)
	entries := make([]spec.Entry, 0, 1000)
	for i := range 1000 {
		meta := map[string]any{}
		if i%100 == 0 {
			meta["globs"] = "**/*.ts"
		}
		entries = append(entries, spec.Entry{Kind: spec.KindRule, Name: fmt.Sprintf("rule-%d", i), Path: fmt.Sprintf(".agnostic-ai/rules/rule-%d.md", i), Body: body, Meta: meta})
	}
	bundle := spec.NewBundle(entries)
	cfg := &config.Config{Targets: []string{"amp", "codex"}, OnUnsupported: "warn"}
	content := RenderRulesAppendix(bundle)
	notes := NewNotes(io.Discard)
	b.ReportAllocs()
	for b.Loop() {
		NoteCodexGlobFallbacks(notes, bundle, cfg, content)
		notes.ResetCoverageNotes()
	}
}

// The section index finds a rule exactly where a search for its heading,
// blank line and source comment would.
func TestInlinedSections_MatchTheSectionSearch(t *testing.T) {
	search := func(content string, r spec.Entry) bool {
		section := "\n### " + r.Name + "\n\n"
		if path := EntrySourcePath(r); path != "" {
			section += "<!-- source: " + path
		}
		return strings.Contains("\n"+content, section)
	}
	rules := []spec.Entry{
		{Name: "a", Path: "rules/a.md"},
		{Name: "a", Path: "rules/other.md"},
		{Name: "b"},
		{Name: "c", Path: "rules/c.md"},
		{Name: "a b", Path: "rules/a b.md"},
	}
	for _, content := range []string{
		"",
		"### a\n\n<!-- source: rules/a.md -->\nA.\n",
		"intro\n### a\n\n<!-- source: rules/a.md headings: +1 -->\n",
		"### a\n<!-- source: rules/a.md -->\n",
		"### a\n\n",
		"### a\n",
		"### b\n\ntext\n### c\n\n<!-- source: rules/c.md",
		"x### a\n\n<!-- source: rules/a.md -->\n",
		"### a b\n\n<!-- source: rules/a b.md -->\n### a\n\n<!-- source: rules/other.md -->\n",
	} {
		sections := indexInlinedSections(content)
		for _, r := range rules {
			if got, want := sections.has(r), search(content, r); got != want {
				t.Errorf("%q has %s (%s) = %t, want %t", content, r.Name, r.Path, got, want)
			}
		}
	}
}

// Claude's rules-file writes a rule as a "## " section; only its source
// comment tells it from any other second-level heading.
func TestInlinedSections_FindClaudeRuleSections(t *testing.T) {
	r := spec.Entry{Name: "a", Path: "rules/a.md"}
	for content, want := range map[string]bool{
		"## a\n\n<!-- source: rules/a.md -->\nA.\n": true,
		"## a\n\n<!-- source: rules/b.md -->\n":     false,
		"## a\n\nA.\n":                              false,
		"## a\n<!-- source: rules/a.md -->\n":       false,
	} {
		if got := indexInlinedSections(content).has(r); got != want {
			t.Errorf("%q has a = %t, want %t", content, got, want)
		}
	}
	if indexInlinedSections("## a\n\nA.\n").has(spec.Entry{Name: "a"}) {
		t.Error("a sourceless rule matched a bare second-level heading")
	}
}
