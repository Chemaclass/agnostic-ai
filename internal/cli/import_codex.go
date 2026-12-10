package cli

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/chemaclass/agnostic-ai/internal/adapters"
	"github.com/chemaclass/agnostic-ai/internal/adapters/header"
	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/markdown"
	"github.com/chemaclass/agnostic-ai/internal/projectfs"
	"github.com/chemaclass/agnostic-ai/internal/spec"
	"github.com/chemaclass/agnostic-ai/internal/textedit"
)

// importCodexOpts toggles non-default import behavior. Zero value keeps
// the historical defaults (AGENTS.md shredded into one rule per H2).
type importCodexOpts struct {
	// Shred controls whether AGENTS.md is split into one rule per H2
	// section (true, default) or kept as a single rule per file (false).
	// Nil means default (true). Use false when codex AGENTS.md is a
	// reference doc rather than a source of new policy.
	Shred *bool
	// RulesFile is the project-relative path of the legacy concatenated
	// rules-file when `outputs.codex.rules-file` is set. When non-empty
	// and the file exists, the importer additionally parses its
	// `## Rules` H2 section and writes one rule spec per `### <name>`
	// child so sync -> import -> sync round-trips preserve rules under
	// the legacy layout.
	RulesFile string
	// SyncRoots are the directories sync itself grants write access to.
	// The overlay leaves them out, since each names one machine.
	SyncRoots adapters.GrantedRoots
}

// shredEnabled reports whether H2 sharding is on (default true).
func (o importCodexOpts) shredEnabled() bool {
	if o.Shred == nil {
		return true
	}
	return *o.Shred
}

// codexRulesFileFromCfg returns the project-relative
// `outputs.codex.rules-file` path when configured, otherwise "".
func codexRulesFileFromCfg(cfg *config.Config) string {
	if cfg == nil {
		return ""
	}
	if o, ok := cfg.Outputs["codex"]; ok {
		return o.RulesFile
	}
	return ""
}

// importFromCodex reads existing Codex config (AGENTS.md hierarchy,
// `.codex/agents/*.toml` (or legacy `.agents/agents/*.toml`),
// `.agents/skills/<name>/SKILL.md` (or legacy `.codex/skills/<name>/SKILL.md`), and
// `.codex/config.toml`, and `.codex/environments/environment.toml`) under root and writes specs into the configured
// source directories.
func importFromCodex(root string, src config.Sources) error {
	return importFromCodexWithOpts(root, src, importCodexOpts{})
}

// importFromCodexWithOpts is importFromCodex with explicit per-run opts.
// The CLI entry point fills opts from `import.codex.*` config keys.
func importFromCodexWithOpts(root string, src config.Sources, opts importCodexOpts) error {
	return importFromCodexWithAccess(root, src, opts, projectfs.Access{})
}

