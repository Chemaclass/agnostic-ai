package cli

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/testutil"
	"github.com/chemaclass/agnostic-ai/internal/textedit"
)

func TestReconcileImportedModel(t *testing.T) {
	cases := []struct {
		name, source, file, existing, native, want string
		holds                                      bool
	}{
		{"new vendor model", "copilot", "rev.md", "", "model: gpt-4\n", "model: {copilot: gpt-4}\n", true},
		{"new shared agent file", "goose", "rev.md", "", "model: gpt-4\n", "model: {goose: gpt-4, openhands: gpt-4}\n", true},
		{"spec without a model", "copilot", "rev.md", "---\nname: rev\n---\n", "model: gpt-4\n", "model: {copilot: gpt-4}\n", true},
		{"scalar only this tool reads", "copilot", "rev.md", "---\nname: rev\nmodel: gpt-3\n---\n", "model: gpt-4\n", "model: gpt-4\n", true},
		{"scalar other tools read", "opencode", "rev.md", "---\nname: rev\nmodel: sonnet\n---\n", "model: gpt-5\n", "model: {default: sonnet, opencode: gpt-5}\n", true},
		{"scalar sync already gives", "opencode", "rev.md", "---\nname: rev\nmodel: sonnet\n---\n", "model: sonnet\n", "model: sonnet\n", true},
		{"tier sync resolves the same", "opencode", "rev.md", "---\nname: rev\nmodel: fast\n---\n", "model: gpt-5-mini\n", "model: fast\n", true},
		{"map sets only the tool's entry", "opencode", "rev.md", "---\nname: rev\nmodel: {default: sonnet, junie: j}\n---\n", "model: gpt-5\n", "model: {default: sonnet, junie: j, opencode: gpt-5}\n", true},
		{"map sets both shared entries", "goose", "rev.md", "---\nname: rev\nmodel: {goose: a, openhands: a}\n---\n", "model: b\n", "model: {goose: b, openhands: b}\n", true},
		{"body-only edit where the format holds no model", "trae", "rev.md", "---\nname: rev\nmodel: {default: sonnet, trae: foo}\n---\n", "", "model: {default: sonnet, trae: foo}\n", false},
		{"deleted model drops the tool's entry", "opencode", "rev.md", "---\nname: rev\nmodel: {junie: j, opencode: o}\n---\n", "", "model: {junie: j}\n", true},
		{"inherit stays portable", "copilot", "rev.md", "", "model: inherit\n", "model: inherit\n", true},
		{"claude scopes only its own names", "claude", "rev.md", "", "model: gpt-4\n", "model: gpt-4\n", true},
		{"skills stay as written", "codex", "SKILL.md", "", "model: sonnet\n", "model: sonnet\n", true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			cfg := &config.Config{
				Targets: []string{"claude", c.source},
				Models:  map[string]config.ModelTier{"fast": {Models: map[string]string{"opencode": "gpt-5-mini", "default": "sonnet"}}},
			}
			if c.name == "scalar only this tool reads" {
				cfg.Targets = []string{c.source}
			}
			var existing []byte
			if c.existing != "" {
				existing = []byte(c.existing)
			}
			im := (importer{}).withSourceScope(importSourceScope{target: c.source, config: cfg})
			got, err := im.reconcileImportedModel(existing, []byte("---\nname: rev\n"+c.native+"---\n"), filepath.Join("x", c.file), c.holds)
			if err != nil {
				t.Fatal(err)
			}
			_, _, gotMeta := textedit.ClaudeFrontmatter(string(got))
			_, _, wantMeta := textedit.ClaudeFrontmatter("---\nname: rev\n" + c.want + "---\n")
			if !reflect.DeepEqual(gotMeta, wantMeta) {
				t.Errorf("got:\n%s\nwant:\n%s", got, c.want)
			}
		})
	}
}

