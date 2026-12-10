package cli

import (
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"

	"github.com/BurntSushi/toml"
	"go.yaml.in/yaml/v3"

	"github.com/chemaclass/agnostic-ai/internal/adapters"
	"github.com/chemaclass/agnostic-ai/internal/adapters/claudehooks"
	"github.com/chemaclass/agnostic-ai/internal/adapters/codex"
	"github.com/chemaclass/agnostic-ai/internal/adapters/header"
	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/projectfs"
	"github.com/chemaclass/agnostic-ai/internal/spec"
)

// Codex stores custom agents under `.codex/agents/`. agnostic-ai used
// `.agents/agents/` before v0.26; both are scanned so an upgrade picks up
// either location, with the native file winning when both exist.
var codexAgentDirs = []string{".codex/agents", ".agents/agents"}

const (
	codexDir        = ".codex"
	codexConfigTOML = ".codex/config.toml"
)

// codexSkillsDirs lists every per-skill folder the importer scans.
// `.agents/skills/` is Codex CLI's native lookup path; `.codex/skills/`
// is the v0.26..v0.42 agnostic-ai default that Codex never scanned.
// Both are read so an upgrade picks up either location. The native path
// comes first so a skill present in both prefers the file Codex reads.
var codexSkillsDirs = []string{".agents/skills", ".codex/skills"}

// importCodexAgents reads every `<root>/<dir>/*.toml` agent file (where
// <dir> is one of `.codex/agents/` or `.agents/agents/`) and writes one
// `.md` per agent to dstDir. Frontmatter captures `name`, `description`,
// `model`, and codex-specific `x-codex.*` keys; the body comes from
// `developer_instructions`.
func importCodexAgents(root, dstDir string) (int, error) {
	return importer{}.importCodexAgents(root, dstDir)
}

func (im importer) importCodexAgents(root, dstDir string) (int, error) {
	count := 0
	seen := map[string]bool{}
	claudePresent := claudeTreeExists(root)
	tiers := importModelTiers(root)
	for _, sub := range codexAgentDirs {
		dir := filepath.Join(root, sub)
		entries, err := os.ReadDir(dir)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return count, fmt.Errorf("read %s: %w", dir, err)
		}
		for _, e := range entries {
			if e.IsDir() || !strings.HasSuffix(e.Name(), ".toml") {
				continue
			}
			path := filepath.Join(dir, e.Name())
			doc, err := im.readCodexAgentTOML(path)
			if err != nil {
				return count, err
			}
			tomlName := strings.TrimSuffix(e.Name(), ".toml")
			if n, _ := doc["name"].(string); n != "" && spec.ValidateName(spec.KindAgent, n) == nil {
				tomlName = n
			}
			// Canonicalise filename to dash-case so claude-imported
			// `changelog-keeper.md` and codex-imported
			// `changelog_keeper` resolve to the same spec on disk.
			// The original underscore form is preserved verbatim in
			// the frontmatter's `name:` field so codex emit keeps the
			// TOML `name = "changelog_keeper"` value Codex expects.
			canonical := canonicalSpecSlug(tomlName)
			if seen[canonical] {
				continue
			}
			seen[canonical] = true

			scope := ""
			if claudePresent && !claudeHasAgent(root, canonical) {
				scope = "codex"
			}
			wrote, err := im.mergeOrWriteCodexAgentSpec(dstDir, canonical, tomlName, doc, scope, tiers)
			if err != nil {
				return count, err
			}
			if wrote {
				count++
			}
		}
	}
	return count, nil
}

// canonicalSpecSlug returns name with `_` rewritten to `-` and the
// result lowercased. Used to dedupe filenames between tools that pick
// different separator conventions (claude uses dashes, codex uses
// underscores).
func canonicalSpecSlug(name string) string {
	return strings.ToLower(strings.ReplaceAll(name, "_", "-"))
}

func (im importer) readCodexAgentTOML(path string) (map[string]any, error) {
	doc := map[string]any{}
	data, err := im.readRegular(path)
	if projectfs.NamesFile(err) {
		return nil, projectfs.ReadError(path, err)
	}
	if err != nil {
		return nil, fmt.Errorf("parse %s: %w", path, err)
	}
	if _, err := toml.Decode(string(data), &doc); err != nil {
		return nil, fmt.Errorf("parse %s: %w", path, err)
	}
	return doc, nil
}

// codexAgentTopLevel are the keys the codex emitter writes at the TOML
// root that map to frontmatter top-level slots on round-trip. Everything
// else gets carried under `x-codex` so unknown / future Codex keys pass
// through without data loss.
var codexAgentTopLevel = map[string]bool{
	"name":                   true,
	"description":            true,
	"model":                  true,
	"developer_instructions": true,
}

// mergeOrWriteCodexAgentSpec writes a codex agent spec at
// `<dstDir>/<canonical>.md`. When a claude-imported file already lives
// at that path the codex-specific keys (`x-codex.*` and any missing
// top-level fields) are layered into it without overwriting the body or
// the existing `name:` slug. Returns (wrote, err) where `wrote` is true
// for both fresh writes and merges so the caller still counts the spec.
//
// Filename canonicalisation collapses claude's dashed convention and
// codex's underscored convention onto the same on-disk file so a
// project that imports both tools no longer carries duplicate specs
// (changelog-keeper.md + changelog_keeper.md). When the codex `name`
// differs from the canonical slug it lands under `x-codex.name` so the
// codex emitter still produces TOML with the runtime-expected
// underscored identifier.
func (im importer) mergeOrWriteCodexAgentSpec(dstDir, canonical, codexName string, doc map[string]any, scope string, tiers map[string]config.ModelTier) (bool, error) {
	path := filepath.Join(dstDir, canonical+".md")
	existing, err := im.readRegular(path)
	if errors.Is(err, fs.ErrNotExist) {
		return true, im.writeCodexAgentSpec(path, canonical, codexName, doc, scope)
	}
	if err != nil {
		return false, fmt.Errorf("read %s: %w", path, err)
	}
	merged, err := mergeCodexAgentIntoExisting(string(existing), path, codexName, doc, tiers)
	if err != nil {
		return false, err
	}
	if err := withImportMerge(func() error { return im.importWriteFile(path, []byte(merged), 0o644) }); err != nil {
		return false, fmt.Errorf("write %s: %w", path, err)
	}
	return true, nil
}

