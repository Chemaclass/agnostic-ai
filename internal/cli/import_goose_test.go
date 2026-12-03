package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

// TestImportGoose_RoundTripFixedPoint emits a kit-sink bundle to goose,
// wipes the source specs, imports the emitted tree back, then re-emits.
// The second emit must byte-match the first: import reconstructs rules
// (from the inlined `## Rules` block in AGENTS.md), agents (from
// `.agents/agents/`), skills (from `.agents/skills/`), hooks (from the
// plugin's `hooks/hooks.json`).
func TestImportGoose_RoundTripFixedPoint(t *testing.T) {
	dir := t.TempDir()
	testutil.Chdir(t, dir)
	silence(t)

	writeFile(t, filepath.Join(dir, "agnostic-ai.yaml"), "version: 1\ntargets: [goose]\n")
	writeFile(t, filepath.Join(dir, ".agnostic-ai", "AGNOSTIC_AI.md"), "# Project\n\nTop-level instructions.\n")
	writeFile(t, filepath.Join(dir, ".agnostic-ai", "rules", "r1.md"),
		"---\nname: r1\n---\n\nrule one body\n")
	writeFile(t, filepath.Join(dir, ".agnostic-ai", "agents", "reviewer.md"),
		"---\nname: reviewer\ndescription: Reviews code\nmodel: gpt-5.5\n---\n\nagent body\n")
	writeFile(t, filepath.Join(dir, ".agnostic-ai", "skills", "my-skill", "SKILL.md"),
		"---\nname: my-skill\ndescription: An example skill\n---\n\nSkill body here.\n")
	writeFile(t, filepath.Join(dir, ".agnostic-ai", "hooks", "edited.yaml"),
		"name: edited\nevent: PostToolUse\nmatcher: Edit\ncommand: echo edited\ntimeout: 12\n")
	writeFile(t, filepath.Join(dir, ".agnostic-ai", "hooks", "guard.yaml"),
		"name: guard\nevent: PreToolUse\nmatcher: Bash\ncommand: [\"echo a\", \"echo b\"]\nx-goose:\n  on_failure: block\n")

	execCLI(t, "sync", "-t", "goose")
	first := snapshotEmitted(t, dir)
	for _, want := range []string{
		"AGENTS.md",
		".agents/agents/reviewer.md",
		".agents/skills/my-skill/SKILL.md",
		".agents/plugins/agnostic-ai/plugin.json",
		".agents/plugins/agnostic-ai/hooks/hooks.json",
	} {
		if _, ok := first[want]; !ok {
			t.Fatalf("first emit produced no %s: %v", want, keys(first))
		}
	}

	if err := os.RemoveAll(filepath.Join(dir, ".agnostic-ai")); err != nil {
		t.Fatalf("wipe source specs: %v", err)
	}
	execCLI(t, "import", "goose")

	rule := readFile(t, filepath.Join(dir, ".agnostic-ai", "rules", "r1.md"))
	if !strings.Contains(rule, "rule one body") {
		t.Errorf("rule not reconstructed:\n%s", rule)
	}
	agent := readFile(t, filepath.Join(dir, ".agnostic-ai", "agents", "reviewer.md"))
	for _, want := range []string{"description: Reviews code", "goose: gpt-5.5", "agent body"} {
		if !strings.Contains(agent, want) {
			t.Errorf("agent lost %q:\n%s", want, agent)
		}
	}
	skill := readFile(t, filepath.Join(dir, ".agnostic-ai", "skills", "my-skill", "SKILL.md"))
	if !strings.Contains(skill, "description: An example skill") || !strings.Contains(skill, "Skill body here.") {
		t.Errorf("skill not reconstructed:\n%s", skill)
	}
	hooks := readHookSpecs(t, filepath.Join(dir, ".agnostic-ai", "hooks"))
	if len(hooks) != 2 {
		t.Fatalf("expected 2 hook specs, got %d: %v", len(hooks), keys(hooks))
	}
	joined := strings.Join(sortedValues(hooks), "\n")
	for _, want := range []string{
		"event: PostToolUse", "matcher: Edit", "timeout: 12",
		"event: PreToolUse", "- echo a", "- echo b",
		"on_failure: block", "target: goose",
	} {
		if !strings.Contains(joined, want) {
			t.Errorf("imported hook specs missing %q:\n%s", want, joined)
		}
	}

	execCLI(t, "sync", "-t", "goose")
	assertEmittedEqual(t, first, snapshotEmitted(t, dir))
}

