package importer

import (
	"errors"
	"fmt"
	"io/fs"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"

	"github.com/chemaclass/agnostic-ai/internal/adapters"
	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/textedit"
)

// hierarchicalFile pairs a discovered main markdown file with its
// inferred scope. globs is "" for root, "<dir>/**" for nested files.
type hierarchicalFile struct {
	path  string
	globs string
}

// findHierarchicalMainFiles walks root for the named files.
// Hidden directories, common vendor trees, the project's own agnostic
// source dirs, and what importTree leaves out are skipped so unrelated
// copies (vendored projects, clones, worktrees) do not slip in. Used by
// codex / gemini and any other importer with subtree-scoped main files.
// Callers read each match through readEntryFile.
func (im Importer) findHierarchicalMainFiles(root, filename string, src config.Sources, alternatives ...string) ([]hierarchicalFile, error) {
	var out []hierarchicalFile
	err := im.walkHierarchy(root, src, nil, func(path, rel string, d fs.DirEntry) {
		if d.Name() != filename && !slices.Contains(alternatives, d.Name()) {
			return
		}
		dir := filepath.ToSlash(filepath.Dir(rel))
		var globs string
		if dir != "." {
			globs = dir + "/**"
		}
		out = append(out, hierarchicalFile{path: path, globs: globs})
	})
	if err != nil {
		return nil, err
	}
	sort.Slice(out, func(i, j int) bool { return out[i].path < out[j].path })
	return out, nil
}