// writeCodexAgentSpec renders a codex agent TOML as a fresh
// agnostic-ai spec under path. Known top-level keys map directly into
// the frontmatter; every other key lands under `x-codex`. `name:` uses
// the canonical (dash) slug so the on-disk filename and frontmatter
// stay aligned; when the codex runtime name differs it is preserved
// under `x-codex.name`.
func (im importer) writeCodexAgentSpec(path, canonical, codexName string, doc map[string]any, scope string) error {
	body, _ := doc["developer_instructions"].(string)
	body = strings.TrimRight(body, "\n")

	fm := map[string]any{"name": canonical}
	if d, _ := doc["description"].(string); d != "" {
		fm["description"] = d
	}
	if m, _ := doc["model"].(string); m != "" {
		fm["model"] = targetModel("codex", m)
	}
	if scope != "" {
		fm["target"] = scope
	}
	xcodex := map[string]any{}
	for key, val := range doc {
		if codexAgentTopLevel[key] {
			continue
		}
		xcodex[key] = val
	}
	if codexName != "" && codexName != canonical {
		xcodex["name"] = codexName
	}
	if len(xcodex) > 0 {
		fm["x-codex"] = xcodex
	}

	raw, err := marshalAgentFrontmatter(fm)
	if err != nil {
		return fmt.Errorf("marshal %s: %w", canonical, err)
	}
	out := "---\n" + string(raw) + "---\n\n" + body + "\n"

	if err := im.importWriteFile(path, []byte(out), 0o644); err != nil {
		return fmt.Errorf("write %s: %w", path, err)
	}
	return nil
}

// mergeCodexAgentIntoExisting parses an already-imported agent spec
// (claude origin) and layers codex-specific frontmatter on top without
// disturbing the body or existing top-level keys. The Codex model goes
// through reconcileImportedModel, as every importer's does. Other
// top-level keys with divergent values across the two tools land under
// `x-codex.<key>` so each target emit reproduces its source-of-truth
// value (#304). Claude's richer body survives via mergeAgentBody. A Codex
// model and effort that equal what the spec's tier gives Codex are the
// tier's, so they add nothing.
func mergeCodexAgentIntoExisting(existing, path, codexName string, doc map[string]any, tiers map[string]config.ModelTier) (string, error) {
	data := []byte(existing)
	front, _, closing, ok := spec.SplitRawFrontmatter(data)
	if !ok || hasMarkdownOpeningBlock(spec.KindAgent, data) {
		return existing, nil
	}
	fm := map[string]any{}
	if err := yaml.Unmarshal(trimLeadingMarkdownLineBreak(front), &fm); err != nil {
		return "", fmt.Errorf("parse existing frontmatter: %w", err)
	}
	if fm == nil {
		return existing, nil
	}
	if _, has := fm["description"]; !has {
		if d, _ := doc["description"].(string); d != "" {
			fm["description"] = d
		}
	}
	xcodex, _ := fm["x-codex"].(map[string]any)
	if xcodex == nil {
		xcodex = map[string]any{}
	}
	// Top-level frontmatter keys that codex also emits at the TOML root:
	// when the codex value diverges (or is absent while claude has one),
	// record the codex view under `x-codex.<key>` so ResolveMeta(codex)
	// reproduces the codex source-of-truth.
	mergeDivergentMetaKey(fm, xcodex, doc, "description")
	tierModel, tierEffort, named := tierModelFor(fm, tiers, "codex")
	codexModel, _ := doc["model"].(string)
	marker, scoped := xcodex["model"]
	reconcileModel := false
	switch {
	case named && codexModel == tierModel:
		doc = maps.Clone(doc)
		delete(doc, "model")
		if sameScalar(doc["model_reasoning_effort"], tierEffort) {
			delete(doc, "model_reasoning_effort")
		}
	// `x-codex.model` already says what Codex gets; a delete marker stays
	// until the TOML shows a model again.
	case scoped && (marker != nil || codexModel == ""):
	default:
		reconcileModel = true
		delete(xcodex, "model")
		if codexModel == "" {
			delete(fm, "model")
		} else {
			fm["model"] = codexModel
		}
	}
	for key, val := range doc {
		if codexAgentTopLevel[key] {
			continue
		}
		if _, present := xcodex[key]; !present {
			xcodex[key] = val
		}
	}
	if codexName != "" {
		if canonical, _ := fm["name"].(string); codexName != canonical {
			if _, present := xcodex["name"]; !present {
				xcodex["name"] = codexName
			}
		}
	}
	if len(xcodex) > 0 {
		fm["x-codex"] = xcodex
	} else {
		delete(fm, "x-codex")
	}
	raw, err := marshalAgentFrontmatter(fm)
	if err != nil {
		return "", fmt.Errorf("re-marshal frontmatter: %w", err)
	}
	if reconcileModel {
		staged := []byte("---\n" + string(raw) + "---\n")
		reconciled, err := reconcileImportedModel(data, staged, path, true)
		if err != nil {
			return "", fmt.Errorf("merge %s: %w", path, err)
		}
		// Re-marshal so the model keeps its place and layout in the spec.
		front, _, _, _ = spec.SplitRawFrontmatter(reconciled)
		fm = map[string]any{}
		if err := yaml.Unmarshal(trimLeadingMarkdownLineBreak(front), &fm); err != nil {
			return "", fmt.Errorf("parse reconciled frontmatter: %w", err)
		}
		if raw, err = marshalAgentFrontmatter(fm); err != nil {
			return "", fmt.Errorf("re-marshal frontmatter: %w", err)
		}
	}
	out := rewriteSpecFrontmatter(data, func(string) string { return strings.TrimSuffix(string(raw), "\n") })
	claudeBody := codexMergePortableBody(closing)
	codexBody, _ := doc["developer_instructions"].(string)
	return string(rewriteCodexMergeBody(out, claudeBody, mergeAgentBody(claudeBody, codexBody))), nil
}

// mergeDivergentMetaKey records a per-target override for key when the
// codex doc value differs from the claude frontmatter value. Used by
// the codex merger to keep both tools' divergent frontmatter intact.
//
//   - codex absent, claude present: x-codex[key] = nil (deletion marker)
//   - codex present, claude absent: claude takes the codex value (no
//     divergence to record — it's just the only source).
//   - codex present and != claude: x-codex[key] = codex value.
//   - equal values: nothing to record.
func mergeDivergentMetaKey(fm, xcodex, doc map[string]any, key string) {
	claudeVal, hasClaude := fm[key]
	docVal, hasDoc := doc[key]
	if hasDoc {
		if s, ok := docVal.(string); ok && s == "" {
			hasDoc = false
		}
	}
	if !hasDoc && hasClaude {
		// Mark the key as deleted-for-codex so emit drops it.
		if _, present := xcodex[key]; !present {
			xcodex[key] = nil
		}
		return
	}
	if !hasDoc {
		return
	}
	if !hasClaude {
		fm[key] = docVal
		return
	}
	if !equalScalar(claudeVal, docVal) {
		if _, present := xcodex[key]; !present {
			xcodex[key] = docVal
		}
	}
}