// TestImportGoose_HintsFileRoundTripsWhenOptedIn covers the
// `outputs.goose.rules-file` project: rules reach both AGENTS.md and
// `.goosehints`, and the pair must not import every rule twice.
func TestImportGoose_HintsFileRoundTripsWhenOptedIn(t *testing.T) {
	dir := t.TempDir()
	testutil.Chdir(t, dir)
	silence(t)

	writeFile(t, filepath.Join(dir, "agnostic-ai.yaml"),
		"version: 1\ntargets: [goose]\noutputs:\n  goose:\n    rules-file: .goosehints\n")
	writeFile(t, filepath.Join(dir, ".agnostic-ai", "rules", "r1.md"),
		"---\nname: r1\n---\n\nrule one body\n")
	writeFile(t, filepath.Join(dir, ".agnostic-ai", "rules", "r2.md"),
		"---\nname: r2\n---\n\nrule two body\n")

	execCLI(t, "sync", "-t", "goose")
	first := snapshotEmitted(t, dir)
	if _, ok := first[".goosehints"]; !ok {
		t.Fatalf("first emit produced no hints file: %v", keys(first))
	}

	if err := os.RemoveAll(filepath.Join(dir, ".agnostic-ai")); err != nil {
		t.Fatalf("wipe source specs: %v", err)
	}
	execCLI(t, "import", "goose")

	entries, err := os.ReadDir(filepath.Join(dir, ".agnostic-ai", "rules"))
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 2 {
		var names []string
		for _, e := range entries {
			names = append(names, e.Name())
		}
		t.Fatalf("expected 2 rules after import, got %d: %v", len(entries), names)
	}

	execCLI(t, "sync", "-t", "goose")
	assertEmittedEqual(t, first, snapshotEmitted(t, dir))
}

// TestImportGoose_HandAuthoredHintsWithoutAgentsFile covers a project
// that never synced: `.goosehints` is the only rules source, so the
// AGENTS.md-first read has to fall through to it.
func TestImportGoose_HandAuthoredHintsWithoutAgentsFile(t *testing.T) {
	dir := t.TempDir()
	testutil.Chdir(t, dir)
	silence(t)

	writeFile(t, filepath.Join(dir, "agnostic-ai.yaml"), "version: 1\ntargets: [goose]\n")
	writeFile(t, filepath.Join(dir, ".goosehints"), "## house-style\n\nBe terse.\n")

	execCLI(t, "import", "goose")

	got := readFile(t, filepath.Join(dir, ".agnostic-ai", "rules", "house-style.md"))
	if !strings.Contains(got, "Be terse.") {
		t.Errorf("hand-authored hints not imported:\n%s", got)
	}
}

// TestImportGoose_PluginSkillsImport covers the plugin's other
// component: a skills directory bundled under a plugin root is a skill
// Goose loads, so it has to import like any other.
func TestImportGoose_PluginSkillsImport(t *testing.T) {
	dir := t.TempDir()
	testutil.Chdir(t, dir)
	silence(t)

	writeFile(t, filepath.Join(dir, "agnostic-ai.yaml"), "version: 1\ntargets: [goose]\n")
	writeFile(t, filepath.Join(dir, ".agents", "plugins", "team", "skills", "review", "SKILL.md"),
		"---\nname: review\ndescription: Review changes\n---\n\nReview body.\n")

	execCLI(t, "import", "goose")

	got := readFile(t, filepath.Join(dir, ".agnostic-ai", "skills", "review", "SKILL.md"))
	if !strings.Contains(got, "Review body.") {
		t.Errorf("plugin skill not imported:\n%s", got)
	}
}

