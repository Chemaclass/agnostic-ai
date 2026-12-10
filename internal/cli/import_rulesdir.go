package cli

import (
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"go.yaml.in/yaml/v3"

	"github.com/chemaclass/agnostic-ai/internal/adapters/header"
	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/projectfs"
	"github.com/chemaclass/agnostic-ai/internal/spec"
	"github.com/chemaclass/agnostic-ai/internal/textedit"
)

type rulesDirCounts struct {
	rules, agents, skills int
}

// add folds one directory's counts into c, so an importer that reads
// several rules directories reports a single total.
func (c *rulesDirCounts) add(o rulesDirCounts) {
	c.rules += o.rules
	c.agents += o.agents
	c.skills += o.skills
}

// rulesDirImportOpts tunes importRulesDirectoryWith for a target whose
// rules directory is not a plain root-level tree. Zero value reproduces
// importRulesDirectory exactly.
type rulesDirImportOpts struct {
	// ScopePrefix is prepended to every imported spec's destination
	// path. Set when srcDir is a copy of the tool directory living in a
	// project sub-directory, so `backend/.devin/rules/auth.md` imports
	// back to `rules/backend/auth.md` (#628).
	ScopePrefix string
	// NormalizeMeta rewrites one file's parsed frontmatter before
	// rulesDirFileContent renders the spec, so a target-native
	// activation key translates back into the generic
	// `description` / `globs` / `alwaysApply` fields.
	NormalizeMeta func(map[string]any)
	// SkipDirs names directories relative to the rules root that belong
	// to another native surface. The walker prunes each one before it can
	// misclassify its Markdown files as rules.
	SkipDirs map[string]bool
	// FlatOnly limits the walk to srcDir's immediate `.md` children,
	// pruning every subdirectory instead of descending into it and
	// preserving it as scope. Set for a target whose own rules loader
	// only scans one level deep, so a nested file is dormant there:
	// Antigravity "scans only immediate `.md` children inside
	// `.agents/rules/` ... ignores files nested in subdirectories"
	// (antigravity.google/docs/rules). Importing a nested file anyway
	// activated it on the next sync, since sync's own scope routing
	// reads it as `<dir>/.agents/rules/<name>.md` from a fresh
	// subdirectory rather than the dormant nested copy it came from
	// (#1114 review).
	FlatOnly bool
	// NativeTarget and NativeKeys retain conditions the portable rule fields
	// cannot represent without changing their meaning.
	NativeTarget string
	NativeKeys   []string
	// Seen shares destinations across native roots, rejecting distinct content
	// instead of letting a later root overwrite an earlier rule.
	Seen map[string]importedRuleContent
	// FileRuleName imports srcDir as one rule with this name when srcDir is
	// a regular file, not a directory. Cline still reads `.clinerules` in
	// that single-file form (#1057). Empty skips a file srcDir.
	FileRuleName string
}

type importedRuleContent struct{ path, content string }

func (im importer) importRulesDirectory(root, srcDir string, src config.Sources) (rulesDirCounts, error) {
	return im.importRulesDirectoryWith(root, srcDir, src, rulesDirImportOpts{})
}

func (im importer) importRulesDirectoryWith(root, srcDir string, src config.Sources, opts rulesDirImportOpts) (rulesDirCounts, error) {
	return importRulesDirectoryWithAccess(root, srcDir, src, opts, im.files)
}

// importRulesDirectory walks srcDir for .md files and reclassifies each
// as a rule, agent, or skill based on filename prefix:
//
//	agent-<name>.md → <agentsDst>/<name>.md
//	skill-<name>.md → <skillsDst>/<name>.md
//	<name>.md       → <rulesDst>/<name>.md
//
// Subdirectories under srcDir are preserved as scope. A leading YAML
// frontmatter block, when present (Trae's rule and agent files carry
// `description` / `globs` / `alwaysApply`; Cline, Windsurf, and
// Continue's plain files carry none), is parsed with splitMdcFrontmatter
// and its recognized fields captured back into the imported spec via
// rulesDirFileContent rather than left stuck in the body (#607: without
// this, importing a Trae file whose body now starts with its own
// frontmatter block doubled that block on the next sync). The leading
// `# <heading>\n\n` line the RulesDirectory family writes after any
// frontmatter (re-emitted on sync) is stripped from the body either way.
func importRulesDirectory(root, srcDir string, src config.Sources) (rulesDirCounts, error) {
	return importRulesDirectoryWith(root, srcDir, src, rulesDirImportOpts{})
}