// equalScalar compares two scalar `any` values without bringing in
// reflect.DeepEqual for the hot import path. Handles the string / bool
// / numeric shapes the codex merger walks.
func equalScalar(a, b any) bool {
	switch av := a.(type) {
	case string:
		bv, ok := b.(string)
		return ok && av == bv
	case bool:
		bv, ok := b.(bool)
		return ok && av == bv
	case int:
		bv, ok := b.(int)
		return ok && av == bv
	case int64:
		bv, ok := b.(int64)
		return ok && av == bv
	case float64:
		bv, ok := b.(float64)
		return ok && av == bv
	}
	return false
}

// agentFrontmatterOrder is the canonical claude-conventional key order
// for an imported agent spec frontmatter. Keys missing from this list
// land between the known scalars and `x-codex`, sorted alphabetically
// for stability; `x-codex` always trails so the tool-specific subtree
// stays out of the eye-line when reading the file.
var agentFrontmatterOrder = []string{
	"name",
	"description",
	"model",
	"target",
	"allowed_tools",
	"argument-hint",
	"disable-model-invocation",
}

// marshalAgentFrontmatter renders fm as YAML with claude-conventional
// key order so the captured spec matches the format Claude's own
// `.claude/agents/*.md` files use. yaml.Marshal on a map sorts
// alphabetically, which mangles round-tripped hand-authored agents on
// every sync.
func marshalAgentFrontmatter(fm map[string]any) ([]byte, error) {
	root := &yaml.Node{Kind: yaml.MappingNode}
	seen := map[string]bool{}
	add := func(key string) error {
		val, ok := fm[key]
		if !ok {
			return nil
		}
		seen[key] = true
		keyNode := &yaml.Node{Kind: yaml.ScalarNode, Value: key}
		valNode := &yaml.Node{}
		if err := valNode.Encode(val); err != nil {
			return err
		}
		root.Content = append(root.Content, keyNode, valNode)
		return nil
	}
	for _, k := range agentFrontmatterOrder {
		if err := add(k); err != nil {
			return nil, err
		}
	}
	// Append remaining keys (other than x-codex) in alphabetical order
	// so unknown fields stay deterministic.
	var rest []string
	for k := range fm {
		if seen[k] || k == "x-codex" {
			continue
		}
		rest = append(rest, k)
	}
	slices.Sort(rest)
	for _, k := range rest {
		if err := add(k); err != nil {
			return nil, err
		}
	}
	if err := add("x-codex"); err != nil {
		return nil, err
	}
	return yaml.Marshal(root)
}

// splitCodexAgentFrontmatter returns the YAML between the first two `---`
// delimiters and the markdown body following them. Returns (_, _,
// false) when the input does not open with a frontmatter block.
func splitCodexAgentFrontmatter(doc string) (string, string, bool) {
	if !strings.HasPrefix(doc, "---\n") {
		return "", "", false
	}
	rest := doc[len("---\n"):]
	before, after, ok := strings.Cut(rest, "\n---")
	if !ok {
		return "", "", false
	}
	front := before
	body := after
	body = strings.TrimPrefix(body, "\n")
	body = strings.TrimPrefix(body, "\n")
	return front, body, true
}

func importCodexSkills(root, dstDir string) (int, error) {
	return importer{}.importCodexSkills(root, dstDir)
}

func (im importer) importCodexSkills(root, dstDir string) (int, error) {
	count := 0
	seen := map[string]bool{}
	claudePresent := claudeTreeExists(root)
	locations, err := findScopedSkillDirs(root, codexSkillsDirs[0])
	if err != nil {
		return 0, err
	}
	locations = append(locations, scopedSkillDir{path: filepath.Join(root, codexSkillsDirs[1])})
	rootScopeFirst(locations)
	folders := skillFolderClaims{}
	flat := map[string]map[string]string{}
	for _, location := range locations {
		srcDir := location.path
		entries, err := os.ReadDir(srcDir)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return count, fmt.Errorf("read %s: %w", srcDir, err)
		}
		for _, e := range entries {
			identity := filepath.ToSlash(filepath.Join(location.scope, e.Name()))
			if seen[identity] {
				continue
			}
			skillSrc, ok := im.skillFolderSource(root, srcDir, dstDir, e)
			if !ok {
				continue
			}
			skip, err := skipAppliedPackSkill(filepath.Join(srcDir, e.Name()))
			if err != nil {
				return count, err
			}
			if skip {
				continue
			}
			skillMDPath := filepath.Join(skillSrc, "SKILL.md")
			skillMD, err := im.readRegular(skillMDPath)
			if errors.Is(err, fs.ErrNotExist) {
				continue
			} else if projectfs.NamesFile(err) {
				return count, projectfs.ReadError(skillMDPath, err)
			} else if err != nil {
				return count, fmt.Errorf("read skill %s: %w", e.Name(), err)
			}
			if adapters.WrittenFromCommand(string(skillMD)) {
				continue
			}
			skillDir := filepath.Join(dstDir, filepath.FromSlash(location.scope))
			if _, found := flat[location.scope]; !found {
				flat[location.scope] = im.flatSkillPaths(skillDir, location.scope)
			}
			skillPath := skillImportPath(skillDir, e.Name(), flat[location.scope])
			if !folders.claim(root, filepath.Join(srcDir, e.Name()), skillSrc, skillPath, location.scope) {
				continue
			}
			seen[identity] = true
			if filepath.Base(skillPath) != "SKILL.md" {
				if err := im.copyDirTreeWith(skillSrc, skillPath, quoteCodexSkillHash, defaultSkillFields); err != nil {
					return count, fmt.Errorf("copy skill %s: %w", e.Name(), err)
				}
				count++
				continue
			}
			skillDst := filepath.Dir(skillPath)
			merged := dirExists(skillDst)
			if merged {
				if err := withImportMerge(func() error { return im.mergeCodexSkillIntoExisting(skillSrc, skillDst) }); err != nil {
					return count, fmt.Errorf("merge skill %s: %w", e.Name(), err)
				}
			} else if err := im.copyDirTree(skillSrc, skillPath); err != nil {
				return count, fmt.Errorf("copy skill %s: %w", e.Name(), err)
			}
			if !merged {
				// Codex CLI tolerates unquoted '#' in plain scalar
				// frontmatter values; strict YAML treats it as a comment
				// and truncates. Quote those scalars in the imported
				// SKILL.md so a downstream sync survives the round-trip
				// (#317).
				if err := im.quoteHashInSkillFrontmatter(skillPath); err != nil {
					return count, fmt.Errorf("quote-hash skill %s: %w", e.Name(), err)
				}
			}
			// Auto-scope `target: codex` only when this is a fresh
			// import (no claude sibling on disk and no claude-merged
			// SKILL.md already at the destination).
			if !merged && claudePresent && !claudeHasSkill(root, e.Name()) {
				if err := im.injectTargetInSkillMD(skillPath, "codex"); err != nil {
					return count, fmt.Errorf("scope skill %s: %w", e.Name(), err)
				}
			}
			count++
		}
	}
	return count, folders.recordWorkspaces(im.files)
}

