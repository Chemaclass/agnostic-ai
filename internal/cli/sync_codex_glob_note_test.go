package cli

import (
	"bytes"
	"encoding/json"
	"os"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/adapters"
	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

func codexGlobNoteProject(t *testing.T) {
	t.Helper()
	testutil.Chdir(t, t.TempDir())
	isolateGit(t)
	writeFile(t, "agnostic-ai.yaml", "version: 1\ntargets: [claude, codex]\n")
	writeFile(t, ".agnostic-ai/rules/no-console-log.md", "---\ndescription: No console log\nglobs: [\"**/*.ts\"]\n---\nNo console.log.\n")
}

// The note gave two pieces of advice for one problem.
func TestSync_CodexGlobNoteGivesOneAdvice(t *testing.T) {
	codexGlobNoteProject(t)
	silence(t)
	var log bytes.Buffer
	adapters.SetWarner(&log)
	t.Cleanup(func() { adapters.ResetCoverageNotes(); adapters.SetWarner(os.Stderr) })

	if out, err := runCLI(t, "sync"); err != nil {
		t.Fatalf("sync: %v\n%s", err, out)
	}
	want := `  note: .agnostic-ai/rules/no-console-log.md: codex: rule "no-console-log" is always loaded from AGENTS.md (native directory instructions cannot preserve selector "**/*.ts"); use whole-subtree globs such as src/api/** or set outputs.codex.nested-glob-rules: false`
	found := false
	for line := range strings.SplitSeq(log.String(), "\n") {
		if strings.Contains(line, "no-console-log") && strings.HasPrefix(line, "  note: ") {
			found = true
			if line != want {
				t.Errorf("note:\n%s\nwant:\n%s", line, want)
			}
		}
	}
	if !found {
		t.Errorf("no codex glob note:\n%s", log.String())
	}
}

// Its JSON record named the project, with no kind or count.
func TestSyncJSON_CodexGlobNoteNamesCodexAndTheRule(t *testing.T) {
	codexGlobNoteProject(t)
	silence(t)

	out, err := runRoot(t, "sync", "--json")
	if err != nil {
		t.Fatalf("sync --json: %v\n%s", err, out)
	}
	var got struct {
		Notes []struct {
			Target  string `json:"target"`
			Kind    string `json:"kind"`
			Count   int    `json:"count"`
			Message string `json:"message"`
		} `json:"notes"`
	}
	if err := json.Unmarshal([]byte(out), &got); err != nil {
		t.Fatalf("decode: %v\n%s", err, out)
	}
	for _, n := range got.Notes {
		if !strings.Contains(n.Message, `rule "no-console-log" is always loaded`) {
			continue
		}
		if n.Target != "codex" || n.Kind != "rule" || n.Count != 1 {
			t.Errorf("note record = %+v, want target codex, kind rule, count 1", n)
		}
		return
	}
	t.Errorf("no codex glob note in:\n%s", out)
}

// Scope validation prepared the rule for codex even when the run left
// codex out, so a claude-only sync reported where codex loads it.
func TestSync_PartialRunLeavesOutTheCodexGlobNote(t *testing.T) {
	codexGlobNoteProject(t)
	silence(t)
	var log bytes.Buffer
	adapters.SetWarner(&log)
	t.Cleanup(func() { adapters.ResetCoverageNotes(); adapters.SetWarner(os.Stderr) })

	out, err := runCLI(t, "sync", "-t", "claude")
	if err != nil {
		t.Fatalf("sync -t claude: %v\n%s", err, out)
	}
	if all := out + log.String(); strings.Contains(all, "is always loaded from") {
		t.Errorf("sync -t claude printed the codex glob note:\n%s", all)
	}
}

func TestSyncJSON_PartialRunLeavesOutTheCodexGlobNote(t *testing.T) {
	codexGlobNoteProject(t)
	silence(t)

	if got := syncJSONMessagesWith(t, "is always loaded from", "sync", "-t", "claude", "--json"); len(got) != 0 {
		t.Errorf("sync -t claude --json carried the codex glob note: %q", got)
	}
}

// amp writes the shared AGENTS.md that codex loads for every task, as its
// instructions file or as its legacy rules-file, so an amp-only run that
// puts a rule codex cannot scope there notes it once.
func TestSync_AmpRunNotesTheCodexGlobFallbackItWrites(t *testing.T) {
	const note = `rule "no-console-log" is always loaded from AGENTS.md`
	for name, config := range map[string]string{
		"instructions file": "version: 1\ntargets: [amp, codex]\n",
		"amp rules-file":    "version: 1\ntargets: [amp, codex]\noutputs:\n  amp:\n    rules-file: AGENTS.md\n",
	} {
		setup := func(t *testing.T) *bytes.Buffer {
			t.Helper()
			return partialIsolationProject(t, partialIsolationCase{
				config: config,
				files:  map[string]string{".agnostic-ai/rules/no-console-log.md": "---\ndescription: No console log\nglobs: [\"**/*.ts\"]\n---\nNo console.log.\n"},
			})
		}
		t.Run(name+"/text", func(t *testing.T) {
			log := setup(t)
			out, err := runCLI(t, "sync", "-t", "amp")
			if err != nil {
				t.Fatalf("sync -t amp: %v\n%s", err, out)
			}
			if got, err := os.ReadFile("AGENTS.md"); err != nil || !strings.Contains(string(got), "No console.log.") {
				t.Fatalf("AGENTS.md lacks the rule (%v):\n%s", err, got)
			}
			if n := strings.Count(out+log.String(), note); n != 1 {
				t.Errorf("codex glob note printed %d times, want once:\n%s%s", n, out, log)
			}
		})
		// The previews note what the write would.
		for _, mode := range []string{"write", "--check", "--plan"} {
			t.Run(name+"/json/"+mode, func(t *testing.T) {
				setup(t)
				args := []string{"sync", "-t", "amp", "--json"}
				if mode != "write" {
					args = append(args, mode)
				}
				if got := jsonMessagesWith(t, note, args...); len(got) != 1 {
					t.Errorf("%v carried %d codex glob notes, want one: %q", args, len(got), got)
				}
			})
		}
	}
}

// Under prefer-spec the last owner of a contested file wins. An amp-only
// run that writes codex's winning AGENTS.md notes the codex-only rule it
// leaves there, from the bytes that land rather than amp's own.
func TestSync_PreferSpecAmpRunNotesTheCodexRuleInTheWinningFile(t *testing.T) {
	const note = `rule "no-console-log" is always loaded from AGENTS.md`
	setup := func(t *testing.T) *bytes.Buffer {
		t.Helper()
		return partialIsolationProject(t, partialIsolationCase{
			config: "version: 1\ntargets: [amp, codex]\nsync:\n  collision-policy: prefer-spec\noutputs:\n  amp:\n    rules-file: AGENTS.md\n  codex:\n    rules-file: AGENTS.md\n",
			files: map[string]string{
				".agnostic-ai/rules/no-console-log.md": "---\ndescription: No console log\nglobs: [\"**/*.ts\"]\ntargets: [codex]\n---\nNo console.log.\n",
				".agnostic-ai/rules/style.md":          "---\ndescription: Style\n---\nKeep functions short.\n",
			},
		})
	}
	t.Run("text", func(t *testing.T) {
		log := setup(t)
		out, err := runCLI(t, "sync", "-t", "amp")
		if err != nil {
			t.Fatalf("sync -t amp: %v\n%s", err, out)
		}
		if got, err := os.ReadFile("AGENTS.md"); err != nil || !strings.Contains(string(got), "No console.log.") {
			t.Fatalf("AGENTS.md lacks the codex rule (%v):\n%s", err, got)
		}
		if n := strings.Count(out+log.String(), note); n != 1 {
			t.Errorf("codex glob note printed %d times, want once:\n%s%s", n, out, log)
		}
	})
	t.Run("json", func(t *testing.T) {
		setup(t)
		if got := syncJSONMessagesWith(t, note, "sync", "-t", "amp", "--json"); len(got) != 1 {
			t.Errorf("sync -t amp --json carried %d codex glob notes, want one: %q", len(got), got)
		}
	})
}

// With amp last under prefer-spec, amp's AGENTS.md wins over codex's, so a
// codex run leaves the codex-only rule out of the file and notes nothing
// about loading it from there.
func TestSync_PreferSpecCodexRunNotesNoRuleTheWinningFileLacks(t *testing.T) {
	const note = `rule "no-console-log" is always loaded from`
	setup := func(t *testing.T) *bytes.Buffer {
		t.Helper()
		return partialIsolationProject(t, partialIsolationCase{
			config: "version: 1\ntargets: [codex, amp]\nsync:\n  collision-policy: prefer-spec\noutputs:\n  amp:\n    rules-file: AGENTS.md\n  codex:\n    rules-file: AGENTS.md\n",
			files: map[string]string{
				".agnostic-ai/rules/no-console-log.md": "---\ndescription: No console log\nglobs: [\"**/*.ts\"]\ntargets: [codex]\n---\nNo console.log.\n",
				".agnostic-ai/rules/style.md":          "---\ndescription: Style\n---\nKeep functions short.\n",
			},
		})
	}
	t.Run("text", func(t *testing.T) {
		log := setup(t)
		out, err := runCLI(t, "sync", "-t", "codex")
		if err != nil {
			t.Fatalf("sync -t codex: %v\n%s", err, out)
		}
		got, err := os.ReadFile("AGENTS.md")
		if err != nil || !strings.Contains(string(got), "Keep functions short.") || strings.Contains(string(got), "No console.log.") {
			t.Fatalf("AGENTS.md should hold amp's winning rules only (%v):\n%s", err, got)
		}
		if n := strings.Count(out+log.String(), note); n != 0 {
			t.Errorf("codex glob note printed %d times, want none:\n%s%s", n, out, log)
		}
	})
	t.Run("json", func(t *testing.T) {
		setup(t)
		if got := syncJSONMessagesWith(t, note, "sync", "-t", "codex", "--json"); len(got) != 0 {
			t.Errorf("sync -t codex --json carried %d codex glob notes, want none: %q", len(got), got)
		}
	})
}

// Under prefer-spec the last owner of a contested file wins. Claude's
// rules-file writes each rule as a "## " section, and a claude run that
// writes AGENTS.md that way notes the rule codex loads from there.
func TestSync_PreferSpecClaudeRunNotesTheCodexRuleInItsRulesFile(t *testing.T) {
	const note = `rule "no-console-log" is always loaded from AGENTS.md`
	setup := func(t *testing.T) *bytes.Buffer {
		t.Helper()
		return partialIsolationProject(t, partialIsolationCase{
			config: "version: 1\ntargets: [codex, claude]\nsync:\n  collision-policy: prefer-spec\noutputs:\n  claude:\n    rules-file: AGENTS.md\n  codex:\n    rules-file: AGENTS.md\n",
			files:  map[string]string{".agnostic-ai/rules/no-console-log.md": "---\ndescription: No console log\nglobs: [\"**/*.ts\"]\n---\nNo console.log.\n"},
		})
	}
	t.Run("text", func(t *testing.T) {
		log := setup(t)
		out, err := runCLI(t, "sync", "-t", "claude")
		if err != nil {
			t.Fatalf("sync -t claude: %v\n%s", err, out)
		}
		if got, err := os.ReadFile("AGENTS.md"); err != nil || !strings.Contains(string(got), "## no-console-log\n\n<!-- source: ") || !strings.Contains(string(got), "No console.log.") {
			t.Fatalf("AGENTS.md lacks claude's rule section (%v):\n%s", err, got)
		}
		if n := strings.Count(out+log.String(), note); n != 1 {
			t.Errorf("codex glob note printed %d times, want once:\n%s%s", n, out, log)
		}
	})
	t.Run("json", func(t *testing.T) {
		setup(t)
		if got := syncJSONMessagesWith(t, note, "sync", "-t", "claude", "--json"); len(got) != 1 {
			t.Errorf("sync -t claude --json carried %d codex glob notes, want one: %q", len(got), got)
		}
	})
}
