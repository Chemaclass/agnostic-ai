package importer

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"path/filepath"
	"slices"
	"strings"

	"go.yaml.in/yaml/v3"

	"github.com/chemaclass/agnostic-ai/internal/adapters/header"
	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/spec"
	"github.com/chemaclass/agnostic-ai/internal/textedit"
)

// importNestedClaudeRuleDirs writes each `<dir>/.claude/rules/**/*.md`
// as one rule limited to <dir>: Claude Code reads its `paths` from the
// folder that holds `.claude`, so they gain that prefix, and a file
// without them gets `scope: <dir>`.
func (im Importer) importNestedClaudeRuleDirs(root, dstDir string, src config.Sources, layout claudeLayout) (int, []importedNestedClaudeFile, error) {
	dirs, err := im.findNestedClaudeRuleDirs(root, src, layout)
	if err != nil || len(dirs) == 0 {
		return 0, nil, err
	}
	used := map[string]bool{}
	for path := range im.SourceScope().claudeWrites {
		if rel, err := filepath.Rel(dstDir, path); err == nil && filepath.IsLocal(rel) {
			used[ruleStem(path)] = true
		}
	}
	specs, err := im.ruleSpecStems(dstDir)
	if err != nil {
		return 0, nil, err
	}
	// The import points `.claude/` references at the sources once it has
	// written every spec, so both sides compare in that form.
	sources := im.claudeSourceRefs(root, src, layout)
	var leftBehind []importedNestedClaudeFile
	count := 0
	for _, scope := range dirs {
		if _, err := spec.NormalizeScope(scope); err != nil {
			im.output().Summaryf("  ! not imported: %s/.claude/rules, since a rule cannot be scoped to that directory\n", scope)
			continue
		}
		rulesDir := filepath.Join(root, filepath.FromSlash(scope), claudeDir, "rules")
		err := filepath.WalkDir(rulesDir, func(path string, d fs.DirEntry, walkErr error) error {
			if walkErr != nil {
				return fmt.Errorf("%s: %w", path, walkErr)
			}
			if path != rulesDir && leftOutOfImport(d.Name(), d.IsDir()) {
				return skipLeftOut(d.IsDir())
			}
			if d.IsDir() || !strings.HasSuffix(d.Name(), ".md") || im.skippedByImportAll(im.importAllRoot(), path, false) {
				return nil
			}
			data, err := im.readRegular(path)
			if errors.Is(err, fs.ErrNotExist) || err == nil && header.Has(string(data)) {
				return nil
			}
			if err != nil {
				return fmt.Errorf("read %s: %w", path, err)
			}
			importReadingNative(path)
			name, out, err := nestedRuleName(repairLooseFrontmatter(data), scope, strings.TrimSuffix(d.Name(), ".md"), func(name string, out []byte) (bool, error) {
				if used[strings.ToLower(name)] {
					return true, nil
				}
				existing, err := im.readRegular(filepath.Join(dstDir, name+".md"))
				if errors.Is(err, fs.ErrNotExist) {
					return specs[strings.ToLower(name)], nil
				}
				if err != nil {
					return false, fmt.Errorf("read %s: %w", name, err)
				}
				have := []byte(sources.Replace(string(existing)))
				want := []byte(sources.Replace(string(out)))
				return !bytes.Equal(have, want) && !sameSpecMarkdown(have, want), nil
			})
			if err != nil {
				return fmt.Errorf("import %s: %w", path, err)
			}
			used[strings.ToLower(name)] = true
			dst := filepath.Join(dstDir, name+".md")
			if err := im.importWriteMarkdown(dst, out, 0o644); err != nil {
				return fmt.Errorf("write %s: %w", dst, err)
			}
			count++
			rel, _ := filepath.Rel(root, path)
			leftBehind = append(leftBehind, importedNestedClaudeFile{path: filepath.ToSlash(rel), rule: name, manual: true})
			return nil
		})
		if err != nil {
			return count, leftBehind, err
		}
	}
	return count, leftBehind, nil
}

// findNestedClaudeRuleDirs returns the folders below root that hold
// `.claude/rules`, as sorted slash paths, leaving out what the walk for
// nested CLAUDE.md files leaves out.
func (im Importer) findNestedClaudeRuleDirs(root string, src config.Sources, layout claudeLayout) ([]string, error) {
	tree := im.importTreeFor(root)
	var dirs []string
	err := im.walkHierarchy(root, src, func(path, rel string) {
		own, rules := rel+"/"+claudeDir, rel+"/"+claudeDir+"/rules"
		if rules == filepath.ToSlash(layout.rules) || tree.skipsDir(own) || tree.skipsDir(rules) {
			return
		}
		if im.dirExists(filepath.Join(path, claudeDir, "rules")) {
			dirs = append(dirs, rel)
		}
	}, func(string, string, fs.DirEntry) {})
	slices.Sort(dirs)
	return dirs, err
}