func quoteCodexSkillHash(data []byte) ([]byte, error) {
	front, body, _, ok := spec.SplitRawFrontmatter(data)
	if !ok {
		return data, nil
	}
	quoted := quoteHashInPlainScalars(string(front))
	if string(front) == quoted {
		return data, nil
	}
	return []byte("---\n" + strings.TrimRight(quoted, "\n") + "\n---\n" + string(body)), nil
}

func (im importer) mergeCodexSkillIntoExisting(src, dst string) error {
	codexOnlyTopLevel, err := im.codexOnlyTopLevelEntries(src, dst)
	if err != nil {
		return err
	}
	if err := im.mergeSkillBodies(filepath.Join(dst, "SKILL.md"), filepath.Join(src, "SKILL.md")); err != nil {
		return err
	}
	if len(codexOnlyTopLevel) > 0 {
		if err := im.recordCodexSkillAssets(filepath.Join(dst, "SKILL.md"), codexOnlyTopLevel); err != nil {
			return err
		}
	}
	return filepath.Walk(src, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, path)
		if err != nil {
			return err
		}
		if rel == "." || rel == "SKILL.md" {
			return nil
		}
		if leftOutOfImport(info.Name(), info.IsDir()) {
			return skipLeftOut(info.IsDir())
		}
		target := filepath.Join(dst, rel)
		if info.IsDir() || !info.Mode().IsRegular() || im.files.ReadsAsLink(path) || im.isSyncBackup(path) {
			return nil
		}
		if _, err := os.Stat(target); err == nil {
			// File already imported from claude; keep it.
			return nil
		}
		body, err := im.readRegular(path)
		if err != nil {
			return projectfs.ReadError(path, err)
		}
		if header.Leads(path, string(body)) {
			return nil
		}
		if err := im.importMkdirAll(filepath.Dir(target)); err != nil {
			return err
		}
		return im.importWriteFile(target, body, info.Mode().Perm())
	})
}

func (im importer) codexOnlyTopLevelEntries(src, dst string) ([]string, error) {
	seen := map[string]bool{}
	var out []string
	err := filepath.WalkDir(src, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return fmt.Errorf("read %s: %w", path, err)
		}
		if path != src && leftOutOfImport(entry.Name(), entry.IsDir()) {
			return skipLeftOut(entry.IsDir())
		}
		if !entry.Type().IsRegular() || im.files.ReadsAsLink(path) || im.isSyncBackup(path) {
			return nil
		}
		rel, err := filepath.Rel(src, path)
		if err != nil {
			return fmt.Errorf("resolve %s: %w", path, err)
		}
		if rel == "SKILL.md" {
			return nil
		}
		name, _, _ := strings.Cut(filepath.ToSlash(rel), "/")
		if seen[name] {
			return nil
		}
		if _, err := os.Stat(filepath.Join(dst, name)); err == nil {
			seen[name] = true
			return nil
		} else if !errors.Is(err, fs.ErrNotExist) {
			return fmt.Errorf("stat %s: %w", filepath.Join(dst, name), err)
		}
		data, err := im.readRegular(path)
		if err != nil {
			return fmt.Errorf("read %s: %w", path, err)
		}
		if !header.Leads(path, string(data)) {
			seen[name] = true
			out = append(out, name)
		}
		return nil
	})
	return out, err
}

// recordCodexSkillAssets appends or merges the given names into
// `x-codex.assets` inside the SKILL.md frontmatter at skillPath. The
// claude adapter consults this list at emit time to skip codex-only
// subtrees instead of leaking them into `.claude/skills/<name>/`.
//
// The rewrite uses the same yaml.Node-based upsert as the description
// merge (#313) so existing top-level scalars keep their original style
// (a hand-quoted `allowed-tools: "Read, Bash(*)"` survives byte-for-
// byte).
func recordCodexSkillAssets(skillPath string, names []string) error {
	return importer{}.recordCodexSkillAssets(skillPath, names)
}

func (im importer) recordCodexSkillAssets(skillPath string, names []string) error {
	data, err := im.readRegular(skillPath)
	if err != nil {
		return fmt.Errorf("read %s: %w", skillPath, err)
	}
	front, _, _, ok := spec.SplitRawFrontmatter(data)
	if !ok || hasMarkdownOpeningBlock(spec.KindSkill, data) {
		return nil
	}
	front = trimLeadingMarkdownLineBreak(front)
	fm := map[string]any{}
	if err := yaml.Unmarshal(front, &fm); err != nil {
		return fmt.Errorf("parse frontmatter: %w", err)
	}
	xcodex, _ := fm["x-codex"].(map[string]any)
	seen := map[string]bool{}
	var merged []string
	if existing, ok := xcodex["assets"].([]any); ok {
		for _, v := range existing {
			if s, ok := v.(string); ok && !seen[s] {
				seen[s] = true
				merged = append(merged, s)
			}
		}
	}
	for _, n := range names {
		if !seen[n] {
			seen[n] = true
			merged = append(merged, n)
		}
	}
	newFront, err := upsertXCodexInFrontmatter(string(front), map[string]any{"assets": merged})
	if err != nil {
		return fmt.Errorf("upsert x-codex.assets: %w", err)
	}
	out := rewriteSpecFrontmatter(data, func(string) string { return newFront })
	return im.importWriteFile(skillPath, out, 0o644)
}

// codexConfigDoc mirrors the relevant `.codex/config.toml` shape: nested
// `[[hooks.<event>]]` arrays and `[mcp_servers.<name>]` tables.
type codexConfigDoc struct {
	Hooks      map[string][]codexHookGroup `toml:"hooks"`
	MCPServers map[string]codexMCPEntry    `toml:"mcp_servers"`
}

