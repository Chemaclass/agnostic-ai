package emit

import (
	"fmt"
	"maps"
	"path/filepath"
	"slices"
	"strings"

	"github.com/chemaclass/agnostic-ai/internal/spec"
)

// SkillMarkdown renders the standard Agent Skills SKILL.md body: `name`,
// `description`, and `license` frontmatter (description resolved through the
// per-target meta, falling back to the skill name), arbitrary
// `x-<target>` keys passed through, then the trimmed body. Extra
// exclude keys suppress custom-meta passthrough for fields the adapter
// routes elsewhere (e.g. codex's agents/openai.yaml keys).
//
// Adapters using this shared SKILL.md format render through this
// function: targets that emit into one tree (codex, amp, zed at
// `.agents/skills/`) rely on byte-identical output to dedupe, and
// `sync.shared-skills` links folders across trees only when the
// rendered bytes match.
func SkillMarkdown(s spec.Entry, target string, exclude ...string) string {
	return (*Notes)(nil).SkillMarkdown(s, target, exclude...)
}

func (notes *Notes) SkillMarkdown(s spec.Entry, target string, exclude ...string) string {
	return notes.skillMarkdownWith(s, target, SkillMarkdownOptions{
		Fields: []string{"license"}, ExcludeCustom: exclude,
	})
}

type SkillMarkdownOptions struct {
	Fields            []string
	EditFields        func(map[string]any)
	ExcludeCustom     []string
	KeepNativeModel   bool
	OnlyNamedFields   bool
	KeepEmptyBodyLine bool
}

// SkillMarkdownWith renders the named fields in order after name and description.
func SkillMarkdownWith(s spec.Entry, target string, options SkillMarkdownOptions) string {
	return (*Notes)(nil).skillMarkdownWith(s, target, options)
}

func (notes *Notes) skillMarkdownWith(s spec.Entry, target string, options SkillMarkdownOptions) string {
	resolved := notes.ResolveMeta(s.Meta, target)
	if options.EditFields != nil {
		options.EditFields(resolved)
	}
	desc, _ := resolved["description"].(string)
	if desc == "" {
		desc = s.Name
	}
	meta := map[string]any{
		"name":        s.Name,
		"description": desc,
	}
	keys := []string{"name", "description"}
	for _, key := range options.Fields {
		if value, ok := resolved[key]; ok {
			meta[key] = value
			keys = append(keys, key)
		}
	}
	if !options.OnlyNamedFields {
		exclude := slices.Concat(keys, []string{"effort"}, options.ExcludeCustom)
		if !options.KeepNativeModel {
			exclude = append(exclude, "model")
		}
		MergeCustomTargetMeta(meta, &keys, s.Meta, target, exclude...)
	}
	front := FrontmatterOrdered(meta, keys)
	body := strings.TrimSpace(s.Body)
	if body == "" && !options.KeepEmptyBodyLine {
		return front + "\n"
	}
	return front + "\n" + body + "\n"
}

// WriteSkillFolder writes standard Agent Skills Markdown and its sibling assets.
func (s *Session) WriteSkillFolder(sk spec.Entry, target, skillsDir string, dryRun bool) error {
	return s.WriteSkillFolderWith(sk, skillsDir, s.Notes().SkillMarkdown(sk, target), dryRun)
}

// WriteSkillFolderWith writes rendered Markdown and its assets into the skill folder.
func (s *Session) WriteSkillFolderWith(sk spec.Entry, skillsDir, markdown string, dryRun bool) error {
	return s.WriteSkillFolderFiles(sk, skillsDir, markdown, dryRun, SkillFolderOptions{})
}

type SkillFolderOptions struct {
	SkipAsset func(string) bool
	Sidecars  func() (map[string]string, error)
}

func (s *Session) WriteSkillFolderFiles(sk spec.Entry, skillsDir, markdown string, dryRun bool, options SkillFolderOptions) error {
	folder := filepath.Join(skillsDir, sk.Name)
	path := filepath.Join(folder, "SKILL.md")
	if err := s.WriteEntryFile(path, WithHeader(markdown, FormatMarkdown), dryRun, sk); err != nil {
		return err
	}
	var sidecars map[string]string
	if options.Sidecars != nil {
		var err error
		sidecars, err = options.Sidecars()
		if err != nil {
			return err
		}
	}
	skip := func(rel string) bool {
		_, rendered := sidecars[filepath.FromSlash(rel)]
		return SkipSKILLMd(rel) || rendered || options.SkipAsset != nil && options.SkipAsset(rel)
	}
	if err := s.PropagateSkillAssets(sk, folder, skip, dryRun); err != nil {
		return err
	}
	for _, rel := range slices.Sorted(maps.Keys(sidecars)) {
		if err := s.WriteFile(filepath.Join(folder, rel), sidecars[rel], dryRun); err != nil {
			return err
		}
	}
	return nil
}