func importFromCodexWithAccess(root string, src config.Sources, opts importCodexOpts, access projectfs.Access) error {
	im := importer{files: access}
	if err := im.mkdirAllSources(root, src.Rules, src.Agents, src.Skills, src.Hooks, src.MCPs, src.Commands); err != nil {
		return err
	}
	agentsFiles, err := findHierarchicalMainFiles(root, "AGENTS.md", src)
	if err != nil {
		return err
	}
	rules, err := importCodexRulesFrom(root, importSourcePath(root, src.Rules), agentsFiles, src, opts, access)
	if err != nil {
		return err
	}
	rulesFileRules, err := importCodexRulesFileWithAccess(root, importSourcePath(root, src.Rules), opts, access)
	if err != nil {
		return err
	}
	rules += rulesFileRules
	reviews, err := importCodexReviewsWithAccess(root, agentsFiles, src, access)
	if err != nil {
		return err
	}
	agents, err := im.importCodexAgents(root, importSourcePath(root, src.Agents))
	if err != nil {
		return err
	}
	skills, err := im.importCodexSkills(root, importSourcePath(root, src.Skills))
	if err != nil {
		return err
	}
	hooks, mcps, err := im.importCodexConfig(root, importSourcePath(root, src.Hooks), importSourcePath(root, src.MCPs))
	if err != nil {
		return err
	}
	if err := im.captureHookScripts(root, "codex"); err != nil {
		return err
	}
	commands, err := im.importCodexCommands(root, importSourcePath(root, src.Commands))
	if err != nil {
		return err
	}
	overlaySeeded, effortPromoted, err := im.importCodexConfigOverlay(root, importSourcePath(root, src.Settings), opts.SyncRoots)
	if err != nil {
		return err
	}
	execPoliciesSeeded, err := im.importCodexExecPolicies(root)
	if err != nil {
		return err
	}
	helpers, err := captureHelperFilesWithAccess(root, "codex", access)
	if err != nil {
		return err
	}
	if _, err := mirrorMainFileWithAccess(root, "AGENTS.md", access); err != nil {
		return err
	}
	environments, err := im.importCodexEnvironment(root, src)
	if err != nil {
		return err
	}
	printImportSummary(importKindCounts{spec.KindRule: rules, spec.KindAgent: agents, spec.KindSkill: skills, spec.KindHook: hooks, spec.KindMCP: mcps, spec.KindCommand: commands, spec.KindReview: reviews, spec.KindEnvironment: environments}, "")
	if overlaySeeded {
		importRunOutput().Summaryf("  → %s seeded from %s (carries model/sandbox/history/etc. across re-syncs)\n",
			codexOverlayRelPath(), codexConfigTOML)
	}
	if effortPromoted {
		importRunOutput().Summaryf("  → %s seeded with model_reasoning_effort from %s (sync writes it for every target)\n",
			filepath.Join(src.Settings, codexSettingsSpec), codexConfigTOML)
	}
	if execPoliciesSeeded {
		importRunOutput().Summaryf("  → %s seeded from %s (sync re-emits prefix_rule entries)\n",
			filepath.Join(agnosticOverlayDir, codexExecPoliciesOverlayFile), codexExecPoliciesFile)
	}
	for _, h := range helpers {
		importRunOutput().Summaryf("  → %s seeded from .codex/%s\n",
			filepath.Join(agnosticOverlayDir, "codex", h), h)
	}
	return nil
}

// codexUnwrapHeadings are H2 sections whose H3 children are the real
// rules. The wrapper itself should not become a rule, but each `###`
// child does (e.g. the `## Conventions` listing).
var codexUnwrapHeadings = map[string]bool{
	"conventions": true,
	// The sync-generated rules appendix wraps each rule under a `## Rules`
	// H2; its `### <name>` children are the real rules.
	"rules": true,
}

// codexSkipHeadings are H2 sections the emitter writes as listings of
// agents and skills that are imported from their own files. In a file the
// emitter wrote, or in the listing shape it writes, the wrapper and every
// `###` child under it are skipped; otherwise the section is a rule.
var codexSkipHeadings = map[string]bool{
	"agents": true,
	"skills": true,
}

// importCodexRules walks the project tree for AGENTS.md files and writes
// one rule per ## section found into dstDir. Rules from <dir>/AGENTS.md
// inherit "globs: <dir>/**" and a name prefixed with the scope.
// When opts.Shred is false, each AGENTS.md becomes a single rule whose body
// is the file verbatim, skipping the H2 split.
func importCodexRules(root, dstDir string, src config.Sources, opts importCodexOpts) (int, error) {
	return importCodexRulesWithAccess(root, dstDir, src, opts, projectfs.Access{})
}

func importCodexRulesWithAccess(root, dstDir string, src config.Sources, opts importCodexOpts, access projectfs.Access) (int, error) {
	files, err := findHierarchicalMainFiles(root, "AGENTS.md", src)
	if err != nil {
		return 0, err
	}
	return importCodexRulesFrom(root, dstDir, files, src, opts, access)
}