// codexHookGroup mirrors one `[[hooks.<event>]]` table in the vendor's
// documented inline-TOML shape (learn.chatgpt.com/docs/hooks,
// "Equivalent inline TOML in config.toml"): `matcher` lives on this
// table, and the command fields live in a nested
// `[[hooks.<event>.hooks]]` array, decoded here as Hooks. Every
// documented example uses this nested form; none uses a flat one.
//
// codexHookEntry is embedded (rather than referenced by name) so its
// fields also decode flat on this same table. That embedding exists
// only for backward compatibility with the flat shape this tool
// accepted before this fix — matcher and command on one table, no
// nested `hooks` array — which the vendor has never documented.
// readCodexConfigTOML reads the embedded fields only when Hooks is
// empty, so a config carrying the vendor's nested form ignores them.
// See #669.
type codexHookGroup struct {
	codexHookEntry
	Hooks []codexHookEntry `toml:"hooks"`
}

// codexHookEntry mirrors one command entry: either an element of a
// codexHookGroup's nested `hooks` array (the vendor's documented
// shape), or, via that struct's embedding, the same table as `matcher`
// for the flat back-compat form. Matcher is unused when decoded as a
// nested array element; the caller applies the group's own matcher to
// every entry in it.
type codexHookEntry struct {
	Matcher             string `toml:"matcher"`
	Command             string `toml:"command"`
	Timeout             int    `toml:"timeout"`
	StatusMessage       string `toml:"statusMessage"`
	CommandWindows      string `toml:"commandWindows"`
	CommandWindowsSnake string `toml:"command_windows"`
	// AdditionalContextLimit mirrors the hooks.json field of the same
	// name (see codexHookSlot / mergeCodexHooksJSON); captured here too
	// so a hand-authored `[[hooks.<event>.hooks]]` TOML entry round-trips
	// it.
	AdditionalContextLimit *int `toml:"additionalContextLimit"`
	// Async mirrors the hooks.json field of the same name; captured
	// here too so a hand-authored `[[hooks.<event>.hooks]]` TOML entry
	// round-trips it (learn.chatgpt.com/docs/hooks documents
	// `async = true` as the inline-TOML spelling). See #636.
	Async bool `toml:"async"`
	// OnFailure is Codex's `onFailure` ("continue" or "block"); "block"
	// becomes the spec's `failClosed: true`.
	OnFailure string `toml:"onFailure"`
	// Type, Server, Tool, and Input carry an mcp_tool hook
	// (learn.chatgpt.com/docs/hooks). readCodexConfigTOML's own
	// `if h.Command == "" { continue }` filter (in addCodexTOMLHook)
	// drops these from the inline TOML form regardless, nested or
	// flat: the vendor documents an mcp_tool hook only via JSON
	// (`.codex/hooks.json`), never an inline-TOML example, so there is
	// no documented shape to decode here. mergeCodexHooksJSON populates
	// them from `.codex/hooks.json`, the file the codex emitter
	// actually writes an mcp_tool hook to. See #693.
	Type   string         `toml:"type"`
	Server string         `toml:"server"`
	Tool   string         `toml:"tool"`
	Input  map[string]any `toml:"input"`
}

type codexMCPEntry struct {
	Command string            `toml:"command"`
	Args    []string          `toml:"args"`
	Env     map[string]string `toml:"env"`
	EnvVars []any             `toml:"env_vars"`
	// Cwd is the stdio server's working directory
	// (learn.chatgpt.com/docs/config-file/config-reference). See #532.
	Cwd               string            `toml:"cwd"`
	URL               string            `toml:"url"`
	BearerTokenEnvVar string            `toml:"bearer_token_env_var"`
	HTTPHeaders       map[string]string `toml:"http_headers"`
	EnvHTTPHeaders    map[string]string `toml:"env_http_headers"`
	// Auth is the http server's auth mode (`oauth` | `chatgpt`). See #532.
	Auth string `toml:"auth"`
	// HTTPHeadersHelper is documented "Supported only for locally
	// connected HTTP MCP servers". See #661.
	HTTPHeadersHelper string `toml:"http_headers_helper"`
	// HTTPHeadersHelperEnvVars is a pointer so an empty list, which
	// clears an inherited grant, stays apart from an absent key.
	HTTPHeadersHelperEnvVars *[]string `toml:"http_headers_helper_env_vars"`
	// Description and Roots are read only to name them in a note: Codex
	// has neither key, so one in a config.toml from an older sync never
	// reached Codex and stays out of the spec (#2999).
	Description string `toml:"description"`
	Roots       any    `toml:"roots"`
	// Enabled mirrors Codex's own `enabled` key (the key
	// `learn.chatgpt.com/docs/config-file/config-reference` documents;
	// the emitter only writes it when false, so nil here means the key
	// was absent, i.e. Codex's own default of enabled). Translated to
	// the spec's `disabled: true` in writeCodexMCPs.
	Enabled *bool `toml:"enabled"`
	// Disabled captures the legacy `disabled = true` key agnostic-ai
	// wrote before this fix. Codex CLI itself never reads that key, so
	// it only appears in files this tool emitted pre-fix; kept so a
	// project upgrading mid-cycle does not silently lose an
	// already-declared disabled flag on its first `import codex`.
	Disabled bool `toml:"disabled"`
	// EnabledTools / DisabledTools have no transport restriction
	// documented, unlike HTTPHeadersHelper. See #661.
	EnabledTools  []string `toml:"enabled_tools"`
	DisabledTools []string `toml:"disabled_tools"`
	// Required, StartupTimeoutSec, ToolTimeoutSec,
	// DefaultToolsApprovalMode, and EnvironmentID have no
	// transport restriction documented; OAuth, Scopes, and
	// OAuthResource authenticate to an MCP HTTP server. See #693.
	//
	// StartupTimeoutSec / StartupTimeoutMS / ToolTimeoutSec are `any`
	// rather than a numeric type: the vendor documents them as
	// `number`, and TOML decodes `10` as int64 but `2.5` as float64,
	// so a fixed numeric field would fail to decode whichever literal
	// form the file doesn't use.
	//
	// StartupTimeoutMS is the vendor's millisecond alias for
	// StartupTimeoutSec, captured as its own key so an import followed
	// by a sync does not silently swap the user's unit. See #735.
	Required                 bool          `toml:"required"`
	StartupTimeoutSec        any           `toml:"startup_timeout_sec"`
	StartupTimeoutMS         any           `toml:"startup_timeout_ms"`
	ToolTimeoutSec           any           `toml:"tool_timeout_sec"`
	DefaultToolsApprovalMode string        `toml:"default_tools_approval_mode"`
	OAuth                    codexMCPOAuth `toml:"oauth"`
	Scopes                   []string      `toml:"scopes"`
	OAuthResource            string        `toml:"oauth_resource"`
	EnvironmentID            string        `toml:"environment_id"`
	// ExperimentalEnvironment is the `local | remote` key Codex replaced
	// with EnvironmentID and now ignores (#2976).
	ExperimentalEnvironment string `toml:"experimental_environment"`
}