// ruleSpecStems returns the lowercase file name of every rule spec under
// dstDir, without its extension.
func (im Importer) ruleSpecStems(dstDir string) (map[string]bool, error) {
	stems := map[string]bool{}
	if !im.dirExists(dstDir) {
		return stems, nil
	}
	err := filepath.WalkDir(dstDir, func(path string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return fmt.Errorf("%s: %w", path, walkErr)
		}
		if !d.IsDir() && strings.HasSuffix(d.Name(), ".md") {
			stems[ruleStem(path)] = true
		}
		return nil
	})
	return stems, err
}

// claudeSourceRefs rewrites the Claude-native spec paths in a text to the
// source paths resolveClaudeNativeRefs points them at.
func (im Importer) claudeSourceRefs(root string, src config.Sources, layout claudeLayout) *strings.Replacer {
	var pairs []string
	for name, path := range im.flatSkillPaths(im.importSourcePath(root, src.Skills), "") {
		pairs = append(pairs, filepath.ToSlash(layout.Skills)+"/"+name+"/SKILL.md", filepath.ToSlash(src.Skills)+"/"+filepath.Base(path))
	}
	for _, p := range claudeRefPrefixes(src, layout, nil) {
		pairs = append(pairs, p.native+"/", p.source+"/")
	}
	return strings.NewReplacer(pairs...)
}

func ruleStem(path string) string {
	return strings.ToLower(strings.TrimSuffix(filepath.Base(path), ".md"))
}

// nestedRuleName renders data under the first free name: the file's, then
// the file's behind its scope, then numbered.
func nestedRuleName(data []byte, scope, stem string, taken func(string, []byte) (bool, error)) (string, []byte, error) {
	name := stem
	for i := 1; ; i++ {
		out, err := nestedRuleSpec(data, name, scope)
		if err != nil {
			return "", nil, err
		}
		busy, err := taken(name, out)
		if err != nil || !busy {
			return name, out, err
		}
		name = slugify(scope) + "-" + stem
		if i > 1 {
			name = fmt.Sprintf("%s-%d", name, i)
		}
	}
}

// nestedRuleSpec is the rule spec of a rules file from scope's `.claude`
// folder. Claude Code reads neither `globs` nor `scope` there, so both go.
func nestedRuleSpec(data []byte, name, scope string) ([]byte, error) {
	mapping, rest, ok := textedit.FrontmatterNode(data)
	if !ok {
		mapping, rest = &yaml.Node{Kind: yaml.MappingNode}, "---\n\n"+string(data)
	}
	scalar := func(value string) *yaml.Node { return &yaml.Node{Kind: yaml.ScalarNode, Value: value} }
	content := []*yaml.Node{scalar("name"), scalar(name)}
	limited := false
	for i := 0; i+1 < len(mapping.Content); i += 2 {
		key, value := mapping.Content[i], mapping.Content[i+1]
		switch key.Value {
		case "name", "globs", "scope":
			continue
		case "paths":
			var raw any
			if err := value.Decode(&raw); err != nil {
				return nil, fmt.Errorf("decode paths: %w", err)
			}
			patterns := spec.GlobList(raw)
			if len(patterns) == 0 {
				continue
			}
			value = underScope(value, patterns, scope)
			limited = true
		}
		content = append(content, key, value)
	}
	if !limited {
		content = append(content, scalar("scope"), scalar(scope))
	}
	mapping.Content = content
	return encodeFrontmatter(mapping, rest, "claude")
}

// underScope is the `paths` node with each pattern read from the project
// root instead of scope, in the node's own quoting.
func underScope(node *yaml.Node, patterns []string, scope string) *yaml.Node {
	list := &yaml.Node{Kind: yaml.SequenceNode, Style: yaml.FlowStyle}
	if node.Kind == yaml.SequenceNode {
		list.Style = node.Style
	}
	for i, pattern := range patterns {
		bare, negated := strings.CutPrefix(pattern, "!")
		bare = scope + "/" + strings.TrimPrefix(strings.TrimPrefix(bare, "./"), "/")
		if negated {
			bare = "!" + bare
		}
		item := &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: bare, Style: yaml.DoubleQuotedStyle}
		if node.Kind == yaml.SequenceNode && i < len(node.Content) {
			item.Style = node.Content[i].Style
		}
		list.Content = append(list.Content, item)
	}
	return list
}
