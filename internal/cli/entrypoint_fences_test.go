package cli

import (
	"bytes"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/adapters"
	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/spec"
	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

func TestRenderProjections_KeepOutputAndOwnTheirNotes(t *testing.T) {
	testutil.TempCwd(t)
	legacy := adapters.DefaultNotes()
	before := legacy.PendingCoverageNotesCount() + legacy.PendingCapabilityWarningsCount()
	var warnings bytes.Buffer
	notes := adapters.NewNotes(&warnings)
	copilot, err := adapters.Resolve("copilot")
	if err != nil {
		t.Fatal(err)
	}
	hook := spec.NewBundle([]spec.Entry{{
		Kind: spec.KindHook, Name: "guard", Path: "hooks/guard.yaml",
		Meta: map[string]any{"event": "preToolUse", "matcher": "Bash", "command": "echo ordinary"},
	}})
	cfg := &config.Config{}
	withNotes, err := captureEmit(copilot, hook, cfg, notes)
	if err != nil {
		t.Fatal(err)
	}
	discarded, err := captureEmit(copilot, hook, cfg, adapters.DiscardNotes)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(discarded, withNotes) {
		t.Errorf("discard changed captured hook output: got %+v, want %+v", discarded, withNotes)
	}
	if len(withNotes) != 1 || withNotes[0].Path != ".github/hooks/agnostic-ai.json" || !strings.Contains(withNotes[0].Content, "echo ordinary") {
		t.Errorf("unexpected captured hook output: %+v", withNotes)
	}
	body := "# Team rules\n\n" + adapters.LocalStartMarker + "\n\nRun the unit tests.\n"
	targets := []string{"codex"}
	withNotesEntry, err := renderEntryPointFiles(cfg, spec.Bundle{}, targets, body, notes)
	if err != nil {
		t.Fatal(err)
	}
	discardedEntry, err := renderEntryPointFiles(cfg, spec.Bundle{}, targets, body, adapters.DiscardNotes)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(discardedEntry, withNotesEntry) {
		t.Errorf("discard changed captured entry point: got %+v, want %+v", discardedEntry, withNotesEntry)
	}
	if len(withNotesEntry) != 1 || withNotesEntry[0].Path != "AGENTS.md" || !strings.Contains(withNotesEntry[0].Content, "Run the unit tests.") {
		t.Errorf("unexpected captured entry point: %+v", withNotesEntry)
	}
	notes.FlushCoverageNotes()
	for _, want := range []string{"matcher", "has no end marker"} {
		if !strings.Contains(warnings.String(), want) {
			t.Errorf("control render omitted %q: %s", want, &warnings)
		}
	}
	if after := legacy.PendingCoverageNotesCount() + legacy.PendingCapabilityWarningsCount(); after != before {
		t.Errorf("render projections moved shared warnings from %d to %d", before, after)
	}
	for _, path := range []string{".github/hooks/agnostic-ai.json", "AGENTS.md"} {
		if _, err := os.Stat(path); !os.IsNotExist(err) {
			t.Errorf("render projection wrote %s: %v", path, err)
		}
	}
}

// A fenced AGNOSTIC_AI.md body distributes each block only to the
// entry-point files whose readers are named in that fence. The shared
// line outside any fence lands in every file.
func TestRenderEntryPointFiles_FencesPerPath(t *testing.T) {
	body := "Shared line.\n\n::target claude\nClaude-only line.\n::end\n\n::target gemini\nGemini-only line.\n::end\n\n::target codex\nCodex-only line.\n::end\n"
	cfg := &config.Config{Targets: []string{"claude", "gemini", "codex"}}

	files, err := renderEntryPointFiles(cfg, spec.Bundle{}, cfg.Targets, body, adapters.DiscardNotes)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	byPath := map[string]string{}
	for _, f := range files {
		byPath[f.Path] = f.Content
	}

	claude := byPath["CLAUDE.md"]
	if !strings.Contains(claude, "Claude-only line.") || strings.Contains(claude, "Gemini-only line.") || strings.Contains(claude, "Codex-only line.") {
		t.Errorf("CLAUDE.md fence filtering wrong:\n%s", claude)
	}
	gemini := byPath["GEMINI.md"]
	if !strings.Contains(gemini, "Gemini-only line.") || strings.Contains(gemini, "Claude-only line.") || strings.Contains(gemini, "Codex-only line.") {
		t.Errorf("GEMINI.md fence filtering wrong:\n%s", gemini)
	}
	agents := byPath["AGENTS.md"]
	if !strings.Contains(agents, "Codex-only line.") || strings.Contains(agents, "Claude-only line.") || strings.Contains(agents, "Gemini-only line.") {
		t.Errorf("AGENTS.md fence filtering wrong:\n%s", agents)
	}
	for path, content := range byPath {
		if strings.Contains(content, "::target") || strings.Contains(content, "::end") {
			t.Errorf("%s leaked a marker line:\n%s", path, content)
		}
		if !strings.Contains(content, "Shared line.") {
			t.Errorf("%s missing the unfenced shared line:\n%s", path, content)
		}
	}
}

// A fence dropped from the top of AGNOSTIC_AI.md renders the same file
// as a body that never had it: no blank line under the header (#790).
func TestRenderEntryPointFiles_DroppedLeadingFenceMatchesUnfencedBody(t *testing.T) {
	cfg := &config.Config{Targets: []string{"claude"}}

	fenced, err := renderEntryPointFiles(cfg, spec.Bundle{}, cfg.Targets, "::target gemini\nGemini-only.\n::end\n\nShared.\n", adapters.DiscardNotes)
	if err != nil {
		t.Fatal(err)
	}
	plain, err := renderEntryPointFiles(cfg, spec.Bundle{}, cfg.Targets, "Shared.\n", adapters.DiscardNotes)
	if err != nil {
		t.Fatal(err)
	}

	if len(fenced) != 1 || len(plain) != 1 || fenced[0].Content != plain[0].Content {
		t.Errorf("fenced render differs from unfenced:\ngot:  %+v\nwant: %+v", fenced, plain)
	}
}

// AGENTS.md is shared by several targets (codex and cline here). A
// block naming only one of its readers must still reach the file.
func TestRenderEntryPointFiles_SharedPathTakesAnyConsumerFence(t *testing.T) {
	cfg := &config.Config{Targets: []string{"codex", "cline"}}
	body := "Shared.\n\n::target cline\nCline paragraph.\n::end\n"

	files, err := renderEntryPointFiles(cfg, spec.Bundle{}, cfg.Targets, body, adapters.DiscardNotes)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(files) != 1 || files[0].Path != "AGENTS.md" {
		t.Fatalf("expected a single deduplicated AGENTS.md, got %v", files)
	}
	if !strings.Contains(files[0].Content, "Cline paragraph.") {
		t.Errorf("AGENTS.md dropped a fence naming one of its several readers:\n%s", files[0].Content)
	}
}

// Fence filtering must run before the rules appendix is inlined, so a
// codex-only paragraph still lands ahead of the generated rules block.
func TestRenderEntryPointFiles_FencedBodyPrecedesRulesAppendix(t *testing.T) {
	cfg := &config.Config{Targets: []string{"codex"}}
	body := "::target codex\nCodex-only intro.\n::end\n"
	b := spec.NewBundle([]spec.Entry{
		{Kind: spec.KindRule, Name: "r1", Body: "Always-on rule body."},
	})

	files, err := renderEntryPointFiles(cfg, b, cfg.Targets, body, adapters.DiscardNotes)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(files) != 1 {
		t.Fatalf("expected one file, got %d", len(files))
	}
	content := files[0].Content
	introIdx := strings.Index(content, "Codex-only intro.")
	rulesIdx := strings.Index(content, adapters.RulesStartMarker)
	if introIdx == -1 || rulesIdx == -1 || introIdx > rulesIdx {
		t.Errorf("fenced content must precede the rules appendix:\n%s", content)
	}
}

// The source .agnostic-ai/AGNOSTIC_AI.md keeps its ::target markers:
// only the per-file renders are filtered.
func TestWriteAgnosticEntryPoints_SourceKeepsFences(t *testing.T) {
	dir := testutil.TempCwd(t)
	body := "Shared.\n\n::target claude\nClaude only.\n::end\n"
	writeAgnosticFile(t, body)
	cfg := &config.Config{Targets: []string{"claude"}}

	if err := writeAgnosticEntryPoints(adapters.NewSession(adapters.DiscardNotes), cfg, spec.Bundle{}, cfg.Targets); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	source, err := os.ReadFile(filepath.Join(dir, adapters.AgnosticEntryPointPath))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(source), "::target claude") || !strings.Contains(string(source), "::end") {
		t.Errorf("AGNOSTIC_AI.md source lost its fence markers:\n%s", source)
	}
}

// An AGNOSTIC_AI.md with no fences at all can still end in more than one
// newline (a hand-typed trailing blank line or two). sess.WriteFile
// normalizes every entry-point file to exactly one trailing newline, so
// entryPointFile.Content must match that regardless of fences, or a
// freshly synced tree reports drift against itself.
func TestCollectEntryPointDrift_UnfencedTripleTrailingNewline_NoDrift(t *testing.T) {
	testutil.TempCwd(t)
	writeAgnosticFile(t, "Shared.\n\n\n")
	cfg := &config.Config{Targets: []string{"claude"}}

	if err := writeAgnosticEntryPoints(adapters.NewSession(adapters.DiscardNotes), cfg, spec.Bundle{}, cfg.Targets); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	rep, err := collectEntryPointDrift(cfg, spec.Bundle{}, cfg.Targets)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if rep.hasDrift() {
		t.Errorf("freshly synced unfenced tree reports drift: missing=%v stale=%v",
			paths(rep.Missing), paths(rep.Stale))
	}
}
