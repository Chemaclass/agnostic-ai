package cli

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"go.yaml.in/yaml/v3"

	"github.com/chemaclass/agnostic-ai/internal/adapters/claude"
	"github.com/chemaclass/agnostic-ai/internal/adapters/header"
	"github.com/chemaclass/agnostic-ai/internal/filealias"
	"github.com/chemaclass/agnostic-ai/internal/jsonvalue"
	"github.com/chemaclass/agnostic-ai/internal/projectfs"
	"github.com/chemaclass/agnostic-ai/internal/spec"
	"github.com/chemaclass/agnostic-ai/internal/textedit"
)

func preserveClaudeReadonly(existing, imported *yaml.Node) {
	var meta map[string]any
	if existing.Decode(&meta) != nil {
		return
	}
	readonly := meta["readonly"] == true
	customMeta, _ := meta["x-claude"].(map[string]any)
	if customMeta != nil {
		if value, set := customMeta["readonly"]; set {
			readonly = value == true
		}
	}
	hasTools := mappingHasKey(imported, "disallowedTools")
	for i := 0; i+1 < len(existing.Content); i += 2 {
		if existing.Content[i].Value != "x-claude" {
			continue
		}
		custom := detachImportOverride(existing.Content[i+1])
		var kept []*yaml.Node
		if custom.Kind == yaml.MappingNode {
			for _, key := range []string{"readonly", "disallowedTools"} {
				if value, set := customMeta[key]; set && !mappingHasKey(custom, key) {
					textedit.SetMappingValue(custom, key, value)
				}
			}
			for j := 0; j+1 < len(custom.Content); j += 2 {
				key, value := custom.Content[j], custom.Content[j+1]
				if key.Value == "readonly" || (key.Value == "disallowedTools" && value.Tag == "!!null" && !hasTools) {
					kept = append(kept, key, value)
				}
			}
		}
		if len(kept) == 0 {
			existing.Content = append(existing.Content[:i], existing.Content[i+2:]...)
		} else {
			custom.Content = kept
			existing.Content[i+1] = custom
		}
		break
	}
	// Removing native restrictions must override the retained portable translation.
	if readonly && !hasTools {
		custom := findOrAppendMapping(existing, "x-claude")
		if !mappingHasKey(custom, "disallowedTools") {
			textedit.SetMappingValue(custom, "disallowedTools", nil)
		}
	}
}

// importClaudeAgents copies .claude/agents/*.md to dstDir, keeping the
// frontmatter keys only the existing spec declares.
// When the project also carries a Codex installation but the matching
// codex agent is absent there, the captured spec gains `target: claude`
// frontmatter so the next sync does not cross-emit a claude-only agent
// into `.codex/`.
func importClaudeAgents(root, dstDir string, layout claudeLayout) (int, error) {
	return importer{}.importClaudeAgents(root, dstDir, layout)
}