// importCodexRulesFrom is importCodexRules over the AGENTS.md files
// already found, so the reviews import reuses the same walk.
func importCodexRulesFrom(root, dstDir string, files []hierarchicalFile, src config.Sources, opts importCodexOpts, access projectfs.Access) (int, error) {
	im := importer{files: access}
	if len(files) == 0 {
		return 0, nil
	}

	wholeFileNames := wholeFileRuleNames(root, files)
	used := map[string]int{}
	count := 0
	for _, f := range files {
		raw, err := readEntryFileWithAccess(root, f.path, access)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return count, fmt.Errorf("read %s: %w", f.path, err)
		}
		origin, err := filepath.Rel(root, f.path)
		if err != nil {
			origin = f.path
		}
		source := adapters.StripReviewSection(string(raw))
		handWritten := !header.Has(source)
		if header.Has(source) && strings.TrimSpace(header.Strip(source)) == "" {
			// A generated AGENTS.md holding only a review section.
			continue
		}
		text, ok := hierarchicalRulesText(f, source)
		if !ok {
			continue
		}
		if src.Reviews != "" && rulesTextIsWholeFile(f, source) {
			// importCodexReviews reads these into review specs.
			text, _ = splitCodexReviewSections(text)
		}
		data := []byte(text)
		if name, desc, body, ok := singleGeneratedRule(text); ok && strings.Contains(source, adapters.RulesStartMarker) {
			if err := im.writeCodexRule(dstDir, dedupSlug(used, name), desc, f.globs, body, origin, handWritten); err != nil {
				return count, err
			}
			count++
			continue
		}
		// Unless import.codex.shred asks for sections, a hand-written nested
		// AGENTS.md imports whole, so sync writes it back as it was instead
		// of one section per heading under headings of its own.
		handWrittenNested := f.globs != "" && !header.Has(source)
		if !opts.shredEnabled() || (handWrittenNested && opts.Shred == nil) {
			body := strings.TrimSpace(string(data))
			if body == "" {
				continue
			}
			name := dedupSlug(used, wholeFileNames[f.globs])
			if err := im.writeCodexRule(dstDir, name, "", f.globs, body, origin, handWritten); err != nil {
				return count, err
			}
			count++
			continue
		}
		sections := codexSectionsFrom(string(data), header.Has(source))
		if len(sections) == 0 {
			body := strings.TrimSpace(string(data))
			if body == "" {
				continue
			}
			name := dedupSlug(used, wholeFileNames[f.globs])
			if err := im.writeCodexRule(dstDir, name, "", f.globs, body, origin, handWritten); err != nil {
				return count, err
			}
			count++
			continue
		}
		if preamble := sectionsPreamble(string(data)); preamble != "" {
			name := dedupSlug(used, wholeFileNames[f.globs])
			if err := im.writeCodexRule(dstDir, name, "", f.globs, preamble, origin, handWritten); err != nil {
				return count, err
			}
			count++
		}
		for _, s := range sections {
			name := dedupSlug(used, sectionRuleName(wholeFileNames, f.globs, s.slug))
			if err := im.writeCodexRuleGlobs(dstDir, name, s.description, f.globs, s.globs, s.body, origin, handWritten); err != nil {
				return count, err
			}
			count++
		}
	}
	return count, nil
}

// firstSegment returns the first path segment of p (e.g. ".agnostic-ai"
// from ".agnostic-ai/agents"). Used to skip the source tree when scanning
// for legacy AGENTS.md files.
func firstSegment(p string) string {
	p = filepath.ToSlash(p)
	if i := strings.IndexByte(p, '/'); i >= 0 {
		return p[:i]
	}
	return p
}

type codexSection struct {
	slug, description, body string
	globs                   []string
}

// codexSectionsFrom returns one section per real ## heading. Wrapper
// headings (Conventions/Rules) are unwrapped: their ### children become
// the actual sections. A wrapper heading with no ### children in a file
// the emitter did not write is a hand-written section and stays one.
// Italic-only first paragraphs are extracted as descriptions and stripped
// from the body.
func codexSectionsFrom(s string, generated bool) []codexSection {
	_, h2 := splitH2Sections(s)
	var out []codexSection
	for _, sec := range h2 {
		if codexSkipHeadings[sec.slug] && (generated || isCodexListing(sec.body)) {
			continue
		}
		if codexUnwrapHeadings[sec.slug] {
			children := unwrapH3(sec.body)
			if len(children) > 0 || generated {
				out = append(out, children...)
				continue
			}
		}
		desc, body := extractItalicDescription(stripHeadingLine(sec.body))
		out = append(out, codexSection{slug: sec.slug, description: desc, body: body})
	}
	return out
}

var (
	codexListingSourceRE = regexp.MustCompile("^Source: `[^`]+`$")
	htmlCommentRE        = regexp.MustCompile(`(?s)<!--.*?-->`)
)

// isCodexListing reports whether a section holds only `###` entries that
// each point at a Source file, the listing WriteReference writes. Text
// before the first entry or a code fence makes it hand-written.
func isCodexListing(body string) bool {
	if strings.Contains(body, "```") || strings.Contains(body, "~~~") {
		return false
	}
	if first := h3HeadingRE.FindStringIndex(body); first == nil || strings.TrimSpace(htmlCommentRE.ReplaceAllString(body[:first[0]], "")) != "" {
		return false
	}
	children := unwrapH3(body)
	if len(children) == 0 {
		return false
	}
	for _, c := range children {
		if !codexListingSourceRE.MatchString(strings.TrimSpace(htmlCommentRE.ReplaceAllString(c.body, ""))) {
			return false
		}
	}
	return true
}

