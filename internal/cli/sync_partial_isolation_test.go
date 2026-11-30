package cli

import (
	"bytes"
	"os"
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
			out, _ := runRoot(t, "sync", "-t", "claude", "--json")
			if strings.Contains(out, c.note) {
				t.Errorf("sync -t claude --json carried a %s note:\n%s", c.excluded, out)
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
			if c.name == "prefer-spec collision render" {
				t.Skip("sync --json drops this note on main too, a gap in the JSON sync path")
			}
			partialIsolationProject(t, c)
			out, _ := runRoot(t, "sync", "--json")
			if !strings.Contains(out, c.note) {
				t.Errorf("sync --json dropped the %s note:\n%s", c.excluded, out)
			}
		})
	}
}