// TestImportGoose_KnownSourceWiredIn guards the wiring: goose was an
// emit-only target with no import route at all (#894).
func TestImportGoose_KnownSourceWiredIn(t *testing.T) {
	if !isKnownImportSource("goose") {
		t.Error("goose should be a known import source")
	}
	sources := importSources()
	if !strings.Contains(sources, "goose") {
		t.Errorf("importSources() missing %q: %s", "goose", sources)
	}
}

func writeGoosePlugin(t *testing.T, dir, name, hooksJSON string) {
	t.Helper()
	plugin := filepath.Join(dir, ".agents", "plugins", name)
	writeFile(t, filepath.Join(plugin, "skills", name+"-skill", "SKILL.md"),
		"---\nname: "+name+"-skill\ndescription: Skill of "+name+"\n---\n\nBody.\n")
	writeFile(t, filepath.Join(plugin, "hooks", "hooks.json"), hooksJSON)
}

func gooseGuardHooks(command string) string {
	return `{"hooks":{"PreToolUse":[{"matcher":"Bash","hooks":[{"type":"command","command":"` + command + `"}]}]}}`
}

// TestImportGoose_SkipsDisabledPlugins: Goose loads neither skills nor
// hooks of a plugin in `disabledPlugins`, so import must not enable them.
// A closer scope wins, and `enabledPlugins` re-enables a plugin the user
// scope disabled.
func TestImportGoose_SkipsDisabledPlugins(t *testing.T) {
	dir := t.TempDir()
	testutil.Chdir(t, dir)
	silence(t)
	home := t.TempDir()
	t.Setenv("GOOSE_PATH_ROOT", home)

	writeFile(t, filepath.Join(dir, "agnostic-ai.yaml"), "version: 1\ntargets: [goose]\n")
	for _, name := range []string{"on", "off-project", "off-local", "off-user", "back-on"} {
		writeGoosePlugin(t, dir, name, gooseGuardHooks("echo "+name))
	}
	writeFile(t, filepath.Join(dir, ".config", "goose", "settings.json"),
		`{"disabledPlugins":["off-project"],"enabledPlugins":["back-on"]}`)
	writeFile(t, filepath.Join(dir, ".config", "goose", "settings.local.json"),
		`{"disabledPlugins":["off-local"]}`)
	writeFile(t, filepath.Join(home, ".config", "goose", "settings.json"),
		`{"disabledPlugins":["off-user","back-on"]}`)

	execCLI(t, "import", "goose")

	for _, name := range []string{"on", "back-on"} {
		if _, err := os.Stat(filepath.Join(dir, ".agnostic-ai", "skills", name+"-skill", "SKILL.md")); err != nil {
			t.Errorf("enabled plugin %s skill not imported: %v", name, err)
		}
	}
	for _, name := range []string{"off-project", "off-local", "off-user"} {
		if _, err := os.Stat(filepath.Join(dir, ".agnostic-ai", "skills", name+"-skill")); err == nil {
			t.Errorf("disabled plugin %s skill was imported", name)
		}
	}
	hooks := readHookSpecs(t, filepath.Join(dir, ".agnostic-ai", "hooks"))
	joined := strings.Join(sortedValues(hooks), "\n")
	for _, want := range []string{"echo on", "echo back-on"} {
		if !strings.Contains(joined, want) {
			t.Errorf("enabled hook %q missing:\n%s", want, joined)
		}
	}
	for _, bad := range []string{"echo off-project", "echo off-local", "echo off-user"} {
		if strings.Contains(joined, bad) {
			t.Errorf("disabled hook %q imported:\n%s", bad, joined)
		}
	}
}