func TestImportSourceScope_KeepsParallelSourceDecisionsSeparate(t *testing.T) {
	importerForProject := func(target, model, hooksRoot string) importer {
		targets := []string{"claude", target}
		cfg := &config.Config{
			Targets: targets,
			Models:  map[string]config.ModelTier{"fast": {Models: map[string]string{target: model}}},
			Outputs: map[string]config.Output{"goose": {HooksFile: hooksRoot + "/hooks/hooks.json"}},
		}
		return (importer{}).withSourceScope(importSourceScope{target: target, config: cfg, sources: targets})
	}
	matching := importerForProject("opencode", "gpt-5-mini", "custom/first")
	different := importerForProject("copilot", "gpt-5", "custom/second")
	checkScope := func(t *testing.T, im importer, wantModel, wantHooksRoot string, wantPeer bool) {
		t.Helper()
		t.Parallel()
		existing := []byte("---\nname: reviewer\nmodel: fast\n---\n")
		native := []byte("---\nname: reviewer\nmodel: gpt-5-mini\n---\n")
		got, err := im.reconcileImportedModel(existing, native, filepath.Join(config.SourceBaseDir, "agents", "reviewer.md"), true)
		if err != nil {
			t.Fatal(err)
		}
		_, _, gotMeta := textedit.ClaudeFrontmatter(string(got))
		_, _, wantMeta := textedit.ClaudeFrontmatter("---\nname: reviewer\nmodel: " + wantModel + "\n---\n")
		if !reflect.DeepEqual(gotMeta["model"], wantMeta["model"]) {
			t.Errorf("model = %#v, want %#v", gotMeta["model"], wantMeta["model"])
		}
		if got := im.gooseSyncPluginRoot(); got != wantHooksRoot {
			t.Errorf("Goose plugin root = %q, want %q", got, wantHooksRoot)
		}
		if got := im.rootAgentsMainFileClaimedByPeer(); got != wantPeer {
			t.Errorf("peer owns root instructions = %t, want %t", got, wantPeer)
		}
	}
	t.Run("tier resolves to the native model", func(t *testing.T) {
		checkScope(t, matching, "fast", "custom/first", true)
	})
	t.Run("tier resolves to a different model", func(t *testing.T) {
		checkScope(t, different, "{default: fast, copilot: gpt-5-mini}", "custom/second", false)
	})
}

func TestImportThenUseClaude_KeepsAnotherToolsModelOutOfClaude(t *testing.T) {
	cases := []struct {
		name, sources, claudeFile string
		native                    map[string]string
	}{
		{
			name: "codex agent", sources: "codex", claudeFile: ".claude/agents/reviewer.md",
			native: map[string]string{".codex/agents/reviewer.toml": "name = \"reviewer\"\ndescription = \"Reviews diffs.\"\nmodel = \"gpt-5.5\"\ndeveloper_instructions = \"Review.\"\n"},
		},
		{
			name: "copilot agent", sources: "copilot", claudeFile: ".claude/agents/reviewer.md",
			native: map[string]string{".github/agents/reviewer.agent.md": "---\nname: reviewer\ndescription: Reviews diffs.\nmodel: gpt-4.1\n---\n\nReview.\n"},
		},
		{
			name: "copilot agent over a claude agent without a model", sources: "claude,copilot", claudeFile: ".claude/agents/reviewer.md",
			native: map[string]string{
				".claude/agents/reviewer.md":       "---\nname: reviewer\ndescription: Reviews diffs.\n---\n\nReview.\n",
				".github/agents/reviewer.agent.md": "---\nname: reviewer\ndescription: Reviews diffs.\nmodel: gpt-4.1\n---\n\nReview.\n",
			},
		},
		{
			name: "opencode command", sources: "opencode", claudeFile: ".claude/commands/check.md",
			native: map[string]string{".opencode/commands/check.md": "---\ndescription: Check.\nmodel: gpt-4.1\n---\n\nCheck.\n"},
		},
		{
			name: "gemini settings", sources: "gemini",
			native: map[string]string{".gemini/settings.json": `{"model":{"name":"gemini-2.5-pro"}}`},
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			dir := testutil.TempCwd(t)
			silence(t)
			writeFile(t, filepath.Join(dir, "agnostic-ai.yaml"), "version: 1\ntargets: ["+c.sources+"]\n")
			for path, body := range c.native {
				writeFile(t, filepath.Join(dir, path), body)
			}
			execCLI(t, append([]string{"import"}, strings.Split(c.sources, ",")...)...)
			execCLI(t, "use", "claude")

			if c.claudeFile != "" {
				if got := readFile(t, filepath.Join(dir, c.claudeFile)); strings.Contains(got, "model") {
					t.Errorf("%s got another tool's model:\n%s", c.claudeFile, got)
				}
			}
			if raw, err := os.ReadFile(filepath.Join(dir, ".claude", "settings.json")); err == nil && strings.Contains(string(raw), "gemini-") {
				t.Errorf(".claude/settings.json got Gemini's model:\n%s", raw)
			}
		})
	}
}

func TestImportGoose_SharedAgentFileSyncsWithOpenHands(t *testing.T) {
	dir := testutil.TempCwd(t)
	silence(t)
	writeFile(t, filepath.Join(dir, "agnostic-ai.yaml"), "version: 1\ntargets: [goose, openhands]\n")
	writeFile(t, filepath.Join(dir, ".agents", "agents", "reviewer.md"), "---\nname: reviewer\ndescription: Reviews diffs.\nmodel: gpt-5.5\n---\n\nReview.\n")

	execCLI(t, "import", "goose")
	execCLI(t, "sync")
	execCLI(t, "sync", "--check")

	if got := readFile(t, filepath.Join(dir, ".agents", "agents", "reviewer.md")); !strings.Contains(got, "model: gpt-5.5") {
		t.Errorf("shared agent file lost its model:\n%s", got)
	}
}

