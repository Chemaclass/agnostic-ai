package adapters

import (
	"io"
	"path/filepath"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/adapters/internal/emit"
	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/spec"
)

var variableProbes = map[string]spec.Entry{
	emit.VarSkillsDir:   {Kind: spec.KindSkill, Name: "probe", Path: "skills/probe/SKILL.md", Body: "b"},
	emit.VarAgentsDir:   {Kind: spec.KindAgent, Name: "probe", Path: "agents/probe.md", Body: "b"},
	emit.VarCommandsDir: {Kind: spec.KindCommand, Name: "probe", Path: "commands/probe.md", Body: "b"},
	emit.VarRulesDir:    {Kind: spec.KindRule, Name: "probe", Path: "rules/probe.md", Body: "b"},
	emit.VarMCPFile:     {Kind: spec.KindMCP, Name: "probe", Meta: map[string]any{"command": "x"}},
}

func TestTargetVarPaths_MatchRealEmission(t *testing.T) {
	cfg := variableProbeConfig()
	for _, target := range Names() {
		for name, want := range emit.VarsFor(cfg, target) {
			checkVariableProbe(t, cfg, target, name, want)
		}
	}
}

func variableProbeConfig() *config.Config {
	// Owning these files keeps each probe rule in its own file.
	return &config.Config{Sync: config.SyncConfig{Unmanaged: []string{"AGENTS.md", "CODEBUDDY.md"}}}
}

func checkVariableProbe(t *testing.T, cfg *config.Config, target, name, want string) {
	t.Helper()
	probe, ok := variableProbes[name]
	if !ok {
		t.Errorf("%s declares an unknown variable %s", target, name)
		return
	}
	if target == "qwen" && name == emit.VarRulesDir {
		// Qwen needs a file pattern to keep the rule out of QWEN.md.
		probe.Meta = map[string]any{"globs": "src/**/*.ts"}
	}
	sess := NewSession(NewNotes(io.Discard))
	sess.StartCapture()
	err := EmitWithProvenance(sess, registry[target], spec.NewBundle([]spec.Entry{probe}), cfg, true)
	files := sess.StopCapture()
	if err != nil {
		t.Errorf("%s/%s: emit failed: %v", target, name, err)
		return
	}
	var paths []string
	for _, file := range files {
		paths = append(paths, file.Path)
	}
	if !writesUnder(paths, name, want) {
		t.Errorf("%s declares %s=%q but emits that kind to %v", target, name, want, paths)
	}
}

// writesUnder reports whether want is where the kind actually landed:
// the containing directory for a *_DIR variable, the file itself for
// MCP_FILE.
func writesUnder(paths []string, name, want string) bool {
	for _, p := range paths {
		if name == emit.VarMCPFile {
			if p == want {
				return true
			}
			continue
		}
		dir := filepath.ToSlash(filepath.Dir(p))
		// A skill folder is <dir>/<name>/SKILL.md, one level deeper.
		if dir == want || strings.HasPrefix(dir+"/", want+"/") {
			return true
		}
	}
	return false
}

var relocatedVariablePaths = map[string]map[string]string{
	"claude":    {emit.VarSkillsDir: "skills", emit.VarAgentsDir: "agents", emit.VarCommandsDir: "commands", emit.VarRulesDir: "rules"},
	"codebuddy": {emit.VarSkillsDir: "skills", emit.VarAgentsDir: "agents", emit.VarCommandsDir: "commands", emit.VarRulesDir: "rules"},
	"grok":      {emit.VarSkillsDir: "skills", emit.VarAgentsDir: "agents", emit.VarCommandsDir: "commands", emit.VarRulesDir: "rules", emit.VarMCPFile: "config.toml"},
	"pi":        {emit.VarSkillsDir: "skills", emit.VarCommandsDir: "prompts", emit.VarMCPFile: "mcp.json"},
}

func TestTargetVarPaths_FollowDirOverride(t *testing.T) {
	for target, relative := range relocatedVariablePaths {
		t.Run(target, func(t *testing.T) {
			const directory = "vendor/native"
			cfg := variableProbeConfig()
			defaults := emit.VarsFor(cfg, target)
			cfg.Outputs = map[string]config.Output{target: {Dir: directory}}
			got := emit.VarsFor(cfg, target)
			if len(got) != len(defaults) || len(got) < len(relative) {
				t.Errorf("got %d variables with dir override, %d by default, want at least %d", len(got), len(defaults), len(relative))
			}
			for name, subpath := range relative {
				want := directory + "/" + subpath
				if got[name] != want {
					t.Errorf("%s resolves to %q, want %q", name, got[name], want)
				}
				checkVariableProbe(t, cfg, target, name, want)
			}
			for name, want := range defaults {
				if _, moves := relative[name]; !moves && got[name] != want {
					t.Errorf("%s resolves to %q with a dir override, want %q", name, got[name], want)
				}
			}
		})
	}
}

func TestTargetVarPaths_CoverEveryRegisteredTarget(t *testing.T) {
	for _, target := range Names() {
		if _, ok := registry[target].(specVariablePathDeclarer); !ok {
			t.Errorf("%s has no spec variable path declaration", target)
		}
	}
}

func TestTargetVarPaths_VibeFollowsConfFile(t *testing.T) {
	const want = "custom/vibe.toml"
	cfg := variableProbeConfig()
	cfg.Outputs = map[string]config.Output{"vibe": {ConfFile: want}}
	if got := emit.VarsFor(cfg, "vibe")[emit.VarMCPFile]; got != want {
		t.Errorf("vibe resolves MCP_FILE to %q, want %q", got, want)
	}
	checkVariableProbe(t, cfg, "vibe", emit.VarMCPFile, want)
}

// perKindDirKey maps a declared *_DIR variable to the
// `outputs.<target>.<key>` field that overrides it.
var perKindDirKey = map[string]func(*config.Output, string){
	emit.VarSkillsDir:   func(o *config.Output, v string) { o.SkillsDir = v },
	emit.VarAgentsDir:   func(o *config.Output, v string) { o.AgentsDir = v },
	emit.VarCommandsDir: func(o *config.Output, v string) { o.CommandsDir = v },
	emit.VarRulesDir:    func(o *config.Output, v string) { o.RulesDir = v },
}

// perTargetDirKey overrides perKindDirKey where a target's native name
// for a directory differs: Copilot calls its rules directory
// `instructions-dir`, so that is the key `{{rules_dir}}` must follow.
var perTargetDirKey = map[string]map[string]func(*config.Output, string){
	"copilot": {emit.VarRulesDir: func(o *config.Output, v string) { o.InstructionsDir = v }},
}

func TestTargetVarPaths_FollowPerKindDirOverride(t *testing.T) {
	for _, target := range Names() {
		for name := range emit.VarsFor(variableProbeConfig(), target) {
			set, ok := perTargetDirKey[target][name]
			if !ok {
				set, ok = perKindDirKey[name]
			}
			if !ok {
				continue
			}
			moved := "custom/" + strings.TrimSuffix(strings.ToLower(name), "_dir")
			var out config.Output
			if _, supportsDir := relocatedVariablePaths[target]; supportsDir {
				out.Dir = "vendor/native"
			}
			set(&out, moved)
			cfg := variableProbeConfig()
			cfg.Outputs = map[string]config.Output{target: out}
			if got := emit.VarsFor(cfg, target)[name]; got != moved {
				t.Errorf("%s: %s resolves to %q under its per-kind override, want %q", target, name, got, moved)
			}
			checkVariableProbe(t, cfg, target, name, moved)
		}
	}
}