func TestGooseSettingsLayers_WarnsAndKeepsLowerLayers(t *testing.T) {
	root, home := t.TempDir(), t.TempDir()
	t.Setenv("GOOSE_PATH_ROOT", home)
	log := captureLogOut(t)
	if layers := gooseSettingsLayers(root); len(layers) != 0 {
		t.Errorf("missing settings yielded %d layers", len(layers))
	}

	local := filepath.Join(root, ".config", "goose", "settings.local.json")
	project := filepath.Join(root, ".config", "goose", "settings.json")
	user := filepath.Join(home, ".config", "goose", "settings.json")
	writeFile(t, local, `{/* Goose settings use strict JSON. */ "enabledPlugins": ["team"]}`)
	if err := os.Mkdir(project, 0o755); err != nil {
		t.Fatal(err)
	}
	writeFile(t, user, `{"disabledPlugins":["team"]}`)

	layers := gooseSettingsLayers(root)
	if len(layers) != 1 || gooseEnabled(layers, "team") {
		t.Errorf("settings layers = %+v, want the user layer to disable the team plugin", layers)
	}
	want := "skipping unreadable Goose settings " + local + "\nskipping unreadable Goose settings " + project + "\n"
	if got := log.String(); got != want {
		t.Errorf("warning = %q, want %q", got, want)
	}
}

// TestImportGoose_SplitsHookGroupBySettings: timeout and on_failure
// belong to each command, so one matcher group splits per distinct pair
// instead of the first command's values spreading to the rest.
func TestImportGoose_SplitsHookGroupBySettings(t *testing.T) {
	dir := t.TempDir()
	testutil.Chdir(t, dir)
	silence(t)
	t.Setenv("GOOSE_PATH_ROOT", t.TempDir())

	writeFile(t, filepath.Join(dir, "agnostic-ai.yaml"), "version: 1\ntargets: [goose]\n")
	writeGoosePlugin(t, dir, "team", `{"hooks":{"PreToolUse":[{"matcher":"Bash","hooks":[
{"type":"command","command":"echo strict","timeout":10,"on_failure":"block"},
{"type":"command","command":"echo plain"},
{"type":"command","command":"echo strict2","timeout":10,"on_failure":"block"}]}]}}`)

	execCLI(t, "import", "goose")

	hooks := readHookSpecs(t, filepath.Join(dir, ".agnostic-ai", "hooks"))
	if len(hooks) != 2 {
		t.Fatalf("expected 2 specs, got %d: %v", len(hooks), keys(hooks))
	}
	for _, body := range hooks {
		switch {
		case strings.Contains(body, "echo strict"):
			for _, want := range []string{"echo strict2", "timeout: 10", "on_failure: block"} {
				if !strings.Contains(body, want) {
					t.Errorf("strict spec missing %q:\n%s", want, body)
				}
			}
		case strings.Contains(body, "echo plain"):
			for _, bad := range []string{"timeout", "on_failure"} {
				if strings.Contains(body, bad) {
					t.Errorf("plain spec inherited %q:\n%s", bad, body)
				}
			}
		default:
			t.Errorf("unexpected spec:\n%s", body)
		}
	}
}

// TestImportGoose_SameCommandDifferentSettingsKeepsBoth: split specs
// must not share a name, or the second overwrites the first.
func TestImportGoose_SameCommandDifferentSettingsKeepsBoth(t *testing.T) {
	dir := t.TempDir()
	testutil.Chdir(t, dir)
	silence(t)
	t.Setenv("GOOSE_PATH_ROOT", t.TempDir())

	writeFile(t, filepath.Join(dir, "agnostic-ai.yaml"), "version: 1\ntargets: [goose]\n")
	writeGoosePlugin(t, dir, "team", `{"hooks":{"PreToolUse":[{"matcher":"Bash","hooks":[
{"type":"command","command":"x","on_failure":"block"},
{"type":"command","command":"x"}]}]}}`)

	execCLI(t, "import", "goose")

	hooks := readHookSpecs(t, filepath.Join(dir, ".agnostic-ai", "hooks"))
	if len(hooks) != 2 {
		t.Fatalf("expected 2 specs, got %d: %v", len(hooks), keys(hooks))
	}
	if !strings.Contains(strings.Join(sortedValues(hooks), "\n"), "on_failure: block") {
		t.Errorf("block was lost:\n%v", hooks)
	}
}