// codexMCPOAuth mirrors the `[mcp_servers.<id>.oauth]` sub-table
// (learn.chatgpt.com/docs/config-file/config-reference). See #693.
type codexMCPOAuth struct {
	ClientID     string `toml:"client_id"`
	CallbackURL  string `toml:"callback_url"`
	CallbackPort int    `toml:"callback_port"`
}

// importCodexConfig reads `<root>/.codex/config.toml` plus the
// standalone `<root>/.codex/hooks.json` (if present) and writes one
// yaml per discovered hook to hooksDst and one yaml per `[mcp_servers.<name>]`
// table to mcpsDst. Hooks declared in both files are deduped by
// (event, matcher, command); the hooks.json variant wins because it
// can carry timeout + statusMessage.
//
// Returns (hooks, mcps).
func importCodexConfig(root, hooksDst, mcpsDst string) (int, int, error) {
	return importer{}.importCodexConfig(root, hooksDst, mcpsDst)
}

func (im importer) importCodexConfig(root, hooksDst, mcpsDst string) (int, int, error) {
	hooksByKey, mcpServers, err := im.readCodexConfigTOML(root)
	if err != nil {
		return 0, 0, err
	}
	if err := im.mergeCodexHooksJSON(root, hooksByKey); err != nil {
		return 0, 0, err
	}

	hooks, err := im.writeCodexHooksFromMap(hooksByKey, hooksDst)
	if err != nil {
		return hooks, 0, err
	}
	mcps, err := im.writeCodexMCPs(mcpServers, mcpsDst)
	if err != nil {
		return hooks, mcps, err
	}
	return hooks, mcps, nil
}

// codexHookKey identifies a hook for dedupe across sources. A command
// hook's identity is (event, matcher, command); an mcp_tool hook has no
// command, so it keys on (event, matcher, server, tool) instead. The
// two never collide: each source only ever populates one identity pair
// per entry, so the field the other kind doesn't use always stays "".
type codexHookKey struct {
	event, matcher, command string
	server, tool            string
}

// codexHookSlot is the merged hook representation built up by reading
// every codex hook source. The order field preserves discovery order
// so emitted spec files stay byte-stable across re-imports.
type codexHookSlot struct {
	order         int
	entry         codexHookEntry
	event         string
	fromHooksJSON bool
}

// readCodexConfigTOML reads `.codex/config.toml` and returns a
// dedupe-keyed map of hooks plus the MCP servers section. The dedupe key
// uses (event, matcher, command) so the standalone hooks.json layer can
// overwrite TOML-defined entries that carry less information.
func (im importer) readCodexConfigTOML(root string) (map[codexHookKey]*codexHookSlot, map[string]codexMCPEntry, error) {
	return im.readCodexConfigTOMLFile(filepath.Join(root, codexConfigTOML))
}

// readCodexConfigTOMLFile is readCodexConfigTOML for a config.toml at
// any path, such as the user one under CODEX_HOME.
func readCodexConfigTOMLFile(path string) (map[codexHookKey]*codexHookSlot, map[string]codexMCPEntry, error) {
	return importer{}.readCodexConfigTOMLFile(path)
}

func (im importer) readCodexConfigTOMLFile(path string) (map[codexHookKey]*codexHookSlot, map[string]codexMCPEntry, error) {
	hooks := map[codexHookKey]*codexHookSlot{}
	data, err := im.readRegular(path)
	if errors.Is(err, fs.ErrNotExist) {
		return hooks, nil, nil
	}
	if err != nil {
		return nil, nil, fmt.Errorf("read %s: %w", path, err)
	}
	var doc codexConfigDoc
	if _, err := toml.Decode(string(data), &doc); err != nil {
		return nil, nil, fmt.Errorf("parse %s: %w", path, err)
	}
	skipped, err := skipAppliedPackMCPs(path, "mcp_servers", data)
	if err != nil {
		return nil, nil, err
	}
	for name := range skipped {
		delete(doc.MCPServers, name)
	}
	for _, event := range sortedMapKeys(doc.Hooks) {
		for _, g := range doc.Hooks[event] {
			if len(g.Hooks) > 0 {
				// Vendor-documented nested form: every entry in the
				// array shares the group's matcher.
				for _, h := range g.Hooks {
					addCodexTOMLHook(hooks, event, g.Matcher, h)
				}
				continue
			}
			// Flat back-compat form: matcher and command share g's own
			// table (the embedded codexHookEntry). See #669.
			addCodexTOMLHook(hooks, event, g.Matcher, g.codexHookEntry)
		}
	}
	return hooks, doc.MCPServers, nil
}

// addCodexTOMLHook inserts one decoded config.toml command entry into
// the dedupe map, applying the matcher its enclosing codexHookGroup
// carried (nested form) or carried itself (flat back-compat form).
// Mirrors the filter readCodexConfigTOML always applied: an entry with
// no command (for example an mcp_tool hook, which the vendor never
// documents an inline-TOML shape for, see #669 discussion) is dropped
// rather than emitted with missing data.
func addCodexTOMLHook(hooks map[codexHookKey]*codexHookSlot, event, matcher string, h codexHookEntry) {
	if h.CommandWindows == "" {
		h.CommandWindows = h.CommandWindowsSnake
	}
	if h.Command == "" {
		return
	}
	h.Matcher = matcher
	k := codexHookKey{event: event, matcher: matcher, command: h.Command}
	if _, exists := hooks[k]; exists {
		return
	}
	hooks[k] = &codexHookSlot{order: len(hooks), entry: h, event: event}
}

