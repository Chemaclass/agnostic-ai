package cli

import (
	"bytes"
	"encoding/json"
	"maps"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/adapters"
	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

// partialIsolationCase is a project where sync renders a target the run
// leaves out, and the note that target's render raises.
type partialIsolationCase struct {
	name     string
	config   string
	files    map[string]string
	excluded string
	note     string
}

var partialIsolationCases = []partialIsolationCase{
	{
		// prefer-spec renders every configured target to pick a winner.
		name:     "prefer-spec collision render",
		config:   "version: 1\ntargets: [claude, codex]\nsync:\n  collision-policy: prefer-spec\n",
		files:    map[string]string{".agnostic-ai/rules/no-console-log.md": "---\ndescription: No console log\nglobs: [\"**/*.ts\"]\n---\nNo console.log.\n"},
		excluded: "codex",
		note:     `rule "no-console-log" is always loaded from`,
	},
	{
		// Scope validation emits every configured target's scoped rules.
		name:     "scope validation emit",
		config:   "version: 1\ntargets: [claude, antigravity]\n",
		files:    map[string]string{".agnostic-ai/rules/api/big.md": "---\ndescription: Big API rule\n---\n" + strings.Repeat("Keep handlers thin. ", 1300) + "\n", "api/.keep": ""},
		excluded: "antigravity",
		note:     "Antigravity truncates",
	},
	{
		// Every emit plans the Codex review sections, root included.
		name:     "review section planning",
		config:   "version: 1\ntargets: [claude, codex, opencode]\n",
		files:    map[string]string{".agnostic-ai/reviews/paths.md": "---\ndescription: Paths\n---\nCheck {{$AGENTS_DIR}} stays tidy.\n"},
		excluded: "codex",
		note:     "verbatim, because the tools that read the file",
	},
	{
		// A scoped section reports its notes with the AGENTS.md that holds it.
		name:     "scoped review section",
		config:   "version: 1\ntargets: [claude, codex, opencode]\n",
		files:    map[string]string{".agnostic-ai/reviews/svc/paths.md": "---\ndescription: Paths\n---\nCheck {{$AGENTS_DIR}} stays tidy.\n", "svc/.keep": ""},
		excluded: "codex",
		note:     "verbatim, because the tools that read the file",
	},
	{
		// prefer-spec keeps every writer in the collision check, so the
		// shared rules file of a target outside the run shows up there.
		name:     "shared rules file of another target",
		config:   "version: 1\ntargets: [claude, codex, opencode]\nsync:\n  collision-policy: prefer-spec\noutputs:\n  codex:\n    rules-file: AGENTS.md\n",
		files:    map[string]string{".agnostic-ai/rules/style.md": "---\ndescription: Style\nalwaysApply: true\n---\nKeep it short.\n"},
		excluded: "codex",
		note:     "outputs.codex.rules-file has no effect",
	},
	{
		// The VS Code note is about Copilot's instructions file.
		name:     "copilot VS Code setting",
		config:   "version: 1\ntargets: [claude, codex, copilot]\n",
		files:    map[string]string{".vscode/settings.json": "{\"chat.useAgentsMdFile\": true}\n"},
		excluded: "copilot",
		note:     "keeps chat.useAgentsMdFile on",
	},
	{
		// amp's rules file is codex's instructions file, which the
		// collision check renders to pick the version a full run writes.
		name:     "replaced rules file outside the run",
		config:   "version: 1\ntargets: [claude, amp, codex, opencode]\noutputs:\n  amp:\n    rules-file: AGENTS.md\n",
		files:    map[string]string{".agnostic-ai/reviews/paths.md": "---\ndescription: Paths\n---\nCheck {{$AGENTS_DIR}} stays tidy.\n"},
		excluded: "codex",
		note:     "verbatim, because the tools that read the file",
	},
}

func partialIsolationProject(t *testing.T, c partialIsolationCase) *bytes.Buffer {
	t.Helper()
	testutil.Chdir(t, t.TempDir())
	isolateGit(t)
	writeFile(t, "agnostic-ai.yaml", c.config)
	for path, content := range c.files {
		writeFile(t, path, content)
	}
	silence(t)
	var log bytes.Buffer
	adapters.ResetCoverageNotes()
	adapters.SetWarner(&log)
	t.Cleanup(func() { adapters.ResetCoverageNotes(); adapters.SetWarner(os.Stderr) })
	return &log
}

func TestSync_PartialRunLeavesOutNotesOfRenderedExcludedTargets(t *testing.T) {
	for _, c := range partialIsolationCases {
		t.Run(c.name, func(t *testing.T) {
			log := partialIsolationProject(t, c)
			out, err := runCLI(t, "sync", "-t", "claude")
			if err != nil {
				t.Fatalf("sync -t claude: %v\n%s", err, out)
			}
			if all := out + log.String(); strings.Contains(all, c.note) {
				t.Errorf("sync -t claude printed a %s note:\n%s", c.excluded, all)
			}
		})
	}
}

func TestSyncJSON_PartialRunLeavesOutNotesOfRenderedExcludedTargets(t *testing.T) {
	for _, c := range partialIsolationCases {
		t.Run(c.name, func(t *testing.T) {
			partialIsolationProject(t, c)
			if got := syncJSONMessagesWith(t, c.note, "sync", "-t", "claude", "--json"); len(got) != 0 {
				t.Errorf("sync -t claude --json carried a %s note: %q", c.excluded, got)
			}
		})
	}
}

func TestSync_RunWithTheTargetKeepsItsNote(t *testing.T) {
	for _, c := range partialIsolationCases {
		t.Run(c.name, func(t *testing.T) {
			log := partialIsolationProject(t, c)
			out, err := runCLI(t, "sync")
			if err != nil {
				t.Fatalf("sync: %v\n%s", err, out)
			}
			if n := strings.Count(out+log.String(), c.note); n != 1 {
				t.Errorf("%s note printed %d times, want once:\n%s%s", c.excluded, n, out, log)
			}
		})
	}
}

func TestSyncJSON_RunWithTheTargetKeepsItsNote(t *testing.T) {
	for _, c := range partialIsolationCases {
		t.Run(c.name, func(t *testing.T) {
			partialIsolationProject(t, c)
			if got := syncJSONMessagesWith(t, c.note, "sync", "--json"); len(got) != 1 {
				t.Errorf("sync --json carried %d %s notes, want one: %q", len(got), c.excluded, got)
			}
		})
	}
}

// The root AGENTS.md takes only the root review section, so rendering it
// for cursor reports nothing about a nested AGENTS.md cursor never writes.
func TestSync_CursorRunNotesNoNestedReviewFile(t *testing.T) {
	log := partialIsolationProject(t, partialIsolationCase{
		config: "version: 1\ntargets: [cursor, codex, opencode]\n",
		files:  map[string]string{".agnostic-ai/reviews/svc/paths.md": "---\ndescription: Paths\n---\nCheck {{$AGENTS_DIR}} stays tidy.\n", "svc/.keep": ""},
	})

	out, err := runCLI(t, "sync", "-t", "cursor")
	if err != nil {
		t.Fatalf("sync -t cursor: %v\n%s", err, out)
	}
	if _, err := os.Stat("svc/AGENTS.md"); err == nil {
		t.Errorf("sync -t cursor wrote svc/AGENTS.md")
	}
	if all := out + log.String(); strings.Contains(all, "svc/AGENTS.md") {
		t.Errorf("sync -t cursor noted svc/AGENTS.md, which it does not write:\n%s", all)
	}
}

// codex and amp write different versions of one shared skill, and
// prefer-spec picks one.
func skillWinnerProject(t *testing.T) *bytes.Buffer {
	t.Helper()
	return partialIsolationProject(t, partialIsolationCase{
		config: "version: 1\ntargets: [codex, amp, gemini]\nsync:\n  collision-policy: prefer-spec\n",
		files:  map[string]string{".agnostic-ai/skills/tidy/SKILL.md": "---\nname: tidy\ndescription: Tidy the code\nx-codex:\n  description: Tidy the code for Codex\n---\nKeep it tidy.\n"},
	})
}

func TestSync_PartialRunNotesNoWinnerOfAFileItDoesNotWrite(t *testing.T) {
	log := skillWinnerProject(t)

	out, err := runCLI(t, "sync", "-t", "gemini")
	if err != nil {
		t.Fatalf("sync -t gemini: %v\n%s", err, out)
	}
	if all := out + log.String(); strings.Contains(all, "prefer-spec: ") {
		t.Errorf("sync -t gemini reported a winner of a file it does not write:\n%s", all)
	}
}

func TestSync_PartialRunNotesTheWinnerOfAFileItWrites(t *testing.T) {
	log := skillWinnerProject(t)

	out, err := runCLI(t, "sync", "-t", "codex")
	if err != nil {
		t.Fatalf("sync -t codex: %v\n%s", err, out)
	}
	if all := out + log.String(); !strings.Contains(all, "prefer-spec: 1 shared file uses") {
		t.Errorf("sync -t codex dropped the winner note:\n%s", all)
	}
}

// syncJSONMessagesWith runs a sync --json command that must succeed and
// returns the decoded warning and note messages that contain needle.
func syncJSONMessagesWith(t *testing.T, needle string, args ...string) []string {
	t.Helper()
	out, errOut, err := runSplit(t, args...)
	if err != nil {
		t.Fatalf("%v: %v\n%s", args, err, errOut)
	}
	return decodedMessagesWith(t, needle, out, args)
}

// jsonMessagesWith is syncJSONMessagesWith for a command that may exit
// non-zero, such as sync --check on a project not yet synced.
func jsonMessagesWith(t *testing.T, needle string, args ...string) []string {
	t.Helper()
	out, _, _ := runSplit(t, args...)
	return decodedMessagesWith(t, needle, out, args)
}

func decodedMessagesWith(t *testing.T, needle, out string, args []string) []string {
	t.Helper()
	var drops syncJSONDrops
	if err := json.Unmarshal([]byte(out), &drops); err != nil {
		t.Fatalf("%v: stdout is not JSON: %v\n%s", args, err, out)
	}
	var got []string
	for _, d := range append(drops.Warnings, drops.Notes...) {
		if strings.Contains(d.Message, needle) {
			got = append(got, d.Message)
		}
	}
	return got
}

// claude's rules file is gemini's instructions file, so the collision
// check renders it to pick the version a full run writes. That render
// also covers claude's own AGENTS.md, which a gemini-only run never
// writes, so no note about AGENTS.md may come from it.
func TestSync_GeminiRunNotesNothingAboutTheRulesFileOwnersInstructions(t *testing.T) {
	c := partialIsolationCase{
		config: "version: 1\ntargets: [claude, gemini, codex, opencode]\noutputs:\n  claude:\n    rules-file: GEMINI.md\n    file: AGENTS.md\n",
		files:  map[string]string{".agnostic-ai/reviews/paths.md": "---\ndescription: Paths\n---\nCheck {{$AGENTS_DIR}} stays tidy.\n"},
	}
	const note = "AGENTS.md: 1 review keeps"
	t.Run("text", func(t *testing.T) {
		log := partialIsolationProject(t, c)
		out, err := runCLI(t, "sync", "-t", "gemini")
		if err != nil {
			t.Fatalf("sync -t gemini: %v\n%s", err, out)
		}
		if all := out + log.String(); strings.Contains(all, note) {
			t.Errorf("sync -t gemini noted AGENTS.md, which it does not write:\n%s", all)
		}
	})
	t.Run("json", func(t *testing.T) {
		partialIsolationProject(t, c)
		if got := syncJSONMessagesWith(t, note, "sync", "-t", "gemini", "--json"); len(got) != 0 {
			t.Errorf("sync -t gemini --json noted AGENTS.md: %q", got)
		}
	})
}

// The VS Code note is about AGENTS.md as well as Copilot's file, so a
// codex-only run that writes AGENTS.md still reports it.
func TestSync_CodexRunKeepsTheVSCodeNoteAboutTheAGENTSmdItWrites(t *testing.T) {
	for _, c := range []partialIsolationCase{
		{
			name:   "instructions file",
			config: "version: 1\ntargets: [claude, codex, copilot]\n",
			files: map[string]string{
				".vscode/settings.json":           "{\"chat.useAgentsMdFile\": true}\n",
				".github/copilot-instructions.md": "# Copilot instructions\n",
			},
		},
		{
			// codex's adapter writes AGENTS.md itself as its rules-file.
			name:   "codex rules-file",
			config: "version: 1\ntargets: [codex, copilot]\noutputs:\n  codex:\n    rules-file: AGENTS.md\n",
			files: map[string]string{
				".vscode/settings.json":           "{\"chat.useAgentsMdFile\": true}\n",
				".github/copilot-instructions.md": "# Copilot instructions\n",
				".agnostic-ai/rules/style.md":     "---\ndescription: Style\n---\nKeep functions short.\n",
			},
		},
	} {
		t.Run(c.name, func(t *testing.T) {
			log := partialIsolationProject(t, c)
			out, err := runCLI(t, "sync", "-t", "codex")
			if err != nil {
				t.Fatalf("sync -t codex: %v\n%s", err, out)
			}
			if n := strings.Count(out+log.String(), "keeps chat.useAgentsMdFile on"); n != 1 {
				t.Errorf("VS Code note printed %d times, want once:\n%s%s", n, out, log)
			}
		})
	}
}

// With chat.useAgentsMdFile unset, VS Code loads AGENTS.md by default. A
// codex run leaves the settings file alone, so it notes that VS Code loads
// both files; a full run has Copilot turn the key off and notes nothing.
func TestSync_VSCodeNoteReadsTheUnsetKeyARunLeaves(t *testing.T) {
	const note = "keeps chat.useAgentsMdFile on"
	for _, c := range []struct {
		name string
		args []string
		want int
	}{
		{"partial", []string{"sync", "-t", "codex"}, 1},
		// The existing instructions file is hand-written, so a run that
		// writes it keeps a backup.
		{"full", []string{"sync", "--backup"}, 0},
	} {
		setup := func(t *testing.T) *bytes.Buffer {
			t.Helper()
			return partialIsolationProject(t, partialIsolationCase{
				config: "version: 1\ntargets: [codex, copilot]\n",
				files:  map[string]string{".github/copilot-instructions.md": "# Copilot instructions\n"},
			})
		}
		t.Run(c.name+"/text", func(t *testing.T) {
			log := setup(t)
			out, err := runCLI(t, c.args...)
			if err != nil {
				t.Fatalf("%v: %v\n%s", c.args, err, out)
			}
			if n := strings.Count(out+log.String(), note); n != c.want {
				t.Errorf("%v printed the VS Code note %d times, want %d:\n%s%s", c.args, n, c.want, out, log)
			}
		})
		t.Run(c.name+"/json", func(t *testing.T) {
			setup(t)
			if got := syncJSONMessagesWith(t, note, append(slices.Clone(c.args), "--json")...); len(got) != c.want {
				t.Errorf("%v --json carried %d VS Code notes, want %d: %q", c.args, len(got), c.want, got)
			}
		})
	}
}

// VS Code loads both files only once both exist. A codex run in a fresh
// checkout writes AGENTS.md alone, so it notes nothing; in a synced one,
// Copilot's instructions file is already there, so it notes it once.
func TestSync_VSCodeNoteNeedsBothFilesAfterTheRun(t *testing.T) {
	const note = "keeps chat.useAgentsMdFile on"
	for _, c := range []struct {
		name   string
		synced bool
		want   int
	}{
		{"fresh", false, 0},
		{"synced", true, 1},
	} {
		setup := func(t *testing.T) *bytes.Buffer {
			t.Helper()
			log := partialIsolationProject(t, partialIsolationCase{
				config: "version: 1\ntargets: [codex, copilot]\n",
				files:  map[string]string{".vscode/settings.json": "{\"chat.useAgentsMdFile\": true}\n"},
			})
			if c.synced {
				if out, err := runCLI(t, "sync"); err != nil {
					t.Fatalf("sync: %v\n%s", err, out)
				}
				log.Reset()
				adapters.ResetCoverageNotes()
			}
			return log
		}
		t.Run(c.name+"/text", func(t *testing.T) {
			log := setup(t)
			// Text folds a note the last sync printed into a count.
			out, err := runCLI(t, "sync", "-t", "codex", "-vv")
			if err != nil {
				t.Fatalf("sync -t codex: %v\n%s", err, out)
			}
			if n := strings.Count(out+log.String(), note); n != c.want {
				t.Errorf("sync -t codex printed the VS Code note %d times, want %d:\n%s%s", n, c.want, out, log)
			}
		})
		t.Run(c.name+"/json", func(t *testing.T) {
			setup(t)
			if got := syncJSONMessagesWith(t, note, "sync", "-t", "codex", "--json"); len(got) != c.want {
				t.Errorf("sync -t codex --json carried %d VS Code notes, want %d: %q", len(got), c.want, got)
			}
		})
	}
}

// Claude's rules-file on Copilot's instructions file has nothing to write
// without rules, so a fresh claude and codex run leaves that file absent
// and VS Code loads AGENTS.md alone: no note.
func TestSync_VSCodeNoteSkipsAnEmptyRulesFileItDoesNotWrite(t *testing.T) {
	const note = "keeps chat.useAgentsMdFile on"
	args := []string{"sync", "-t", "claude", "-t", "codex"}
	setup := func(t *testing.T) *bytes.Buffer {
		t.Helper()
		return partialIsolationProject(t, partialIsolationCase{
			config: "version: 1\ntargets: [claude, codex, copilot]\noutputs:\n  claude:\n    rules-file: .github/copilot-instructions.md\n",
			files:  map[string]string{".vscode/settings.json": "{\"chat.useAgentsMdFile\": true}\n"},
		})
	}
	t.Run("text", func(t *testing.T) {
		log := setup(t)
		out, err := runCLI(t, args...)
		if err != nil {
			t.Fatalf("%v: %v\n%s", args, err, out)
		}
		if _, err := os.Stat(".github/copilot-instructions.md"); !os.IsNotExist(err) {
			t.Fatalf("the empty rules-file was written (%v)", err)
		}
		if n := strings.Count(out+log.String(), note); n != 0 {
			t.Errorf("%v printed the VS Code note %d times, want none:\n%s%s", args, n, out, log)
		}
	})
	t.Run("json", func(t *testing.T) {
		setup(t)
		if got := syncJSONMessagesWith(t, note, append(slices.Clone(args), "--json")...); len(got) != 0 {
			t.Errorf("%v --json carried %d VS Code notes, want none: %q", args, len(got), got)
		}
	})
}

// VS Code reads only .github/copilot-instructions.md, whatever
// outputs.copilot.file says. A codex run notes that VS Code loads both
// files only when that native file exists, not Copilot's override.
func TestSync_VSCodeNoteChecksTheNativeCopilotFile(t *testing.T) {
	const note = "keeps chat.useAgentsMdFile on"
	for _, c := range []struct {
		name  string
		files map[string]string
		want  int
	}{
		{"override only", map[string]string{"COPILOT.md": "# Copilot instructions\n"}, 0},
		{"native file", map[string]string{"COPILOT.md": "# Copilot instructions\n", ".github/copilot-instructions.md": "# Copilot instructions\n"}, 1},
	} {
		setup := func(t *testing.T) *bytes.Buffer {
			t.Helper()
			files := maps.Clone(c.files)
			files[".vscode/settings.json"] = "{\"chat.useAgentsMdFile\": true}\n"
			return partialIsolationProject(t, partialIsolationCase{
				config: "version: 1\ntargets: [codex, copilot]\noutputs:\n  copilot:\n    file: COPILOT.md\n",
				files:  files,
			})
		}
		t.Run(c.name+"/text", func(t *testing.T) {
			log := setup(t)
			out, err := runCLI(t, "sync", "-t", "codex")
			if err != nil {
				t.Fatalf("sync -t codex: %v\n%s", err, out)
			}
			if n := strings.Count(out+log.String(), note); n != c.want {
				t.Errorf("sync -t codex printed the VS Code note %d times, want %d:\n%s%s", n, c.want, out, log)
			}
		})
		t.Run(c.name+"/json", func(t *testing.T) {
			setup(t)
			if got := syncJSONMessagesWith(t, note, "sync", "-t", "codex", "--json"); len(got) != c.want {
				t.Errorf("sync -t codex --json carried %d VS Code notes, want %d: %q", len(got), c.want, got)
			}
		})
	}
}

// Claude's rules-file on AGENTS.md has nothing to write without rules,
// so a claude run leaves AGENTS.md alone and notes nothing about the
// review variables the codex and opencode instructions file would hold.
func TestSync_ClaudeRunNotesNothingAboutAnEmptyRulesFile(t *testing.T) {
	const note = "verbatim, because the tools that read the file"
	setup := func(t *testing.T) *bytes.Buffer {
		t.Helper()
		return partialIsolationProject(t, partialIsolationCase{
			config: "version: 1\ntargets: [claude, codex, opencode]\noutputs:\n  claude:\n    rules-file: AGENTS.md\n",
			files:  map[string]string{".agnostic-ai/reviews/paths.md": "---\ndescription: Paths\n---\nCheck {{$AGENTS_DIR}} stays tidy.\n"},
		})
	}
	t.Run("text", func(t *testing.T) {
		log := setup(t)
		out, err := runCLI(t, "sync", "-t", "claude")
		if err != nil {
			t.Fatalf("sync -t claude: %v\n%s", err, out)
		}
		if _, err := os.Stat("AGENTS.md"); !os.IsNotExist(err) {
			t.Fatalf("sync -t claude wrote AGENTS.md (%v)", err)
		}
		if all := out + log.String(); strings.Contains(all, note) {
			t.Errorf("sync -t claude printed a review variable note:\n%s", all)
		}
	})
	t.Run("json", func(t *testing.T) {
		setup(t)
		if got := syncJSONMessagesWith(t, note, "sync", "-t", "claude", "--json"); len(got) != 0 {
			t.Errorf("sync -t claude --json carried review variable notes: %q", got)
		}
	})
}