func importWithLog(t *testing.T) string {
	t.Helper()
	var out strings.Builder
	prev := logOut
	logOut = &out
	t.Cleanup(func() { logOut = prev })
	execCLI(t, "import", "goose")
	return out.String()
}

// TestImportGoose_WarnsOnPluginRoot: the emitted plugin has no
// `scripts/` folder, so a written `$PLUGIN_ROOT` or `${PLUGIN_ROOT}`
// command needs a warning naming the configured plugin root. The
// plugin sync writes to, and commands that are not written, stay quiet.
func TestImportGoose_WarnsOnPluginRoot(t *testing.T) {
	dir := t.TempDir()
	testutil.Chdir(t, dir)
	silence(t)
	t.Setenv("GOOSE_PATH_ROOT", t.TempDir())

	writeFile(t, filepath.Join(dir, "agnostic-ai.yaml"),
		"version: 1\ntargets: [goose]\noutputs:\n  goose:\n    hooks-file: .agents/plugins/mine/hooks/hooks.json\n")
	writeGoosePlugin(t, dir, "team", `{"hooks":{"PreToolUse":[{"matcher":"Bash","hooks":[
{"type":"command","command":"${PLUGIN_ROOT}/scripts/a.sh"},
{"type":"command","command":"$PLUGIN_ROOT/scripts/b.sh"},
{"type":"prompt","command":"${PLUGIN_ROOT}/scripts/skipped.sh"}]}]}}`)
	writeGoosePlugin(t, dir, "mine", gooseGuardHooks("${PLUGIN_ROOT}/scripts/own.sh"))

	got := importWithLog(t)

	for _, want := range []string{"a.sh", "b.sh", "into .agents/plugins/mine"} {
		if !strings.Contains(got, want) {
			t.Errorf("warning missing %q:\n%s", want, got)
		}
	}
	for _, bad := range []string{"skipped.sh", "own.sh"} {
		if strings.Contains(got, bad) {
			t.Errorf("unexpected warning for %q:\n%s", bad, got)
		}
	}
}

// TestImportGoose_SplitNamesSurviveSyncMerge: sync merges specs with the
// same event and matcher into one group, so a name must depend on the
// command and its own settings only. Import, sync and import again must
// not grow the spec count.
func TestImportGoose_SplitNamesSurviveSyncMerge(t *testing.T) {
	cases := map[string]func(t *testing.T, dir string){
		"two plugins": func(t *testing.T, dir string) {
			t.Helper()
			writeGoosePlugin(t, dir, "a", `{"hooks":{"PreToolUse":[{"matcher":"Bash","hooks":[{"type":"command","command":"x","timeout":5}]}]}}`)
			writeGoosePlugin(t, dir, "b", `{"hooks":{"PreToolUse":[{"matcher":"Bash","hooks":[{"type":"command","command":"y","timeout":10}]}]}}`)
		},
		"unwritten entry": func(t *testing.T, dir string) {
			t.Helper()
			writeGoosePlugin(t, dir, "a", `{"hooks":{"PreToolUse":[{"matcher":"Bash","hooks":[{"type":"command","command":"x"},{"type":"prompt","command":"p","timeout":5}]}]}}`)
		},
	}
	for name, setup := range cases {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			testutil.Chdir(t, dir)
			silence(t)
			t.Setenv("GOOSE_PATH_ROOT", t.TempDir())
			writeFile(t, filepath.Join(dir, "agnostic-ai.yaml"), "version: 1\ntargets: [goose]\n")
			setup(t, dir)

			execCLI(t, "import", "goose")
			first := len(readHookSpecs(t, filepath.Join(dir, ".agnostic-ai", "hooks")))
			execCLI(t, "sync", "-t", "goose")
			execCLI(t, "import", "goose")
			second := len(readHookSpecs(t, filepath.Join(dir, ".agnostic-ai", "hooks")))
			if first == 0 || second != first {
				t.Errorf("spec count %d, then %d after sync and re-import", first, second)
			}
		})
	}
}