// mergeCodexHooksJSON layers `.codex/hooks.json` over the config.toml
// dedupe map. When the same (event, matcher, command) appears in both,
// the JSON entry wins so timeout + statusMessage propagate even when
// the TOML copy carried only matcher + command.
func (im importer) mergeCodexHooksJSON(root string, hooks map[codexHookKey]*codexHookSlot) error {
	path := filepath.Join(root, codexDir, "hooks.json")
	s, found, err := readNativeJSONWithImporter[claudehooks.Settings](im, path, false)
	if err != nil || !found {
		return err
	}
	for _, event := range sortedMapKeys(s.Hooks) {
		for _, g := range s.Hooks[event] {
			for _, h := range g.Hooks {
				// An mcp_tool hook carries server/tool/input instead of
				// a command; keying and merging it here (rather than
				// falling into the command branch, where it would fail
				// the `h.Command == ""` check and vanish) is what makes
				// it round-trip. See #693.
				if h.Type == "mcp_tool" {
					if h.Server == "" || h.Tool == "" {
						continue
					}
					k := codexHookKey{event: event, matcher: g.Matcher, server: h.Server, tool: h.Tool}
					entry := codexHookEntry{
						Matcher:       g.Matcher,
						Type:          "mcp_tool",
						Server:        h.Server,
						Tool:          h.Tool,
						Input:         h.Input,
						Timeout:       h.Timeout,
						StatusMessage: h.StatusMessage,
						OnFailure:     h.OnFailure,
					}
					mergeCodexHookSlot(hooks, k, event, entry)
					continue
				}
				if h.Command == "" {
					continue
				}
				// Sync prefixes the target export and copies the declared
				// command into commandWindows; neither belongs in the spec.
				h.Command = adapters.StripHookTargetExport(h.Command, "codex")
				if codex.IsProtectHookCommand(h.Command) {
					continue
				}
				if h.CommandWindows == h.Command {
					h.CommandWindows = ""
				}
				k := codexHookKey{event: event, matcher: g.Matcher, command: h.Command}
				entry := codexHookEntry{
					Matcher:                g.Matcher,
					Command:                h.Command,
					Timeout:                h.Timeout,
					StatusMessage:          h.StatusMessage,
					CommandWindows:         h.CommandWindows,
					AdditionalContextLimit: h.AdditionalContextLimit,
					Async:                  h.Async,
					OnFailure:              h.OnFailure,
				}
				mergeCodexHookSlot(hooks, k, event, entry)
			}
		}
	}
	return nil
}

// mergeCodexHookSlot inserts entry at k, or overwrites an existing
// TOML-sourced slot so hooks.json wins on a conflict (it can carry
// timeout/statusMessage/input the inline TOML form cannot).
func mergeCodexHookSlot(hooks map[codexHookKey]*codexHookSlot, k codexHookKey, event string, entry codexHookEntry) {
	slot, exists := hooks[k]
	if !exists {
		hooks[k] = &codexHookSlot{
			order:         len(hooks),
			entry:         entry,
			event:         event,
			fromHooksJSON: true,
		}
		return
	}
	slot.entry = entry
	slot.fromHooksJSON = true
}

// writeCodexHooksFromMap emits one yaml per discovered hook. Hooks are
// written in (event, order) order so a re-import produces byte-stable
// output regardless of which source file changed.
func (im importer) writeCodexHooksFromMap(hooks map[codexHookKey]*codexHookSlot, dstDir string) (int, error) {
	slots := make([]*codexHookSlot, 0, len(hooks))
	for _, slot := range hooks {
		slots = append(slots, slot)
	}
	sort.SliceStable(slots, func(i, j int) bool {
		if slots[i].event != slots[j].event {
			return slots[i].event < slots[j].event
		}
		return slots[i].order < slots[j].order
	})

	count := 0
	for _, slot := range slots {
		h := slot.entry
		var doc map[string]any
		var name string
		if h.Type == "mcp_tool" {
			// identity is server+tool rather than a command string;
			// hookSpecName only cares that its input hashes stably.
			name = hookSpecName(slot.event, h.Matcher, []string{h.Server, h.Tool})
			doc = map[string]any{
				"name":   name,
				"event":  slot.event,
				"type":   "mcp_tool",
				"server": h.Server,
				"tool":   h.Tool,
				"target": "codex",
			}
			if len(h.Input) > 0 {
				doc["input"] = h.Input
			}
		} else {
			name = hookSpecName(slot.event, h.Matcher, []string{h.Command})
			doc = map[string]any{
				"name":    name,
				"event":   slot.event,
				"command": h.Command,
				"target":  "codex",
			}
			if h.CommandWindows != "" {
				doc["commandWindows"] = h.CommandWindows
			}
			if h.AdditionalContextLimit != nil {
				doc["additionalContextLimit"] = *h.AdditionalContextLimit
			}
			if h.Async {
				doc["async"] = true
			}
		}
		if h.OnFailure == "block" {
			doc["failClosed"] = true
		}
		if h.Matcher != "" {
			doc["matcher"] = h.Matcher
		}
		if h.Timeout != 0 {
			doc["timeout"] = h.Timeout
		}
		if h.StatusMessage != "" {
			doc["statusMessage"] = h.StatusMessage
		}
		if err := im.writeHookSpecFile(dstDir, name, doc); err != nil {
			return count, err
		}
		count++
	}
	return count, nil
}

// sortedMapKeys returns a copy of map[string]V's keys sorted for
// deterministic iteration. Local to the codex importer to avoid
// colliding with the validate.go variant that takes a set.
func sortedMapKeys[V any](m map[string]V) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	slices.Sort(out)
	return out
}