// WriteSkillFolders writes the standard Agent Skills folder layout for
// every skill into skillsDir. It is the multi-skill form of
// WriteSkillFolder, shared by the adapters that emit skills through the
// native folder layout with no per-target customization.
func (s *Session) WriteSkillFolders(skills []spec.Entry, target, skillsDir string, dryRun bool) error {
	for _, sk := range skills {
		if err := s.WriteSkillFolder(sk, target, skillsDir, dryRun); err != nil {
			return err
		}
	}
	return nil
}

// ScopedSkillsDir places a target's native skills directory below the
// canonical source scope. A skill at `skills/backend/review/SKILL.md`
// therefore reaches `backend/<native-skills-dir>/review/SKILL.md`.
func ScopedSkillsDir(scope, skillsDir string) (string, error) {
	if scope == "" {
		return skillsDir, nil
	}
	dir := filepath.Join(filepath.FromSlash(scope), skillsDir)
	if err := CheckScopePath(dir); err != nil {
		return "", err
	}
	return dir, nil
}

// WriteScopedSkillFolders writes every skill into the native skills tree
// rooted at its canonical scope.
func (s *Session) WriteScopedSkillFolders(skills []spec.Entry, target, skillsDir string, dryRun bool) error {
	return s.WriteScopedSkillFoldersWith(skills, skillsDir, dryRun, func(skill spec.Entry) string {
		return s.Notes().SkillMarkdown(skill, target)
	})
}

func (s *Session) WriteScopedSkillFoldersWith(skills []spec.Entry, skillsDir string, dryRun bool, render func(spec.Entry) string) error {
	for _, skill := range skills {
		dir, err := ScopedSkillsDir(skill.Scope, skillsDir)
		if err != nil {
			return err
		}
		if err := s.WriteSkillFolderWith(skill, dir, render(skill), dryRun); err != nil {
			return err
		}
	}
	return nil
}

type SkillFieldCoverage struct {
	AllowedTools     func(spec.Entry) (mapped, skipped []string)
	Markdown         func(spec.Entry) string
	AdditionalFields func(spec.Entry) map[string]any
	Handled          []string
	Shared           bool
}

func (notes *Notes) NoteDroppedSkillFields(target string, skills []spec.Entry, coverage ...SkillFieldCoverage) {
	notes.noteDroppedSkillFields(nil, target, skills, coverage...)
}

func (notes *Notes) noteDroppedSkillFields(sess *Session, target string, skills []spec.Entry, coverage ...SkillFieldCoverage) {
	if notes.skipsCoverage() {
		return
	}
	var fields SkillFieldCoverage
	if len(coverage) > 0 {
		fields = coverage[0]
	}
	render := fields.Markdown
	if render == nil {
		render = func(skill spec.Entry) string { return notes.SkillMarkdown(skill, target) }
	}
	dropped := map[string]int{}
	for _, skill := range skills {
		emitted, err := spec.ParseMarkdownBytes(spec.KindSkill, []byte(render(skill)))
		if err != nil {
			continue
		}
		var additional map[string]any
		if fields.AdditionalFields != nil {
			additional = fields.AdditionalFields(skill)
		}
		for field, value := range notes.ResolveMeta(skill.Meta, target) {
			if field == "allowed-tools" && fields.AllowedTools != nil {
				if _, skipped := fields.AllowedTools(skill); len(skipped) > 0 {
					notes.Project(fmt.Sprintf("%s: skill %s: allowed-tools skips %s because no equivalent pre-approval is known; use x-%s.allowed-tools for native names", target, skill.Name, strings.Join(skipped, ", "), target))
				}
				continue
			}
			if field == "name" || field == "description" || slices.Contains(fields.Handled, field) || value == nil {
				continue
			}
			if text, ok := value.(string); ok && text == "" {
				continue
			}
			if _, kept := emitted.Meta[field]; kept {
				continue
			}
			if _, kept := additional[field]; kept {
				continue
			}
			if target == "codex" {
				custom, _ := skill.Meta[XPrefix+target].(map[string]any)
				if _, sidecar := custom[field]; sidecar && slices.Contains(OpenAIYAMLKeys, field) {
					continue
				}
				if field == "disable-model-invocation" && sess.SkillOpenAIYAMLPolicySet(skill) {
					continue
				}
			}
			dropped[field]++
		}
	}
	keys := slices.Sorted(maps.Keys(dropped))
	for _, field := range keys {
		reason := "the skill file has no " + field + " field"
		if own, ok := droppedSkillFieldReasons[target][field]; ok {
			reason = own
		}
		notes.noteFieldNoOp(target, spec.KindSkill, field, dropped[field], reason, fields.Shared)
	}
}

func NoteDroppedSkillFields(target string, skills []spec.Entry, coverage ...SkillFieldCoverage) {
	(*Notes)(nil).NoteDroppedSkillFields(target, skills, coverage...)
}

// A shared skills directory uses the common frontmatter even when the
// target's dedicated file has a field for the portable setting.
var droppedSkillFieldReasons = map[string]map[string]string{
	"copilot": {"allowed-tools": "the shared skills folder omits portable pre-approvals; give Copilot its own skills folder for mapped tools or x-copilot.allowed-tools"},
}
