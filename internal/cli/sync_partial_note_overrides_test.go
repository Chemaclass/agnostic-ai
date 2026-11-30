package cli

import (
	"bytes"
	"maps"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/adapters"
)

const (
	overrideCodexGlobNote = `rule "no-console-log" is always loaded from`
	overrideVSCodeNote    = "keeps chat.useAgentsMdFile on"
	overrideTSRule        = "---\ndescription: No console log\nglobs: [\"**/*.ts\"]\n---\nNo console.log.\n"
)

// overrideNoteCase is one output override arrangement for a partial run
// and how often it prints note: once when the run writes a file the note
// is about, never otherwise.
type overrideNoteCase struct {
	name    string
	outputs string
	files   map[string]string
	want    int
}

// The codex glob note is about the file codex loads its unscoped rules
// from, its rules-file when set and otherwise its instructions file. An
// amp-only run notes it once exactly when it writes that file with the
// rule inlined.
var codexGlobNoteOverrideCases = []overrideNoteCase{
	{name: "no overrides", want: 1},
	{name: "amp file", outputs: "  amp:\n    file: AMP.md\n", want: 0},
	{name: "codex file", outputs: "  codex:\n    file: CODEX.md\n", want: 0},
	{name: "amp and codex file", outputs: "  amp:\n    file: SHARED.md\n  codex:\n    file: SHARED.md\n", want: 1},
	{name: "amp rules-file", outputs: "  amp:\n    rules-file: AGENTS.md\n", want: 1},
	{name: "codex rules-file", outputs: "  codex:\n    rules-file: AGENTS.md\n", want: 1},
	{name: "codex rules-file elsewhere", outputs: "  codex:\n    rules-file: CODEX.md\n", want: 0},
	{name: "amp and codex rules-file", outputs: "  amp:\n    rules-file: AGENTS.md\n  codex:\n    rules-file: AGENTS.md\n", want: 1},
}

// The VS Code note is about the two files VS Code chat loads, Copilot's
// instructions file and the root AGENTS.md. In a synced checkout, where
// both exist, a claude-only run notes it once exactly when it writes
// either one.
var vscodeNoteOverrideCases = []overrideNoteCase{
	{name: "no overrides", want: 0},
	{name: "claude file is copilot's", outputs: "  claude:\n    file: .github/copilot-instructions.md\n", want: 1},
	{name: "claude file is AGENTS.md", outputs: "  claude:\n    file: AGENTS.md\n", want: 1},
	{name: "claude file elsewhere", outputs: "  claude:\n    file: CLAUDE_MAIN.md\n", want: 0},
	{name: "codex file", outputs: "  codex:\n    file: CODEX.md\n", want: 0},
	{name: "claude rules-file is AGENTS.md", outputs: "  claude:\n    rules-file: AGENTS.md\n", want: 1},
	{
		name:    "claude rules-file is copilot's",
		outputs: "  claude:\n    rules-file: .github/copilot-instructions.md\n",
		files:   map[string]string{".github/copilot-instructions.md": "# Copilot instructions\n"},
		want:    1,
	},
	{name: "claude file is AGENTS.md, codex file elsewhere", outputs: "  claude:\n    file: AGENTS.md\n  codex:\n    file: CODEX.md\n", want: 1},
}

func TestSync_PartialRunNotesFollowOutputOverrides(t *testing.T) {
	notes := []struct {
		name, targets, run, note string
		presync                  bool
		files                    map[string]string
		cases                    []overrideNoteCase
	}{
		{
			name: "codex glob", targets: "[amp, codex]", run: "amp", note: overrideCodexGlobNote,
			files: map[string]string{".agnostic-ai/rules/no-console-log.md": overrideTSRule},
			cases: codexGlobNoteOverrideCases,
		},
		{
			name: "vscode", targets: "[claude, codex, copilot]", run: "claude", note: overrideVSCodeNote, presync: true,
			files: map[string]string{".vscode/settings.json": "{\"chat.useAgentsMdFile\": true}\n"},
			cases: vscodeNoteOverrideCases,
		},
	}
	for _, n := range notes {
		for _, c := range n.cases {
			project := func(t *testing.T) *bytes.Buffer {
				t.Helper()
				config := "version: 1\ntargets: " + n.targets + "\n"
				if c.outputs != "" {
					config += "outputs:\n" + c.outputs
				}
				files := maps.Clone(n.files)
				maps.Copy(files, c.files)
				log := partialIsolationProject(t, partialIsolationCase{config: config, files: files})
				if n.presync {
					if out, err := runCLI(t, "sync", "--backup"); err != nil {
						t.Fatalf("sync: %v\n%s", err, out)
					}
					log.Reset()
					adapters.ResetCoverageNotes()
				}
				return log
			}
			t.Run(n.name+"/"+c.name+"/text", func(t *testing.T) {
				log := project(t)
				args := []string{"sync", "-t", n.run}
				if n.presync {
					// Text folds a note the last sync printed into a count.
					args = append(args, "-vv")
				}
				out, err := runCLI(t, args...)
				if err != nil {
					t.Fatalf("sync -t %s: %v\n%s", n.run, err, out)
				}
				if got := strings.Count(out+log.String(), n.note); got != c.want {
					t.Errorf("sync -t %s printed the %s note %d times, want %d:\n%s", n.run, n.name, got, c.want, out+log.String())
				}
			})
			t.Run(n.name+"/"+c.name+"/json", func(t *testing.T) {
				project(t)
				if got := syncJSONMessagesWith(t, n.note, "sync", "-t", n.run, "--json"); len(got) != c.want {
					t.Errorf("sync -t %s --json carried %d %s notes, want %d: %q", n.run, len(got), n.name, c.want, got)
				}
			})
		}
	}
}