func (im importer) importClaudeAgents(root, dstDir string, layout claudeLayout) (int, error) {
	src := filepath.Join(root, layout.agents)
	if !projectfs.DirExists(src) || im.skippedByImportAll(root, src, true) {
		return 0, nil
	}
	entries, err := os.ReadDir(src)
	if err != nil {
		return 0, fmt.Errorf("read %s: %w", src, err)
	}
	codexPresent := im.codexTreeExists(root)
	tiers := im.importModelTiers(root)
	count := 0
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".md") {
			continue
		}
		srcPath := filepath.Join(src, e.Name())
		if im.skippedByImportAll(root, srcPath, false) {
			continue
		}
		data, err := im.readRegular(srcPath)
		if err != nil {
			return count, fmt.Errorf("read %s: %w", srcPath, err)
		}
		importReadingNative(srcPath)
		dstPath := filepath.Join(dstDir, e.Name())
		scoped, err := im.importScopedTargetKeys(repairLooseFrontmatter([]byte(header.Strip(string(data)))), dstPath, "claude", scopedKeysOwned("claude", dstPath)...)
		if err != nil {
			return count, err
		}
		out := string(scoped)
		if !im.specScopesKey(dstPath, "claude", "model") {
			out = scopeClaudeModel(out)
		}
		if !im.specScopesKey(dstPath, "claude", "tools") {
			out = importNeutralToolNames(out, "tools", true)
		}
		name := strings.TrimSuffix(e.Name(), ".md")
		if codexPresent && !codexHasAgent(root, canonicalSpecSlug(name)) {
			out = addTargetFrontmatter(out, "claude")
		}
		if source, err := im.readRegular(dstPath); err == nil {
			meta, _, hasFrontmatter := markdownSpecFrontmatter(source)
			if meta != nil {
				out = keepClaudeTierModel(out, meta, tiers)
			}
			if meta != nil || !hasFrontmatter && !strings.HasPrefix(string(source), "---\n") {
				out = dropClaudeIdentityFallback(out, meta)
			}
			// An agent file sync wrote and nobody touched holds sync's own
			// widening, so only a hand-edited one gets the note.
			kept := keepScopedClaudeTools(out, header.Strip(string(data)), meta)
			restored := kept != out
			out = kept
			if restored && !im.unchangedSinceSync(srcPath, string(data)) {
				shown := dstPath
				if rel, inside := filealias.PathBelow(root, dstPath); inside {
					shown = rel
				}
				im.output().Keptf("note: %s keeps its scoped %s; Claude Code gets the plain tools. To widen it for every tool, edit the spec\n", shown, scopedToolsKey(meta))
			}
		}
		if err := im.importMkdirAll(filepath.Dir(dstPath)); err != nil {
			return count, fmt.Errorf("mkdir %s: %w", filepath.Dir(dstPath), err)
		}
		if err := im.importWriteSpecMarkdown(dstPath, []byte(out), 0o644, claudeAgentFields); err != nil {
			return count, fmt.Errorf("write %s: %w", dstPath, err)
		}
		count++
	}
	return count, nil
}

// keepScopedClaudeTools puts back the spec's own `can` or `tools` when
// the native file holds exactly the plain tools sync widened them to, so
// importing an edited agent keeps a pattern other tools may honor.
func keepScopedClaudeTools(doc, native string, existing map[string]any) string {
	key := "can"
	if _, set := existing[key]; !set {
		key = "tools"
	}
	value, set := existing[key]
	if !set {
		return doc
	}
	written, widened := claude.WidenedAgentTools(spec.Entry{Kind: spec.KindAgent, Meta: existing})
	_, _, nativeMeta := textedit.ClaudeFrontmatter(native)
	if !widened || nativeMeta == nil || !slices.Equal(written, claudeToolNames(nativeMeta["tools"])) {
		return doc
	}
	rest, end, imported := textedit.ClaudeFrontmatter(doc)
	if imported == nil {
		return doc
	}
	var node yaml.Node
	if err := yaml.Unmarshal([]byte(rest[:end]), &node); err != nil || len(node.Content) == 0 {
		return doc
	}
	mapping := node.Content[0]
	textedit.RemoveMappingKey(mapping, "can")
	textedit.RemoveMappingKey(mapping, "tools")
	textedit.SetMappingValue(mapping, key, value)
	var buf bytes.Buffer
	enc := yaml.NewEncoder(&buf)
	enc.SetIndent(2)
	if enc.Encode(mapping) != nil || enc.Close() != nil {
		return doc
	}
	return "---\n" + buf.String() + rest[end+1:]
}

func scopedToolsKey(existing map[string]any) string {
	if _, set := existing["can"]; set {
		return "can:"
	}
	return "tools:"
}

// claudeToolNames reads a Claude Code `tools` value, a list or a
// comma-separated string, as names.
func claudeToolNames(raw any) []string {
	if s, ok := raw.(string); ok {
		return spec.SplitToolList(s)
	}
	return jsonvalue.StringSlice(raw)
}

