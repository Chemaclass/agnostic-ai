package importer

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/adapters"
	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/spec"
	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

// The field sets decide whether import treats a missing key as a gap the
// native format cannot hold or as a deletion, so they have to match what
// the adapters actually write. Each case renders a spec declaring every
// portable key and compares the emitted frontmatter against the table:
// an adapter that grows or loses a field fails here instead of silently
// changing what import preserves.
func TestSpecFields_MatchWhatSyncEmits(t *testing.T) {
	const skillSpec = "---\nname: probe\ndescription: d\nargument-hint: \"[x]\"\nallowed-tools: Read\nlicense: MIT\n---\n\nbody\n"
	const agentSpec = "---\nname: rev\ndescription: d\ntools: [Read]\nmodel: sonnet\neffort: high\nmemory: project\ncolor: blue\n---\n\nbody\n"

	cases := []struct {
		target  string
		kind    string
		spec    string
		emitted string
		fields  specFields
	}{
		{"pi", "skills", skillSpec, ".pi/skills/probe/SKILL.md", piSkillFields},
		{"copilot", "skills", strings.Replace(skillSpec, "license: MIT", "license: MIT\ndisable-model-invocation: true", 1), ".github/skills/probe/SKILL.md", copilotSkillFields},
		{"opencode", "skills", strings.Replace(skillSpec, "license: MIT", "license: MIT\ndisable-model-invocation: true\nmetadata: {owner: team}", 1), ".opencode/skills/probe/SKILL.md", opencodeSkillFields},
		{"kiro", "skills", skillSpec, ".kiro/skills/probe/SKILL.md", defaultSkillFields},
		{"zed", "skills", skillSpec, ".agents/skills/probe/SKILL.md", defaultSkillFields},
		{"cursor", "skills", skillSpec, ".cursor/skills/probe/SKILL.md", cursorSkillFields},
		{"cursor", "agents", agentSpec, ".cursor/agents/rev.md", cursorAgentFields},
		{"copilot", "agents", agentSpec, ".github/agents/rev.agent.md", copilotAgentFields},
		{"cline", "agents", agentSpec, ".cline/agents/rev.yml", clineAgentFields},
		{"kiro", "agents", agentSpec, ".kiro/agents/rev.md", kiroAgentFields},
		{"qoder", "agents", agentSpec, ".qoder/agents/rev.md", qoderAgentFields},
		{"augment", "agents", agentSpec, ".augment/agents/rev.md", augmentAgentFields},
		{"trae", "agents", agentSpec, ".trae/agents/rev.md", traeAgentFields},
		{"goose", "agents", agentSpec, ".agents/agents/rev.md", gooseAgentFields},
		{"windsurf", "agents", agentSpec, ".devin/agents/rev.md", windsurfAgentFields},
		{"factory", "agents", agentSpec, ".factory/droids/rev.md", factoryAgentFields},
		{"antigravity", "agents", agentSpec, ".agents/agents/rev/agent.md", antigravityAgentFields},
	}
	for _, c := range cases {
		t.Run(c.target+"/"+c.kind, func(t *testing.T) {
			dir := t.TempDir()
			testutil.Chdir(t, dir)
			silence(t)
			writeFile(t, "agnostic-ai.yaml", "version: 1\ntargets: ["+c.target+"]\n")
			if c.kind == "skills" {
				writeFile(t, ".agnostic-ai/skills/probe/SKILL.md", c.spec)
			} else {
				writeFile(t, ".agnostic-ai/agents/rev.md", c.spec)
			}

			data := renderedTargetFile(t, c.target, c.emitted)
			for _, key := range emittedFrontmatterKeys(t, data) {
				if !c.fields.expresses(key) && !c.fields.scopedNative[key] {
					t.Errorf("%s writes %q but the field set calls it unexpressible, so import would restore a deleted value", c.emitted, key)
				}
			}
		})
	}
}

// emittedFrontmatterKeys returns the top-level frontmatter keys of an
// emitted markdown file.
func emittedFrontmatterKeys(t *testing.T, data []byte) []string {
	t.Helper()
	yamlBytes, _, _, ok := spec.SplitRawFrontmatter(data)
	if !ok {
		return nil
	}
	var keys []string
	for _, line := range strings.Split(string(yamlBytes), "\n") {
		if line == "" || strings.HasPrefix(line, " ") || strings.HasPrefix(line, "-") || strings.HasPrefix(line, "#") {
			continue
		}
		key, _, found := strings.Cut(line, ":")
		if found {
			keys = append(keys, strings.TrimSpace(key))
		}
	}
	slices.Sort(keys)
	return keys
}

// renderedTargetFile renders the project in the working folder through
// one adapter, the render sync runs, and returns the bytes it emits at
// path.
func renderedTargetFile(t *testing.T, target, path string) []byte {
	t.Helper()
	cfg, err := config.Load(".")
	if err != nil {
		t.Fatalf("load config: %v", err)
	}
	b, err := spec.LoadLayered([]spec.Layer{{
		Name: spec.ProjectLayerName, Root: ".", Sources: cfg.Sources, IncludeRoot: ".",
		ReadRoot: ".", LinkedSources: true, RepoRoot: ".",
	}})
	if err != nil {
		t.Fatalf("load specs: %v", err)
	}
	adapter, ok := adapters.Get(target)
	if !ok {
		t.Fatalf("no adapter for %q", target)
	}
	sess := adapters.NewSession(adapters.DiscardNotes)
	sess.StartCapture()
	err = adapters.EmitWithProvenance(sess, adapter, b, cfg, false)
	files := sess.StopCapture()
	if err != nil {
		t.Fatalf("render %s: %v", target, err)
	}
	for _, f := range files {
		if filepath.ToSlash(filepath.Clean(f.Path)) == path {
			return []byte(f.Content)
		}
	}
	t.Fatalf("%s rendered no %s", target, path)
	return nil
}