var h3HeadingRE = regexp.MustCompile(`(?m)^###[ \t]+(.+?)[ \t]*$`)

// unwrapH3 splits a wrapper's body by ### into one section per child.
func unwrapH3(body string) []codexSection {
	idx := unfencedH3HeadingIndexes(body)
	if len(idx) == 0 {
		return nil
	}
	out := make([]codexSection, 0, len(idx))
	for i, m := range idx {
		title := body[m[2]:m[3]]
		slug := slugify(title)
		if slug == "" {
			slug = fmt.Sprintf("section-%d", i+1)
		}
		bodyStart := m[1]
		bodyEnd := len(body)
		if i+1 < len(idx) {
			bodyEnd = idx[i+1][0]
		}
		secBody, shift, globs := splitSectionSource(strings.TrimSpace(body[bodyStart:bodyEnd]))
		desc, secBody := extractItalicDescription(secBody)
		out = append(out, codexSection{slug: slug, description: desc, globs: globs, body: markdown.ShiftHeadings(secBody, -shift)})
	}
	return out
}

// stripHeadingLine drops a leading "# AGENTS.md" or "# AGENTS.md (dir)"
// header sometimes left over inside section bodies (defensive).
var leadingHeadingRE = regexp.MustCompile(`(?m)\A#[ \t]+[^\n]*\n+`)

func stripHeadingLine(s string) string {
	return leadingHeadingRE.ReplaceAllString(s, "")
}

// italicLineRE matches a single-line italic on its own line: "_text_".
// Multi-line italics are intentionally not matched — they're more likely
// to be content than metadata.
var italicLineRE = regexp.MustCompile(`(?m)^_([^_\n]+?)_\s*$`)

// extractItalicDescription is aggressive: if the body's first non-blank
// paragraph is a single-line italic, treat it as the description and
// remove it from the body. Anything else is left alone.
func extractItalicDescription(body string) (string, string) {
	trimmed := strings.TrimLeft(body, "\n\t ")
	m := italicLineRE.FindStringSubmatchIndex(trimmed)
	if m == nil || m[0] != 0 {
		return "", body
	}
	desc := trimmed[m[2]:m[3]]
	rest := strings.TrimLeft(trimmed[m[1]:], "\n")
	return strings.TrimSpace(desc), rest
}

// dedupSlug returns slug, or the first free slug-2/-3/... if it has been
// used before. Every slug it returns is marked used, so a later `a-2`
// does not take the name an earlier second `a` got. Mutates used in place.
func dedupSlug(used map[string]int, slug string) string {
	n, exists := used[slug]
	if !exists {
		used[slug] = 1
		return slug
	}
	for {
		n++
		candidate := fmt.Sprintf("%s-%d", slug, n)
		if _, taken := used[candidate]; !taken {
			used[slug] = n
			used[candidate] = 1
			return candidate
		}
	}
}

// importCodexRulesFileWithAccess parses the legacy `outputs.codex.rules-file` (when
// set in `agnostic-ai.yaml`) and writes one rule spec per `### <name>`
// entry under its `## Rules` H2. The codex emitter writes rules under
// that wrapper via emit.EmitLegacyRulesFile when the field is set, so
// the importer mirrors it for byte-equal sync -> import -> sync.
//
// Returns the number of rules written. Skips silently when RulesFile is
// empty, the file is missing, or the file lacks a `## Rules` section.
func importCodexRulesFileWithAccess(root, dstDir string, opts importCodexOpts, access projectfs.Access) (int, error) {
	im := importer{files: access}
	if opts.RulesFile == "" {
		return 0, nil
	}
	path := opts.RulesFile
	if !filepath.IsAbs(path) {
		path = filepath.Join(root, path)
	}
	data, err := readEntryFileWithAccess(root, path, access)
	if errors.Is(err, fs.ErrNotExist) {
		return 0, nil
	}
	if err != nil {
		return 0, fmt.Errorf("read %s: %w", path, err)
	}
	_, sections := splitH2Sections(string(data))
	used := map[string]int{}
	count := 0
	for _, sec := range sections {
		if sec.slug != "rules" {
			continue
		}
		for _, child := range unwrapH3(sec.body) {
			name := dedupSlug(used, child.slug)
			if err := im.writeCodexRuleGlobs(dstDir, name, child.description, "", child.globs, child.body, opts.RulesFile, false); err != nil {
				return count, err
			}
			count++
		}
	}
	return count, nil
}