// importRulesDirectoryWith is importRulesDirectory with the per-target
// knobs in rulesDirImportOpts applied.
func importRulesDirectoryWith(root, srcDir string, src config.Sources, opts rulesDirImportOpts) (rulesDirCounts, error) {
	return importRulesDirectoryWithAccess(root, srcDir, src, opts, projectfs.Access{})
}

func importRulesDirectoryWithAccess(root, srcDir string, src config.Sources, opts rulesDirImportOpts, files projectfs.Access) (rulesDirCounts, error) {
	im := importer{files: files}
	var c rulesDirCounts
	full := filepath.Join(root, srcDir)
	if _, err := os.Stat(full); errors.Is(err, fs.ErrNotExist) {
		return c, nil
	}

	err := filepath.WalkDir(full, func(path string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if path != full && leftOutOfImport(d.Name(), d.IsDir()) {
			return skipLeftOut(d.IsDir())
		}
		if d.IsDir() {
			if path == full {
				return nil
			}
			if opts.FlatOnly {
				return filepath.SkipDir
			}
			rel, err := filepath.Rel(full, path)
			if err != nil {
				return err
			}
			if opts.SkipDirs[filepath.ToSlash(rel)] {
				return filepath.SkipDir
			}
			return nil
		}
		rel, err := filepath.Rel(full, path)
		if err != nil {
			return err
		}
		var data []byte
		if path == full {
			if opts.FileRuleName == "" {
				return nil
			}
			rel = opts.FileRuleName + ".md"
			data, err = readEntryFileWithAccess(root, path, files)
		} else {
			if !strings.HasSuffix(d.Name(), ".md") {
				return nil
			}
			data, err = im.readRegular(path)
		}
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		if err != nil {
			return fmt.Errorf("read %s: %w", path, err)
		}

		importReadingNative(path)
		kind, baseName := classifyRulesDirFile(rel, data)
		if kind != "rules" && fileExists(filepath.Join(importSourcePath(root, src.Rules), opts.ScopePrefix, filepath.FromSlash(strings.TrimSuffix(rel, ".md"))+".md")) {
			// A rule spec of that name is where sync wrote this file from.
			kind, baseName = "rules", strings.TrimSuffix(filepath.Base(rel), ".md")
		}
		dstDir := pickKindDir(kind, src)
		meta, rest := splitMdcFrontmatter([]byte(header.Strip(string(data))))
		if opts.NormalizeMeta != nil {
			opts.NormalizeMeta(meta)
		}
		body := stripLeadingHeading(rest)
		out := filepath.Join(importSourcePath(root, dstDir), opts.ScopePrefix, scopeDir(rel), baseName+".md")
		if err := im.importMkdirAll(filepath.Dir(out)); err != nil {
			return fmt.Errorf("mkdir %s: %w", filepath.Dir(out), err)
		}
		ruleOpts := im.withScopedRuleKeys(opts, meta, out)
		content, err := rulesDirFileContent(baseName, meta, body, ruleOpts)
		if err != nil {
			return fmt.Errorf("parse %s: %w", path, err)
		}
		key := strings.ToLower(out)
		sourceContent := header.Strip(string(data))
		if previous, exists := opts.Seen[key]; exists {
			if previous.content != sourceContent {
				return fmt.Errorf("%s: imported destination %s conflicts with %s", path, out, previous.path)
			}
			return nil
		}
		carried := importCarrying(append(slices.Clone(ruleContentKeys), ruleOpts.NativeKeys...))
		if err := im.importWriteSpecMarkdownCarrying(out, []byte(content), 0o644, flattenedKindFields(kind), carried, nil); err != nil {
			return fmt.Errorf("write %s: %w", out, err)
		}
		if opts.Seen != nil {
			opts.Seen[key] = importedRuleContent{path: path, content: sourceContent}
		}
		switch kind {
		case "agents":
			c.agents++
		case "skills":
			c.skills++
		default:
			c.rules++
		}
		return nil
	})
	if err != nil {
		return c, err
	}
	return c, nil
}