func TestImportGoose_ReimportOfAnEditedSharedAgentModelSyncs(t *testing.T) {
	for name, edited := range map[string]string{
		"changed": "model: gpt-6\n",
		"deleted": "",
	} {
		t.Run(name, func(t *testing.T) {
			dir := testutil.TempCwd(t)
			silence(t)
			writeFile(t, filepath.Join(dir, "agnostic-ai.yaml"), "version: 1\ntargets: [goose, openhands]\n")
			native := filepath.Join(dir, ".agents", "agents", "reviewer.md")
			writeFile(t, native, "---\nname: reviewer\ndescription: Reviews diffs.\nmodel: gpt-5.5\n---\n\nReview.\n")
			execCLI(t, "import", "goose")
			execCLI(t, "sync")

			writeFile(t, native, strings.Replace(readFile(t, native), "model: gpt-5.5\n", edited, 1))
			execCLI(t, "import", "goose")
			execCLI(t, "sync")
			execCLI(t, "sync", "--check")

			got := readFile(t, native)
			if edited == "" && strings.Contains(got, "model:") || edited != "" && !strings.Contains(got, edited) {
				t.Errorf("shared agent file did not follow the edit:\n%s", got)
			}
		})
	}
}

func TestImportOpenCode_ReimportOfAnEditedCommandModelStaysScoped(t *testing.T) {
	dir := testutil.TempCwd(t)
	silence(t)
	writeFile(t, filepath.Join(dir, "agnostic-ai.yaml"), "version: 1\ntargets: [opencode, claude]\n")
	native := filepath.Join(dir, ".opencode", "commands", "check.md")
	writeFile(t, native, "---\ndescription: Check.\nmodel: gpt-4.1\n---\n\nCheck.\n")
	execCLI(t, "import", "opencode")
	execCLI(t, "sync")

	writeFile(t, native, strings.Replace(readFile(t, native), "gpt-4.1", "gpt-5", 1))
	execCLI(t, "import", "opencode")
	execCLI(t, "sync")

	if got := readFile(t, filepath.Join(dir, ".claude", "commands", "check.md")); strings.Contains(got, "model") {
		t.Errorf("claude got OpenCode's model:\n%s", got)
	}
	if got := readFile(t, native); !strings.Contains(got, "gpt-5") {
		t.Errorf("opencode lost its edited model:\n%s", got)
	}
}

func TestImport_CommandModelsFromTwoToolsStayPerTool(t *testing.T) {
	for _, sources := range [][]string{{"claude", "opencode"}, {"opencode", "junie"}} {
		t.Run(strings.Join(sources, "+"), func(t *testing.T) {
			dir := testutil.TempCwd(t)
			silence(t)
			writeFile(t, filepath.Join(dir, "agnostic-ai.yaml"), "version: 1\ntargets: ["+strings.Join(sources, ", ")+"]\n")
			native := map[string]string{
				"claude":   ".claude/commands/check.md",
				"opencode": ".opencode/commands/check.md",
				"junie":    ".junie/commands/check.md",
			}
			model := map[string]string{"claude": "sonnet", "opencode": "gpt-5", "junie": "junie-model"}
			for _, s := range sources {
				writeFile(t, filepath.Join(dir, native[s]), "---\ndescription: Check.\nmodel: "+model[s]+"\n---\n\nCheck.\n")
			}
			execCLI(t, append([]string{"import"}, sources...)...)
			execCLI(t, "sync")

			for _, s := range sources {
				got := readFile(t, filepath.Join(dir, native[s]))
				if !strings.Contains(got, "model: "+model[s]) {
					t.Errorf("%s lost its own model:\n%s", s, got)
				}
				for _, other := range sources {
					if other != s && strings.Contains(got, model[other]) {
						t.Errorf("%s got %s's model:\n%s", s, other, got)
					}
				}
			}
		})
	}
}

func TestImport_SecondToolWithTheSameAgentModelImportsCleanly(t *testing.T) {
	dir := testutil.TempCwd(t)
	silence(t)
	writeFile(t, filepath.Join(dir, "agnostic-ai.yaml"), "version: 1\ntargets: [copilot, cursor]\n")
	writeFile(t, filepath.Join(dir, ".github", "agents", "reviewer.agent.md"), "---\nname: reviewer\ndescription: Reviews diffs.\nmodel: gpt-5\n---\n\nReview.\n")
	writeFile(t, filepath.Join(dir, ".cursor", "agents", "reviewer.md"), "---\nname: reviewer\ndescription: Reviews diffs.\nmodel: gpt-5\n---\n\nReview.\n")

	execCLI(t, "import", "copilot")
	execCLI(t, "import", "cursor")
	execCLI(t, "sync")
	execCLI(t, "sync", "--check")
}