// dropClaudeIdentityFallback removes from an imported agent the
// `description` sync writes when the spec has none: one equal to the
// name. Copying it would turn sync's stand-in into the spec's own
// description for every target. A `name` equal to the file stem stays,
// since it is the default anyway.
func dropClaudeIdentityFallback(doc string, existing map[string]any) string {
	rest, end, imported := textedit.ClaudeFrontmatter(doc)
	if imported == nil {
		return doc
	}
	name, _ := imported["name"].(string)
	if declared, _ := existing["description"].(string); strings.TrimSpace(declared) != "" || name == "" || imported["description"] != name {
		return doc
	}
	var node yaml.Node
	if err := yaml.Unmarshal([]byte(rest[:end]), &node); err != nil || len(node.Content) == 0 {
		return doc
	}
	mapping := node.Content[0]
	textedit.RemoveMappingKey(mapping, "description")
	var buf bytes.Buffer
	enc := yaml.NewEncoder(&buf)
	enc.SetIndent(2)
	if enc.Encode(mapping) != nil || enc.Close() != nil {
		return doc
	}
	return "---\n" + buf.String() + rest[end+1:]
}

// importClaudeSkills copies each `.claude/skills/<name>/` directory tree
// into `<dstDir>/<name>/`, or updates a flat spec of the same name.
// Once SKILL.md is present, every sibling file (and nested
// subdirectories such as `scripts/`, `assets/`, helper Python/JS
// modules, fixtures, etc.) is mirrored verbatim so a roundtrip
// preserves the full skill payload. SKILL.md is scoped to Claude when
// the project has a Codex tree but no matching Codex skill.
func (im importer) importClaudeSkills(root, dstDir string, layout claudeLayout, skillRefs map[string]string) (int, error) {
	src := filepath.Join(root, layout.skills)
	entries, err := os.ReadDir(src)
	if errors.Is(err, fs.ErrNotExist) {
		return 0, nil
	}
	if err != nil {
		return 0, fmt.Errorf("read %s: %w", src, err)
	}
	portableSkills, err := im.claudePortableSkillPaths(dstDir)
	if err != nil {
		return 0, err
	}
	codexPresent := im.codexTreeExists(root)
	count := 0
	for _, e := range entries {
		skillSrc, ok := im.skillFolderSource(root, src, dstDir, e)
		if !ok {
			continue
		}
		skip, err := im.skipAppliedPackSkill(filepath.Join(src, e.Name()))
		if err != nil {
			return count, err
		}
		if skip {
			continue
		}
		if _, err := os.Stat(filepath.Join(skillSrc, "SKILL.md")); errors.Is(err, fs.ErrNotExist) {
			continue
		} else if err != nil {
			return count, fmt.Errorf("stat skill %s: %w", e.Name(), err)
		}
		skillPath := filepath.Join(dstDir, e.Name(), "SKILL.md")
		var flatRef string
		if !projectfs.FileExists(skillPath) {
			matches := portableSkills[e.Name()]
			hasFlat := slices.ContainsFunc(matches, func(path string) bool { return filepath.Base(path) != "SKILL.md" })
			if hasFlat {
				if len(matches) > 1 {
					return count, fmt.Errorf("skill %q matches several portable specs in %s: %s; rename one before importing", e.Name(), dstDir, strings.Join(matches, ", "))
				}
				skillPath = filepath.Join(dstDir, matches[0])
				flatRef = filepath.ToSlash(matches[0])
			}
		}
		if err := im.copyDirTreeWith(skillSrc, skillPath, repairClaudeSkillFrontmatter, allSpecFields); err != nil {
			return count, fmt.Errorf("copy skill %s: %w", e.Name(), err)
		}
		skillData, err := im.readRegular(skillPath)
		if err != nil {
			return count, fmt.Errorf("read %s: %w", skillPath, err)
		}
		neutral := importNeutralToolNames(string(skillData), "allowed-tools", false)
		if neutral != string(skillData) {
			skillData = []byte(neutral)
			if err := im.importWriteFile(skillPath, skillData, 0o644); err != nil {
				return count, err
			}
		}
		if filepath.Base(skillPath) == "SKILL.md" && codexPresent && !codexHasSkill(root, e.Name()) {
			if err := im.scopeClaudeSkill(skillPath, skillData); err != nil {
				return count, fmt.Errorf("scope skill %s: %w", e.Name(), err)
			}
		}
		if flatRef != "" {
			skillRefs[e.Name()] = flatRef
		}
		count++
	}
	return count, nil
}