// writeCodexRule writes one rule read from source. A spec that already
// holds the same text is left alone. When a spec for another scope holds
// the name and source is a hand-written nested file, the rule takes its
// whole scope path as its name (`services-api`), as nested GEMINI.md
// files do. Otherwise the existing spec wins and a note names source.
func writeCodexRule(dstDir, name, description, globs, body, source string, handWritten bool) error {
	return importer{}.writeCodexRule(dstDir, name, description, globs, body, source, handWritten)
}

func (im importer) writeCodexRule(dstDir, name, description, globs, body, source string, handWritten bool) error {
	return im.writeCodexRuleGlobs(dstDir, name, description, globs, nil, body, source, handWritten)
}

// writeCodexRuleGlobs is writeCodexRule for a rule sync inlined into a
// root file with an "Applies to:" line: inlineGlobs become its globs,
// with no scope, since the rule was not read from a nested file.
func (im importer) writeCodexRuleGlobs(dstDir, name, description, globs string, inlineGlobs []string, body, source string, handWritten bool) error {
	path := filepath.Join(dstDir, name+".md")
	if importLocal.leaves(path) {
		return nil
	}

	var fm strings.Builder
	fm.WriteString("---\nname: " + name + "\n")
	if description != "" {
		fm.WriteString(textedit.YAMLFrontmatterLine("description", description))
	}
	if globs != "" {
		fm.WriteString(textedit.YAMLFrontmatterLine("globs", globs))
		if before, ok := strings.CutSuffix(globs, "/**"); ok {
			fm.WriteString(textedit.YAMLFrontmatterLine("scope", before))
		}
	} else if len(inlineGlobs) != 0 {
		fm.WriteString(textedit.YAMLInlineRuleGlobs(inlineGlobs))
	}
	fm.WriteString("---\n\n")
	fm.WriteString(strings.TrimRight(body, "\n"))
	fm.WriteString("\n")
	content := []byte(fm.String())

	if existing, err := im.readRegular(path); err == nil && len(existing) > 0 {
		if bytes.Equal(existing, content) {
			return nil
		}
		scope := strings.TrimSuffix(globs, "/**")
		meta, _, _ := markdownSpecFrontmatter(existing)
		if scopeName := slugify(scope); handWritten && globs != "" && !specCoversScope(meta, globs, scope) &&
			name == slugify(filepath.Base(filepath.FromSlash(scope))) && scopeName != name {
			return im.writeCodexRuleGlobs(dstDir, scopeName, description, globs, inlineGlobs, body, source, handWritten)
		}
		if !handWritten && im.heldAsSynced(source) {
			// Sync wrote the file from this spec and nobody edited it since,
			// so it holds nothing the spec lacks.
			return nil
		}
		importRunOutput().Summaryf("  ! skipped %s: already exists (likely from a prior import); review %s for unique content to merge by hand\n", path, filepath.ToSlash(source))
		return nil
	}

	if err := im.importWriteFile(path, content, 0o644); err != nil {
		return fmt.Errorf("write %s: %w", path, err)
	}
	return nil
}

// specCoversScope reports whether a rule spec's frontmatter already
// applies to scope, through `scope`, or `globs` or `paths` as a string or
// a list holding globs.
func specCoversScope(meta map[string]any, globs, scope string) bool {
	if meta["scope"] == scope {
		return true
	}
	for _, key := range []string{"globs", "paths"} {
		switch v := meta[key].(type) {
		case string:
			if v == globs {
				return true
			}
		case []any:
			if slices.Contains(v, any(globs)) {
				return true
			}
		}
	}
	return false
}

// heldAsSynced reports whether the project file at rel, a path from the
// working directory, still holds the bytes the last sync recorded for it.
func (im importer) heldAsSynced(rel string) bool {
	if filepath.IsAbs(rel) {
		return false
	}
	sum, ok := readStateFileWithAccess(".", im.files).OutputSums[filepath.ToSlash(filepath.Clean(rel))]
	if !ok {
		return false
	}
	data, err := im.readRegular(rel)
	return err == nil && adapters.ContentSum(string(data)) == sum
}
