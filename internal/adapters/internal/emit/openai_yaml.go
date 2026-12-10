package emit

import (
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"strings"

	"go.yaml.in/yaml/v3"

	"github.com/chemaclass/agnostic-ai/internal/spec"
)

// OpenAIYAMLKeys are the top-level fields Codex reads from
// `<skill>/agents/openai.yaml`. Only these pass through from x-codex;
// anything else under `x-codex` stays in SKILL.md frontmatter.
var OpenAIYAMLKeys = []string{"interface", "policy", "dependencies"}

// OpenAIYAMLRel is the Codex skill metadata path, relative to the skill
// folder, in the slash form skip predicates receive.
const OpenAIYAMLRel = "agents/openai.yaml"

// OpenAIYAML renders a skill's Codex `agents/openai.yaml` body, or ""
// when Codex needs no file beyond a verbatim copy of the bundled one.
// A bundled openai.yaml is the base, x-codex keys layer over it, and a
// manual-only skill gets `allow_implicit_invocation: false` unless one
// of the two sets it. Codex reads no disable-model-invocation key.
func OpenAIYAML(skill spec.Entry) (string, error) {
	return (*Session)(nil).OpenAIYAML(skill)
}

func (s *Session) OpenAIYAML(skill spec.Entry) (string, error) {
	out, err := s.OpenAIYAMLFields(skill)
	if err != nil || out == nil {
		return "", err
	}
	data, err := yaml.Marshal(out)
	if err != nil {
		return "", err
	}
	return string(data), nil
}

// OpenAIYAMLFields returns the merged openai.yaml document OpenAIYAML
// renders, or nil when there is nothing to render. A bundled file is
// parsed only when the spec has something to merge into it.
func OpenAIYAMLFields(skill spec.Entry) (map[string]any, error) {
	return (*Session)(nil).OpenAIYAMLFields(skill)
}

func (s *Session) OpenAIYAMLFields(skill spec.Entry) (map[string]any, error) {
	if !specSetsOpenAIYAML(skill) {
		return nil, nil
	}
	bundled, err := s.bundledOpenAIYAML(skill)
	if err != nil {
		return nil, err
	}
	out := maps.Clone(bundled)
	if out == nil {
		out = map[string]any{}
	}
	changed := false
	x, _ := skill.Meta["x-codex"].(map[string]any)
	for _, k := range OpenAIYAMLKeys {
		v, ok := x[k]
		if !ok {
			continue
		}
		base, baseIsMap := out[k].(map[string]any)
		over, overIsMap := v.(map[string]any)
		if baseIsMap && overIsMap {
			merged := maps.Clone(base)
			maps.Copy(merged, over)
			v = merged
		}
		out[k] = v
		changed = true
	}
	if manualOnlyForCodex(skill) {
		policy, isMap := out["policy"].(map[string]any)
		_, set := policy["allow_implicit_invocation"].(bool)
		if (isMap || out["policy"] == nil) && !set {
			policy = maps.Clone(policy)
			if policy == nil {
				policy = map[string]any{}
			}
			policy["allow_implicit_invocation"] = false
			out["policy"] = policy
			changed = true
		}
	}
	if !changed {
		return nil, nil
	}
	return out, nil
}

// SkillOpenAIYAMLPolicySet reports whether the skill's openai.yaml, as
// Codex will read it, sets allow_implicit_invocation.
func SkillOpenAIYAMLPolicySet(skill spec.Entry) bool {
	return (*Session)(nil).SkillOpenAIYAMLPolicySet(skill)
}

func (s *Session) SkillOpenAIYAMLPolicySet(skill spec.Entry) bool {
	out, err := s.OpenAIYAMLFields(skill)
	if err != nil {
		return false
	}
	if out == nil {
		out, _ = s.bundledOpenAIYAML(skill)
	}
	policy, _ := out["policy"].(map[string]any)
	_, ok := policy["allow_implicit_invocation"].(bool)
	return ok
}

func specSetsOpenAIYAML(s spec.Entry) bool {
	x, _ := s.Meta["x-codex"].(map[string]any)
	for _, k := range OpenAIYAMLKeys {
		if _, ok := x[k]; ok {
			return true
		}
	}
	return manualOnlyForCodex(s)
}

func manualOnlyForCodex(s spec.Entry) bool {
	manual, _ := DiscardNotes.ResolveMeta(s.Meta, "codex")["disable-model-invocation"].(bool)
	return manual
}

// codexScansSkillFolder reports whether folder sits in `.agents/skills/`,
// the tree Codex scans, or in the codex skills dir the project sets,
// either at the root or under a scope. Other targets may write there too.
func (s *Session) codexScansSkillFolder(folder string) bool {
	parent := filepath.ToSlash(filepath.Dir(folder))
	roots := []string{CodexSkillsRoot}
	if dir := s.codexSkillsDir.Load(); dir != nil {
		roots = append(roots, filepath.ToSlash(filepath.Clean(*dir)))
	}
	for _, root := range roots {
		if parent == root || strings.HasSuffix(parent, "/"+root) {
			return true
		}
	}
	return false
}

// CodexSkillsRoot is the project skills tree Codex scans.
const CodexSkillsRoot = ".agents/skills"

func bundlesOpenAIYAML(s spec.Entry) bool {
	if !FolderBasedSkill(s) {
		return false
	}
	_, err := os.Stat(filepath.Join(s.SkillAssetDir(), filepath.FromSlash(OpenAIYAMLRel)))
	return err == nil
}

func (s *Session) bundledOpenAIYAML(skill spec.Entry) (map[string]any, error) {
	if !FolderBasedSkill(skill) {
		return nil, nil
	}
	path := filepath.Join(skill.SkillAssetDir(), filepath.FromSlash(OpenAIYAMLRel))
	data, err := skill.ReadAssetWithAccess(path, s.ProjectFileAccess())
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var doc map[string]any
	if err := yaml.Unmarshal(data, &doc); err != nil {
		return nil, fmt.Errorf("%s: cannot merge x-codex or disable-model-invocation into it, it must be a YAML mapping: %w", path, err)
	}
	return doc, nil
}
