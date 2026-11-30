package emit

import (
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/spec"
)

func codexGlobDirectories(cfg *config.Config, target string, r spec.Entry) ([]string, string) {
	if cfg == nil || target != "codex" && !slices.Contains(cfg.Targets, "codex") {
		return nil, ""
	}
	if opt := cfg.Outputs["codex"].NestedGlobRules; opt != nil && !*opt {
		return nil, ""
	}
	if target != "codex" && target != "cursor" &&
		(configuredScopeDocument(cfg, target) != "AGENTS.md" || EntryPointPath(cfg, target) != EntryPointPath(cfg, "codex")) {
		return nil, ""
	}
	if scope, err := spec.RuleScope(r); err != nil || scope != "" {
		return nil, ""
	}
	if always, _ := r.Meta["alwaysApply"].(bool); always {
		return nil, ""
	}
	_, globs := r.Meta["globs"]
	_, paths := r.Meta["paths"]
	if !globs && !paths {
		return nil, ""
	}
	patterns, err := scopePatterns(r, "")
	if err != nil {
		return nil, err.Error()
	}
	if len(patterns) == 0 {
		return nil, ""
	}
	dirs, err := scopeDirectories(patterns)
	if err != nil {
		return nil, err.Error()
	}
	for _, directory := range dirs {
		destination := filepath.Join(directory, "AGENTS.md")
		if cfg.IsUnmanaged(destination) {
			return nil, filepath.ToSlash(destination) + " is unmanaged"
		}
	}
	for _, reader := range append([]string{"codex", target}, cfg.Targets...) {
		if reader != "codex" && reader != "cursor" && configuredScopeDocument(cfg, reader) != "AGENTS.md" && EntryPointPath(cfg, reader) != EntryPointPath(cfg, "codex") {
			continue
		}
		o := cfg.Outputs[reader]
		if o.File != "" || HasLegacyRulesFile(cfg, reader) || o.RulesDir != "" || o.ProvenanceHeader != nil && !*o.ProvenanceHeader {
			return nil, reader + " output overrides do not support automatic nested instructions"
		}
		if InlinesRulesIntoEntryPoint(reader) && configuredScopeDocument(cfg, reader) != "AGENTS.md" {
			return nil, reader + " shares the root instructions but has no verified nested instructions"
		}
	}
	return dirs, ""
}

func reportCodexGlobFallback(n *Notes, cfg *config.Config, target string, r spec.Entry, reason string) error {
	if target != "codex" || reason == "" {
		return nil
	}
	destination := CodexRuleDestination(cfg)
	// The selector error carries its own advice; the note gives one.
	for _, sep := range []string{"; use ", ": use "} {
		if i := strings.Index(reason, sep); i >= 0 {
			reason = reason[:i]
		}
	}
	message := fmt.Sprintf("%s: codex: rule %q is always loaded from %s (%s); use whole-subtree globs such as src/api/** or set outputs.codex.nested-glob-rules: false", r.Path, r.Name, destination, reason)
	switch cfg.OnUnsupported {
	case OnUnsupportedError:
		return fmt.Errorf("%s", message)
	case OnUnsupportedSilent:
		return nil
	default:
		if !cfg.IsUnmanaged(destination) {
			n.CodexGlobFallback(message)
		}
		return nil
	}
}

// codexGlobNotesOnly keeps the Codex glob fallback notes alone.
var codexGlobNotesOnly = &Notes{discard: true, codexGlob: true}

// NoteCodexGlobFallbacks records the note for each rule in b that codex
// loads from content because its globs fit no directory. content is the
// file a run writes at CodexRuleDestination without emitting codex, and
// only rules inlined in it count. Codex's own emit records them when it
// runs. Errors are left to that emit.
func NoteCodexGlobFallbacks(b spec.Bundle, cfg *config.Config, content string) {
	var sections inlinedSections
	rules := make([]spec.Entry, 0, len(b.Rules))
	for _, r := range b.Rules {
		if !codexGlobFallbackCandidate(r) {
			continue
		}
		if sections.level3 == nil {
			sections = indexInlinedSections(content)
		}
		if sections.has(r) {
			rules = append(rules, r)
		}
	}
	if len(rules) == 0 {
		return
	}
	b.Rules = rules
	_, _, _ = PrepareScopedDocumentsInto(codexGlobNotesOnly, b, cfg, "codex", nil)
}

// codexGlobFallbackCandidate reports whether r, as codex reads it, can
// fall back to its instructions file: it has file selectors and is not
// always applied. codexGlobDirectories decides; this only skips the rest.
func codexGlobFallbackCandidate(r spec.Entry) bool {
	meta, _ := resolveMetaOrdered(r.Meta, r.MetaKeys, "codex", DiscardNotes)
	if always, _ := meta["alwaysApply"].(bool); always {
		return false
	}
	_, globs := meta["globs"]
	_, paths := meta["paths"]
	return globs || paths
}

// CodexRuleDestination is the file codex loads its unscoped rules from:
// its rules-file when set, otherwise its instructions file.
func CodexRuleDestination(cfg *config.Config) string {
	return OutputRulesFile(cfg, "codex", EntryPointPath(cfg, "codex"))
}

// inlinedSections maps each rule heading of a file that a blank line
// follows to the lines after that blank line. Every target that writes
// rules into a file codex reads writes a rule as a heading, a blank line
// and, when the rule has a source, a provenance comment:
//   - "### <name>": WriteInlineRule and WriteSection, used by the
//     instructions files' rules block and by the legacy rules-file of
//     aider, amp, antigravity, augment, codex, copilot, gemini, goose,
//     kimi, opencode, pi, qwen, vibe, warp and zed;
//   - "## <name>": claude's legacy rules-file, whose comment names the
//     rule's path.
type inlinedSections struct {
	level3, level2 map[string][]string
}

// indexInlinedSections reads content's sections in one pass.
func indexInlinedSections(content string) inlinedSections {
	s := inlinedSections{level3: map[string][]string{}, level2: map[string][]string{}}
	for start := 0; start < len(content); {
		end := strings.IndexByte(content[start:], '\n')
		if end < 0 {
			break
		}
		next := start + end + 1
		if next < len(content) && content[next] == '\n' {
			line := content[start : next-1]
			after := content[next+1:]
			if i := strings.IndexByte(after, '\n'); i >= 0 {
				after = after[:i]
			}
			if name, ok := strings.CutPrefix(line, "### "); ok {
				s.level3[name] = append(s.level3[name], after)
			} else if name, ok := strings.CutPrefix(line, "## "); ok {
				s.level2[name] = append(s.level2[name], after)
			}
		}
		start = next
	}
	return s
}

// has reports whether the file carries r: a "### " heading with, when r
// has a source, the provenance comment after it, or claude's "## "
// heading with the comment naming r's path.
func (s inlinedSections) has(r spec.Entry) bool {
	commented := func(after []string, path string) bool {
		marker := "<!-- source: " + filepath.ToSlash(path)
		return slices.ContainsFunc(after, func(line string) bool { return strings.HasPrefix(line, marker) })
	}
	if after, ok := s.level3[r.Name]; ok {
		if path := EntrySourcePath(r); path == "" || commented(after, path) {
			return true
		}
	}
	return r.Path != "" && commented(s.level2[r.Name], r.Path)
}