// rulesDirFileContent renders one imported rule/agent/skill spec:
// `name` from the filename, plus `description` / `globs` /
// `alwaysApply` when the source file carried its own activation
// frontmatter. Target-native activation fields stay under x-<target>.
// A catch-all portable globs (empty, `**/*`, `*`) and an empty
// description carry no scoping intent, so they drop rather than
// round-trip into the source spec as noise, the same choice
// normalizeCursorRuleMeta makes for Cursor's .mdc import. meta is empty
// for a source file with no frontmatter, so the output there is
// unchanged from before this function existed.
func rulesDirFileContent(name string, meta map[string]any, body string, opts rulesDirImportOpts) (string, error) {
	native := map[string]any{}
	for _, key := range opts.NativeKeys {
		if value, exists := meta[key]; exists {
			native[key] = value
		}
	}
	var sb strings.Builder
	sb.WriteString("---\nname: " + name + "\n")
	if desc, ok := meta["description"].(string); ok && desc != "" {
		sb.WriteString(textedit.YAMLFrontmatterLine("description", desc))
	}
	if _, nativeGlobs := native["globs"]; !nativeGlobs {
		if globs := spec.JoinGlobs(meta["globs"]); !spec.IsCatchAllGlobs(globs) {
			sb.WriteString(textedit.YAMLFrontmatterLine("globs", globs))
		}
	}
	if always, ok := meta["alwaysApply"].(bool); ok {
		fmt.Fprintf(&sb, "alwaysApply: %t\n", always)
	}
	if len(native) > 0 {
		data, err := yaml.Marshal(map[string]any{"x-" + opts.NativeTarget: native})
		if err != nil {
			return "", fmt.Errorf("marshal native activation: %w", err)
		}
		sb.Write(data)
	}
	sb.WriteString("---\n\n")
	sb.WriteString(body)
	content := sb.String()
	if !strings.HasSuffix(content, "\n") {
		content += "\n"
	}
	return content, nil
}

// ruleContentKeys are the keys rulesDirFileContent writes itself; the
// scoped write-back returns them to x-<source> when the spec scopes them.
var ruleContentKeys = []string{"name", "description", "globs", "alwaysApply"}

// withScopedRuleKeys adds to opts the keys the spec at dst sets under
// x-<source> that the native file still holds, so they go back there:
// the rule content keeps only rule fields, and would otherwise lose them.
func (im importer) withScopedRuleKeys(opts rulesDirImportOpts, meta map[string]any, dst string) rulesDirImportOpts {
	if opts.NativeTarget != "" && opts.NativeTarget != importScopeTarget || importScopeTarget == "" {
		return opts
	}
	existing, err := im.readRegular(dst)
	if err != nil {
		return opts
	}
	have, _, _ := markdownSpecFrontmatter(existing)
	custom, _ := have["x-"+importScopeTarget].(map[string]any)
	keys := slices.Clone(opts.NativeKeys)
	for _, k := range slices.Sorted(maps.Keys(custom)) {
		if _, native := meta[k]; native && !slices.Contains(keys, k) && !slices.Contains(ruleContentKeys, k) {
			keys = append(keys, k)
		}
	}
	opts.NativeTarget, opts.NativeKeys = importScopeTarget, keys
	return opts
}

// scopeDir returns the directory portion of rel, normalized so root-level
// files produce "" instead of the "." that filepath.Dir yields.
func scopeDir(rel string) string {
	d := filepath.Dir(rel)
	if d == "." {
		return ""
	}
	return d
}

var flattenedTitleRE = regexp.MustCompile(`(?m)\A(?:---\n(?s:.*?)\n---\n\s*)?# (?:Agent|Skill): `)

func classifyRulesDirFile(rel string, data []byte) (kind, baseName string) {
	base := strings.TrimSuffix(filepath.Base(rel), ".md")
	// The agent- and skill- prefixes are how older syncs flattened agents
	// and skills into a rules dir, under our header or an "# Agent: <name>"
	// title. A hand-written agent-host.md is a rule.
	if !header.Has(string(data)) && !flattenedTitleRE.Match(data) {
		return "rules", base
	}
	switch {
	case strings.HasPrefix(base, "agent-"):
		return "agents", strings.TrimPrefix(base, "agent-")
	case strings.HasPrefix(base, "skill-"):
		return "skills", strings.TrimPrefix(base, "skill-")
	default:
		return "rules", base
	}
}

func pickKindDir(kind string, src config.Sources) string {
	switch kind {
	case "agents":
		return src.Agents
	case "skills":
		return src.Skills
	default:
		return src.Rules
	}
}

func stripLeadingHeading(content string) string {
	if !strings.HasPrefix(content, "# ") {
		return content
	}
	_, after, ok := strings.Cut(content, "\n")
	if !ok {
		return ""
	}
	return strings.TrimLeft(after, "\n")
}