// codexMCPOAuthDoc converts a decoded `[mcp_servers.<id>.oauth]` table
// into the spec's `oauth:` map, or nil when the table was absent (every
// field at its zero value). See #693.
func codexMCPOAuthDoc(o codexMCPOAuth) map[string]any {
	out := map[string]any{}
	if o.ClientID != "" {
		out["client_id"] = o.ClientID
	}
	if o.CallbackURL != "" {
		out["callback_url"] = o.CallbackURL
	}
	if o.CallbackPort != 0 {
		out["callback_port"] = o.CallbackPort
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func writeCodexMCPs(servers map[string]codexMCPEntry, dstDir string) (int, error) {
	return importer{}.writeCodexMCPs(servers, dstDir)
}

func (im importer) writeCodexMCPs(servers map[string]codexMCPEntry, dstDir string) (int, error) {
	for _, note := range droppedCodexEnvironmentNotes(servers) {
		importRunOutput().Keptf("note: %s\n", note)
	}
	return im.writeMCPYAMLs("codex", codexMCPDocs(servers), dstDir)
}

// droppedCodexEnvironmentNotes names each server whose old
// experimental_environment value codexMCPDocs leaves out.
func droppedCodexEnvironmentNotes(servers map[string]codexMCPEntry) []string {
	var notes []string
	for _, name := range sortedMapKeys(servers) {
		s := servers[name]
		if s.EnvironmentID == "" && s.ExperimentalEnvironment != "" && s.ExperimentalEnvironment != "local" {
			notes = append(notes, fmt.Sprintf("codex mcp %s: experimental_environment: %s names no executor, so import left it out; set environment_id to a configured executor ID", name, s.ExperimentalEnvironment))
		}
		switch {
		case s.Description != "" && s.Roots != nil:
			notes = append(notes, fmt.Sprintf("codex mcp %s: description and roots have no effect on Codex, so import left them out", name))
		case s.Description != "":
			notes = append(notes, fmt.Sprintf("codex mcp %s: description has no effect on Codex, so import left it out", name))
		case s.Roots != nil:
			notes = append(notes, fmt.Sprintf("codex mcp %s: roots has no effect on Codex, so import left it out", name))
		}
	}
	return notes
}

func escapedStringAnyMap(m map[string]string) map[string]any {
	out := stringAnyMap(m)
	for k, v := range out {
		if s, ok := v.(string); ok {
			out[k] = spec.EscapeEnvRefs(s)
		}
	}
	return out
}

// codexMCPDocs converts each `[mcp_servers.<name>]` table to its spec
// fields. A variable Codex forwards by name reads back as the spec's
// `${NAME}`: an `env_vars` name as an `env` entry, `bearer_token_env_var`
// as an `Authorization: Bearer` header, and an `env_http_headers` entry
// as that header (#1619).
func codexMCPDocs(servers map[string]codexMCPEntry) map[string]any {
	docs := make(map[string]any, len(servers))
	for name, s := range servers {
		doc := map[string]any{"name": name}
		// Codex expands nothing inline, so a `${NAME}` it holds is text:
		// escape it before forwarded variables become references.
		env := escapedStringAnyMap(s.Env)
		if s.URL != "" {
			addCodexRemoteMCPDoc(doc, s)
		} else {
			addCodexStdioMCPDoc(doc, s, env)
		}
		if len(env) > 0 {
			doc["env"] = env
		}
		if s.Disabled || (s.Enabled != nil && !*s.Enabled) {
			doc["disabled"] = true
		}
		if len(s.EnabledTools) > 0 {
			doc["enabled_tools"] = s.EnabledTools
		}
		if len(s.DisabledTools) > 0 {
			doc["disabled_tools"] = s.DisabledTools
		}
		if s.Required {
			doc["required"] = true
		}
		if s.StartupTimeoutSec != nil {
			doc["startup_timeout_sec"] = s.StartupTimeoutSec
		}
		if s.StartupTimeoutMS != nil {
			doc["startup_timeout_ms"] = s.StartupTimeoutMS
		}
		if s.ToolTimeoutSec != nil {
			doc["tool_timeout_sec"] = s.ToolTimeoutSec
		}
		if s.DefaultToolsApprovalMode != "" {
			doc["default_tools_approval_mode"] = s.DefaultToolsApprovalMode
		}
		switch {
		case s.EnvironmentID != "":
			doc["environment_id"] = s.EnvironmentID
		case s.ExperimentalEnvironment == "local":
			doc["environment_id"] = s.ExperimentalEnvironment
		}
		docs[name] = doc
	}
	return docs
}

// addCodexRemoteMCPDoc writes the url, headers and OAuth keys of an HTTP
// server to doc. A header Codex reads from the environment becomes a
// reference, unless a literal header of that name already exists.
func addCodexRemoteMCPDoc(doc map[string]any, s codexMCPEntry) {
	doc["type"] = "http"
	doc["url"] = spec.EscapeEnvRefs(s.URL)
	headers := escapedStringAnyMap(s.HTTPHeaders)
	if s.BearerTokenEnvVar != "" {
		if hasHeader(headers, "Authorization") {
			doc["bearer_token_env_var"] = s.BearerTokenEnvVar
		} else {
			headers["Authorization"] = "Bearer " + spec.EnvRef(s.BearerTokenEnvVar)
		}
	}
	envHeaders := map[string]string{}
	for header, variable := range s.EnvHTTPHeaders {
		if hasHeader(headers, header) {
			envHeaders[header] = variable
			continue
		}
		headers[header] = spec.EnvRef(variable)
	}
	if len(headers) > 0 {
		doc["headers"] = headers
	}
	if len(envHeaders) > 0 {
		doc["env_http_headers"] = envHeaders
	}
	if s.Auth != "" {
		doc["auth"] = s.Auth
	}
	if s.HTTPHeadersHelper != "" {
		doc["http_headers_helper"] = s.HTTPHeadersHelper
	}
	if s.HTTPHeadersHelperEnvVars != nil {
		doc["http_headers_helper_env_vars"] = *s.HTTPHeadersHelperEnvVars
	}
	if oauth := codexMCPOAuthDoc(s.OAuth); oauth != nil {
		doc["oauth"] = oauth
	}
	if len(s.Scopes) > 0 {
		doc["scopes"] = s.Scopes
	}
	if s.OAuthResource != "" {
		doc["oauth_resource"] = s.OAuthResource
	}
}

// addCodexStdioMCPDoc writes the command keys of a stdio server to doc. A
// plain forwarded variable becomes a reference in env, unless env sets it.
func addCodexStdioMCPDoc(doc map[string]any, s codexMCPEntry, env map[string]any) {
	doc["type"] = "stdio"
	if s.Command != "" {
		doc["command"] = s.Command
	}
	if len(s.Args) > 0 {
		args := make([]string, len(s.Args))
		for i, arg := range s.Args {
			args[i] = spec.EscapeEnvRefs(arg)
		}
		doc["args"] = args
	}
	if s.Cwd != "" {
		doc["cwd"] = s.Cwd
	}
	var envVars []any
	for _, entry := range s.EnvVars {
		variable, plain := entry.(string)
		if _, set := env[variable]; !plain || set {
			envVars = append(envVars, entry)
			continue
		}
		env[variable] = spec.EnvRef(variable)
	}
	if len(envVars) > 0 {
		doc["env_vars"] = envVars
	}
}

func stringAnyMap(m map[string]string) map[string]any {
	out := make(map[string]any, len(m))
	for k, v := range m {
		out[k] = v
	}
	return out
}

func hasHeader(headers map[string]any, name string) bool {
	for key := range headers {
		if strings.EqualFold(key, name) {
			return true
		}
	}
	return false
}
