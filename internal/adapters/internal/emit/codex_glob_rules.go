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
			n.TargetText("codex", spec.KindRule, 1, message)
		}
		return nil
	}
}

// codexGlobNotesOnly keeps the Codex glob fallback notes alone.
var codexGlobNotesOnly = &Notes{discard: true, targetText: true}

// NoteCodexGlobFallbacks records the note for each rule in b that codex
// loads from content because its globs fit no directory. content is the
// file a run writes at CodexRuleDestination without emitting codex, and
// only rules inlined in it count. Codex's own emit records them when it
// runs. Errors are left to that emit.
func NoteCodexGlobFallbacks(b spec.Bundle, cfg *config.Config, content string) {
	b.Rules = slices.DeleteFunc(slices.Clone(b.Rules), func(r spec.Entry) bool { return !inlinesRule(content, r) })
	if len(b.Rules) == 0 {
		return
	}
	_, _, _ = PrepareScopedDocumentsInto(codexGlobNotesOnly, b, cfg, "codex", nil)
}

// CodexRuleDestination is the file codex loads its unscoped rules from:
// its rules-file when set, otherwise its instructions file.
func CodexRuleDestination(cfg *config.Config) string {
	return OutputRulesFile(cfg, "codex", EntryPointPath(cfg, "codex"))
}

// inlinesRule reports whether content carries r as WriteInlineRule writes
// it, in an instructions file's rules block or a merged rules-file: its
// heading and, when r has a source, the provenance comment after it.
func inlinesRule(content string, r spec.Entry) bool {
	section := "\n### " + r.Name + "\n\n"
	if path := EntrySourcePath(r); path != "" {
		section += "<!-- source: " + filepath.ToSlash(path)
	}
	return strings.Contains("\n"+content, section)
}