// walkHierarchy walks the project folders findHierarchicalMainFiles
// describes. onDir, when set, gets each folder below root that the walk
// enters, and onFile each file and folder link, with its root-relative
// slash path.
func (im Importer) walkHierarchy(root string, src config.Sources, onDir func(path, rel string), onFile func(path, rel string, d fs.DirEntry)) error {
	tree := im.importTreeFor(root)
	skipDirs := map[string]bool{"vendor": true}
	for _, p := range []string{src.Agents, src.Skills, src.Rules, src.Hooks, src.MCPs} {
		if p != "" {
			skipDirs[firstSegment(im.importSourceRelativePath(root, p))] = true
		}
	}
	return filepath.WalkDir(root, func(path string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if path == root {
			return nil
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		// A folder link is a file to the walk of the project: one named
		// filename is a match, which the read then refuses. The folder a
		// preview copy holds in its place counts the same, and the walk
		// does not enter it.
		var skip error
		if d.IsDir() {
			name := d.Name()
			if !tree.links[rel] {
				if strings.HasPrefix(name, ".") || skipDirs[name] || tree.skipsDir(rel) {
					return fs.SkipDir
				}
				if onDir != nil {
					onDir(path, rel)
				}
				return nil
			}
			skip = fs.SkipDir
		}
		onFile(path, rel, d)
		return skip
	})
}

// hierarchicalRulesText returns the part of main file f that holds
// rules: the rules block sync appended, or the whole file when it has
// none. ok is false for a root file without that block: it is the
// shared instructions mirrorMainFile copies into AGNOSTIC_AI.md, and
// importing it as rules too would make sync write its text twice.
func hierarchicalRulesText(f hierarchicalFile, raw string) (text string, ok bool) {
	if f.globs == "" && !strings.Contains(raw, adapters.RulesStartMarker) {
		return "", false
	}
	return reduceToGeneratedRules(raw), true
}

var leadingSourceCommentRE = regexp.MustCompile(`^<!--\s*source:\s*(\S+)\s*-->[ \t]*\n?`)

// singleGeneratedRule reads the rules block sync writes for a directory
// with one rule: the rule's source comment, an optional italic
// description, then its body. A block for two or more rules opens with
// its "## Rules" wrapper instead, so ok is false for it.
func singleGeneratedRule(block string) (name, description, body string, ok bool) {
	text := strings.TrimSpace(block)
	m := leadingSourceCommentRE.FindStringSubmatchIndex(text)
	if m == nil {
		return "", "", "", false
	}
	name = strings.TrimSuffix(path.Base(text[m[2]:m[3]]), ".md")
	description, body = extractItalicDescription(strings.TrimLeft(text[m[1]:], "\n"))
	return name, description, strings.TrimSpace(body), name != ""
}

// sectionsPreamble returns the text above the first ## of a main file,
// or "" when that is only a title and the intro line older syncs wrote.
// It becomes a rule of its own so a section split does not drop it.
func sectionsPreamble(text string) string {
	preamble, _ := splitH2Sections(text)
	rest := mergedDocTitleRE.ReplaceAllString(preamble, "")
	if strings.TrimSpace(mergedDocPreambleRE.ReplaceAllString(rest, "")) == "" {
		return ""
	}
	return preamble
}

// wholeFileRuleNames names the rule a whole main file becomes, keyed by
// its globs. A nested file takes its scope's last directory when no
// other scope ends the same way, the whole scope path otherwise (`api`,
// `services-api`); the root file takes the project's name.
func wholeFileRuleNames(root string, files []hierarchicalFile) map[string]string {
	last := map[string]int{}
	for _, f := range files {
		if f.globs != "" {
			last[slugify(path.Base(strings.TrimSuffix(f.globs, "/**")))]++
		}
	}
	names := map[string]string{"": projectSlug(root)}
	for _, f := range files {
		if f.globs == "" {
			continue
		}
		scope := strings.TrimSuffix(f.globs, "/**")
		name := slugify(path.Base(scope))
		if last[name] > 1 || name == "" {
			name = slugify(scope)
		}
		if name == "" {
			name = "scoped"
		}
		names[f.globs] = name
	}
	return names
}

// sectionRuleName prefixes a section rule from a scoped file with the
// scope's whole-file rule name, so the same heading in two scopes does not
// fall back to a walk-order numeric suffix.
func sectionRuleName(wholeFileNames map[string]string, globs, section string) string {
	scope := wholeFileNames[globs]
	if globs == "" || section == scope || strings.HasPrefix(section, scope+"-") {
		return section
	}
	return scope + "-" + section
}

// writeScopedRule writes a rule spec with optional `globs:` frontmatter
// into dstDir/name.md. Used by importers that infer scope from a
// hierarchical source layout.
func (im Importer) writeScopedRule(dstDir, name, globs, body string) error {
	return im.writeScopedRuleWithDescription(dstDir, name, globs, "", body)
}

// writeScopedRuleWithDescription is writeScopedRule with a description,
// the one a single-rule scoped file carries as its italic first line.
func (im Importer) writeScopedRuleWithDescription(dstDir, name, globs, description, body string) error {
	return im.writeScopedRuleGlobs(dstDir, name, globs, nil, description, body)
}

// writeSectionRule writes one rule sync inlined into the main file of
// scope globs. Its description and "Applies to:" globs come back as
// frontmatter; a nested file's scope takes the place of those globs.
func (im Importer) writeSectionRule(dstDir, name, globs string, s mergedH3Child) error {
	return im.writeScopedRuleGlobs(dstDir, name, globs, s.globs, s.description, s.body)
}

// writeScopedRuleGlobs is writeScopedRuleWithDescription for a rule that
// may also carry inlineGlobs, written as globs with no scope when the
// rule comes from the root file.
func (im Importer) writeScopedRuleGlobs(dstDir, name, globs string, inlineGlobs []string, description, body string) error {
	var fm strings.Builder
	fm.WriteString("---\nname: " + name + "\n")
	if description != "" {
		fm.WriteString(textedit.YAMLFrontmatterLine("description", description))
	}
	if globs != "" {
		fm.WriteString(textedit.YAMLFrontmatterLine("globs", globs))
		fm.WriteString(textedit.YAMLFrontmatterLine("scope", strings.TrimSuffix(globs, "/**")))
	} else if len(inlineGlobs) != 0 {
		fm.WriteString(textedit.YAMLInlineRuleGlobs(inlineGlobs))
	}
	fm.WriteString("---\n\n")
	fm.WriteString(strings.TrimRight(body, "\n"))
	fm.WriteString("\n")
	path := filepath.Join(dstDir, name+".md")
	if err := im.ImportWriteFile(path, []byte(fm.String()), 0o644); err != nil {
		return fmt.Errorf("write %s: %w", path, err)
	}
	return nil
}

func (im Importer) importHierarchicalInstructionRules(root, dstDir string, src config.Sources, filename string) (int, error) {
	return im.importHierarchicalInstructionRulesSeen(root, dstDir, src, filename, nil)
}

// importHierarchicalInstructionRulesSeenWithAccess records each rule it writes in seen,
// so a later rules-folder import fails instead of overwriting one.
func (im Importer) importHierarchicalInstructionRulesSeen(root, dstDir string, src config.Sources, filename string, seen map[string]importedRuleContent) (int, error) {
	record := func(source, name, body string) {
		if seen != nil {
			seen[strings.ToLower(filepath.Join(dstDir, name+".md"))] = importedRuleContent{path: source, content: body}
		}
	}
	files, err := im.findHierarchicalMainFiles(root, filename, src)
	if err != nil {
		return 0, err
	}
	if len(files) == 0 {
		return 0, nil
	}
	wholeFileNames := wholeFileRuleNames(root, files)
	used := map[string]int{}
	count := 0
	for _, f := range files {
		data, err := im.readEntryFile(root, f.path)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return count, fmt.Errorf("read %s: %w", f.path, err)
		}
		text, ok := hierarchicalRulesText(f, string(data))
		if !ok {
			continue
		}
		if name, desc, body, ok := singleGeneratedRule(text); ok && strings.Contains(string(data), adapters.RulesStartMarker) {
			name = dedupSlug(used, name)
			if err := im.writeScopedRuleWithDescription(dstDir, name, f.globs, desc, body); err != nil {
				return count, err
			}
			record(f.path, name, body)
			count++
			continue
		}
		sections := hierarchicalRuleSections(string(data), text)
		if len(sections) == 0 {
			body := strings.TrimSpace(text)
			if body == "" {
				continue
			}
			name := dedupSlug(used, wholeFileNames[f.globs])
			if err := im.writeScopedRule(dstDir, name, f.globs, body); err != nil {
				return count, err
			}
			record(f.path, name, body)
			count++
			continue
		}
		if preamble := sectionsPreamble(text); preamble != "" {
			name := dedupSlug(used, wholeFileNames[f.globs])
			if err := im.writeScopedRule(dstDir, name, f.globs, preamble); err != nil {
				return count, err
			}
			record(f.path, name, preamble)
			count++
		}
		for _, s := range sections {
			name := dedupSlug(used, sectionRuleName(wholeFileNames, f.globs, s.slug))
			if err := im.writeSectionRule(dstDir, name, f.globs, s); err != nil {
				return count, err
			}
			record(f.path, name, s.body)
			count++
		}
	}
	return count, nil
}

func hierarchicalRuleSections(raw, text string) []mergedH3Child {
	if !strings.Contains(raw, adapters.RulesStartMarker) {
		return nil
	}
	return generatedBlockRules(text)
}