func repairClaudeSkillFrontmatter(data []byte) ([]byte, error) {
	return rewriteSpecFrontmatter(data, func(front string) string {
		return string(repairLooseYAML([]byte(front), textedit.LooseScalarOptions{
			Style:                yaml.DoubleQuotedStyle,
			AllowIndentedComment: true,
			PreserveLineEnding:   true,
		}))
	}), nil
}

// Scoped reconciliation expects the delimiter at byte zero and can re-encode its line.
func normalizeRepairedClaudeSkillOpener(data []byte) ([]byte, func([]byte) []byte) {
	if bytes.HasPrefix(data, []byte("---\n")) {
		return data, nil
	}
	_, _, _, found := spec.SplitRawFrontmatter(data)
	prefix, _, opened := bytes.Cut(data, []byte("---"))
	if !found || !opened {
		return data, nil
	}
	markdown := data[len(prefix):]
	return markdown, func(merged []byte) []byte {
		if bytes.Equal(merged, markdown) {
			return data
		}
		front, _, _, found := spec.SplitRawFrontmatter(merged)
		if !found {
			return slices.Concat(prefix, merged)
		}
		return rewriteSpecFrontmatter(data, func(string) string {
			return strings.TrimPrefix(string(front), "\n")
		})
	}
}

func (im importer) scopeClaudeSkill(path string, data []byte) error {
	out := addClaudeSkillTarget(data)
	if bytes.Equal(out, data) {
		return nil
	}
	return im.importWriteFile(path, out, 0o644)
}

func addClaudeSkillTarget(data []byte) []byte {
	if bytes.HasPrefix(data, []byte("---\n")) {
		return []byte(addTargetFrontmatter(string(data), "claude"))
	}
	mapping, _, found := textedit.SpecFrontmatterNode(data)
	if !found {
		return []byte(addTargetFrontmatter(string(data), "claude"))
	}
	if textedit.MappingValue(mapping, "target") != nil || textedit.MappingValue(mapping, "targets") != nil {
		return data
	}
	out := rewriteSpecFrontmatter(data, func(front string) string {
		return front + "\ntargets: [claude]"
	})
	if scoped, _, ok := textedit.SpecFrontmatterNode(out); ok && textedit.MappingValue(scoped, "targets") != nil {
		return out
	}
	return data
}

func (im importer) claudePortableSkillPaths(dstDir string) (map[string][]string, error) {
	paths := map[string][]string{}
	bundled := map[string]bool{}
	err := spec.WalkSourceRoot(dstDir, func(path string, file fs.DirEntry, err error) error {
		if err != nil {
			if path == dstDir && errors.Is(err, fs.ErrNotExist) {
				return nil
			}
			return err
		}
		parent := filepath.Dir(path)
		if file.IsDir() {
			bundled[path] = bundled[parent] || projectfs.FileExists(filepath.Join(path, "SKILL.md"))
			return nil
		}
		folderSpec := file.Name() == "SKILL.md"
		if !file.Type().IsRegular() || filepath.Ext(file.Name()) != ".md" || (!folderSpec && bundled[parent]) {
			return nil
		}
		rel, inside := filealias.PathBelow(dstDir, path)
		if !inside || !filepath.IsLocal(rel) {
			return fmt.Errorf("%s is outside the portable skills directory %s", path, dstDir)
		}
		data, err := im.readRegular(path)
		if err != nil {
			return fmt.Errorf("read %s: %w", path, err)
		}
		entry, err := spec.ParseMarkdownBytes(spec.KindSkill, data)
		if err != nil {
			return nil
		}
		name := entry.Name
		if name == "" {
			name = strings.TrimSuffix(file.Name(), ".md")
			if folderSpec {
				name = filepath.Base(parent)
			}
		}
		paths[name] = append(paths[name], rel)
		return nil
	})
	return paths, err
}
