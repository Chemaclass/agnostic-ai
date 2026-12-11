package emit

import (
	"fmt"
	"maps"
	"path"
	"path/filepath"
	"slices"
	"sort"
	"strings"

	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/spec"
)

// ScopedDocuments lists the files target writes inside a scope directory,
// relative to it: a directory-context instruction file, and for Cursor the
// Bugbot review file. Every other scoped output lives in a tool directory.
func ScopedDocuments(cfg *config.Config, target string) []string {
	var docs []string
	if doc := configuredScopeDocument(cfg, target); doc != "" {
		docs = append(docs, doc)
	}
	if target == "goose" && filepath.Base(OutputRulesFile(cfg, target, "")) == ".goosehints" {
		docs = append(docs, ".goosehints")
	}
	if target == "cursor" {
		docs = append(docs, ".cursor/"+OutputReviewFile(cfg, target, "BUGBOT.md"))
	}
	return docs
}

// PrepareScopedRules separates directory documents from adapter-native rules.
// The input has already been filtered and expanded for this target. It never
// mutates source metadata, so concurrent target emissions remain independent.
func PrepareScopedRules(b spec.Bundle, cfg *config.Config, target string) (spec.Bundle, []CapturedFile, error) {
	return PrepareScopedDocuments(b, cfg, target, nil)
}

// PrepareScopedDocuments is PrepareScopedRules that also writes each
// scope's review section, from ReviewSectionsInto, into that scope's
// AGENTS.md, creating the file when no rule lands there.
func PrepareScopedDocuments(b spec.Bundle, cfg *config.Config, target string, reviews map[string]string) (spec.Bundle, []CapturedFile, error) {
	return PrepareScopedDocumentsInto(nil, b, cfg, target, reviews, nil)
}

// PrepareScopedDocumentsInto is PrepareScopedDocuments recording its
// notes into n and reporting rule destinations when requested.
func PrepareScopedDocumentsInto(n *Notes, b spec.Bundle, cfg *config.Config, target string, reviews map[string]string, skipped func(spec.Entry), routes ...func(string, ...spec.Entry)) (spec.Bundle, []CapturedFile, error) {
	return prepareScopedDocuments(n, DiscardNotes, b, cfg, target, reviews, skipped, routes...)
}

func prepareScopedDocuments(n, codexGlobNotes *Notes, b spec.Bundle, cfg *config.Config, target string, reviews map[string]string, skipped func(spec.Entry), routes ...func(string, ...spec.Entry)) (spec.Bundle, []CapturedFile, error) {
	out := b
	plan, err := collectScopedRules(n, codexGlobNotes, b.Rules, cfg, target, skipped)
	out.Rules = plan.rules
	if err != nil {
		return out, nil, err
	}
	if target == "codebuddy" {
		if err := checkCodebuddyInstructionConflicts(out.Rules, plan.grouped); err != nil {
			return out, nil, err
		}
	}
	vals := VarsFor(cfg, target)
	forms := ReferenceFormsFor(target)
	for i := range out.Rules {
		out.Rules[i].Body, _ = ExpandVars(out.Rules[i].Body, vals)
		out.Rules[i].Body, _ = ExpandRefs(out.Rules[i].Body, forms)
	}
	noteSharedDocumentRefs(n, cfg, target, vals[VarRulesDir], forms, plan.grouped)
	sections, err := scopedReviewSections(cfg, target, reviews, plan.grouped)
	if err != nil {
		return out, nil, err
	}
	return out, renderScopedDocuments(n, b, cfg, target, plan.grouped, sections, routes), nil
}

type scopedRulePlan struct {
	rules   []spec.Entry
	grouped map[string][]spec.Entry
}

func collectScopedRules(n, codexGlobNotes *Notes, rules []spec.Entry, cfg *config.Config, target string, skipped func(spec.Entry)) (scopedRulePlan, error) {
	plan := scopedRulePlan{grouped: map[string][]spec.Entry{}}
	for _, r := range rules {
		original := r
		r.Meta, r.MetaKeys = resolveMetaOrdered(r.Meta, r.MetaKeys, target, n)
		scope, err := spec.RuleScope(r)
		if err != nil {
			return plan, err
		}
		if target == "codebuddy" {
			if _, marked := r.Meta["instruction-file"]; marked {
				plan.rules = append(plan.rules, original)
				continue
			}
			if scope != "" && (r.Meta["enabled"] != nil || r.Meta["alwaysApply"] != nil || r.Meta["paths"] != nil) {
				if _, paths := original.Meta["paths"]; paths || original.Meta["globs"] != nil {
					patterns, err := targetScopePatterns(r, scope, target)
					if err != nil || len(patterns) != 1 || patterns[0] != scope+"/**" {
						return plan, fmt.Errorf("%s: codebuddy: scoped native activation cannot combine portable file selectors; use x-codebuddy.paths for native filters", r.Path)
					}
				}
				original.Meta = maps.Clone(original.Meta)
				native, _ := original.Meta["x-codebuddy"].(map[string]any)
				native = maps.Clone(native)
				if native == nil {
					native = map[string]any{}
				}
				native["instruction-file"] = "CODEBUDDY.md"
				original.Meta["x-codebuddy"] = native
				plan.rules = append(plan.rules, original)
				continue
			}
		}

		nativeTargets := original.NativeRuleTargets()
		if slices.Contains(nativeTargets, target) {
			if scope != "" {
				if err := CheckScopePath(scope); err != nil {
					return plan, fmt.Errorf("%s: %w", r.Path, err)
				}
			}
			plan.rules = append(plan.rules, original)
			continue
		}
		_, portableGlobs := original.Meta["globs"]
		_, portablePaths := original.Meta["paths"]
		if len(nativeTargets) > 0 && !portableGlobs && !portablePaths {
			if err := unsupportedScope(n, cfg, skipped, target, r, "target-native selectors for "+strings.Join(nativeTargets, ", ")+" have no portable selector for "+target); err != nil {
				return plan, err
			}
			continue
		}
		if target == "grok" {
			rules, err := grokScopedRules(n, cfg, skipped, r, original, scope)
			if err != nil {
				return plan, err
			}
			plan.rules = append(plan.rules, rules...)
			continue
		}
		if scope == "" {
			directories, reason := codexGlobDirectories(cfg, target, r)
			if err := reportCodexGlobFallback(codexGlobNotes, cfg, target, r, reason); err != nil {
				return plan, err
			}
			if len(directories) > 0 {
				for _, directory := range directories {
					if err := CheckScopePath(directory); err != nil {
						return plan, fmt.Errorf("%s: %w", r.Path, err)
					}
					p := filepath.Join(directory, "AGENTS.md")
					plan.grouped[p] = append(plan.grouped[p], r)
				}
				continue
			}
			plan.rules = append(plan.rules, original)
			continue
		}
		if err := plan.routeScopedRule(n, cfg, target, skipped, r, original, scope); err != nil {
			return plan, err
		}
	}
	return plan, nil
}

func (p *scopedRulePlan) routeScopedRule(n *Notes, cfg *config.Config, target string, skipped func(spec.Entry), r, original spec.Entry, scope string) error {
	r.Scope = scope
	if r.Meta == nil {
		r.Meta = make(map[string]any)
	}
	if o := cfg.Outputs[target]; o.ProvenanceHeader != nil && !*o.ProvenanceHeader {
		return fmt.Errorf("%s: %s: scoped rules require provenance-header for safe ownership", r.Path, target)
	}
	if err := CheckScopePath(scope); err != nil {
		return fmt.Errorf("%s: %w", r.Path, err)
	}
	// Cline's empty paths list disables activation and cannot widen scope.
	if target == "cline" && emptySelectorList(r.Meta["paths"]) {
		p.rules = append(p.rules, original)
		return nil
	}
	if target == "continue" && emptySelectorList(r.Meta["globs"]) {
		return unsupportedScope(n, cfg, skipped, target, r, "empty native globs cannot safely express a directory scope")
	}
	doc := configuredScopeDocument(cfg, target)
	if doc == "" && !ScopeCapabilitiesFor(target).Filters {
		return unsupportedScope(n, cfg, skipped, target, r, "no verified native directory or file-scoped instructions")
	}
	patterns, err := targetScopePatterns(r, scope, target)
	if err != nil {
		return unsupportedScope(n, cfg, skipped, target, r, err.Error())
	}
	if HasLegacyRulesFile(cfg, target) {
		if target == "goose" && filepath.Base(OutputRulesFile(cfg, target, "")) == ".goosehints" {
			doc = ".goosehints"
		} else {
			return fmt.Errorf("%s: %s: scoped rules cannot use outputs.%s.rules-file; remove the legacy override", r.Path, target, target)
		}
	}
	// Cursor reads shared nested AGENTS.md natively. Prefer that shared copy
	// when its configured peers already require one for this same directory.
	if _, err := scopeDirectories(patterns); target == "cursor" && err == nil {
		for _, peer := range cfg.Targets {
			if configuredScopeDocument(cfg, peer) == "AGENTS.md" && r.EmitsTo(peer) {
				doc = "AGENTS.md"
				break
			}
		}
	}
	if doc != "" {
		directories, err := scopeDirectories(patterns)
		if err != nil {
			return unsupportedScope(n, cfg, skipped, target, r, err.Error())
		}
		// Qwen's rules-dir holds only its path rules, never <scope>/QWEN.md.
		if o := cfg.Outputs[target]; o.File != "" || o.RulesDir != "" && target != "qwen" {
			return fmt.Errorf("%s: %s: remove file/rules-dir overrides to use native scoped %s", r.Path, target, doc)
		}
		for _, directory := range directories {
			if err := CheckScopePath(directory); err != nil {
				return fmt.Errorf("%s: %w", r.Path, err)
			}
			path := filepath.Join(directory, doc)
			p.grouped[path] = append(p.grouped[path], r)
		}
		return nil
	}
	p.rules = append(p.rules, withScopeSelectors(r, original, target, patterns))
	return nil
}

func renderScopedDocuments(n *Notes, b spec.Bundle, cfg *config.Config, target string, grouped map[string][]spec.Entry, sections map[string]string, routes []func(string, ...spec.Entry)) []CapturedFile {
	paths := make([]string, 0, len(grouped)+len(sections))
	for p := range grouped {
		paths = append(paths, p)
	}
	for p := range sections {
		if _, ok := grouped[p]; !ok {
			paths = append(paths, p)
		}
	}
	slices.Sort(paths)
	trackDestinations := len(routes) > 0 && cfg != nil && len(cfg.Sync.Unmanaged) > 0
	if trackDestinations && InlinesRulesIntoEntryPoint(target) && !HasLegacyRulesFile(cfg, target) {
		path := EntryPointPath(cfg, target)
		if path != "" && path != AgnosticEntryPointPath {
			routes[0](path, EntryPointRules(b, target, cfg).Rules...)
		}
	}
	files := make([]CapturedFile, 0, len(paths))
	for _, p := range paths {
		if trackDestinations {
			routes[0](p, grouped[p]...)
		}
		noteScopedDocumentVars(n, cfg, target, p, grouped[p])
		files = append(files, CapturedFile{Path: p, Content: scopedDocument(cfg, target, p, grouped[p], sections[p])})
	}
	return files
}

// grokScopedRules returns the rules Grok receives for r: the original when it
// selects no files, otherwise one copy per directory its selectors name. A
// selector Grok cannot place in a directory is reported as unsupported.
func grokScopedRules(n *Notes, cfg *config.Config, skipped func(spec.Entry), r, original spec.Entry, scope string) ([]spec.Entry, error) {
	patterns, err := scopePatterns(r, scope)
	if err != nil {
		return nil, fmt.Errorf("%s: grok scope: %w", r.Path, err)
	}
	if len(patterns) == 0 {
		return []spec.Entry{original}, nil
	}
	directories, err := scopeDirectories(patterns)
	if err != nil {
		return nil, unsupportedScope(n, cfg, skipped, "grok", r, err.Error())
	}
	rules := make([]spec.Entry, 0, len(directories))
	for _, directory := range directories {
		copy := original
		copy.Meta = maps.Clone(original.Meta)
		delete(copy.Meta, "globs")
		delete(copy.Meta, "paths")
		copy.Scope = directory
		rules = append(rules, copy)
	}
	return rules, nil
}

// withScopeSelectors rewrites r's activation metadata so target's native
// rule file applies it to patterns alone. original supplies the target's own
// x-<target> keys, which survive except for competing selectors.
func withScopeSelectors(r, original spec.Entry, target string, patterns []string) spec.Entry {
	// "trigger" stays out of this exclusion: unlike the file-matching
	// keys below, it is an activation-mode override
	// (antigravity's x-antigravity.trigger, honored first in
	// ruleTrigger before any glob/alwaysApply check runs) rather
	// than a competing selector, so keeping it does not reopen the
	// portable scope contract those keys guard. Qoder's own
	// ruleMarkdown strips a scoped entry's "trigger" independently
	// at render time, so this is not qoder's only guard (#1114
	// review: a scoped antigravity `manual` rule otherwise lost
	// its override here and re-derived as `glob` from the scope's
	// own forced globs on the very next sync).
	custom, _ := CustomTargetMeta(original.Meta, target, "scope", "paths", "globs", "alwaysApply", "applyTo", "fileMatchPattern", "inclusion", "glob", "regex")
	if len(custom) > 0 {
		r.Meta["x-"+target] = custom
	}
	r.Meta["paths"] = patterns
	nativeGlobs := r.Meta["globs"]
	r.Meta["globs"] = strings.Join(patterns, ",")
	if ScopeCapabilitiesFor(target).ListSelectors && target != "continue" {
		r.Meta["globs"] = patterns
	}
	r.Meta["alwaysApply"] = false
	// Native activation keys must not override the portable scope contract.
	for _, k := range []string{"applyTo", "fileMatchPattern", "inclusion", "trigger", "glob", "regex"} {
		delete(r.Meta, k)
	}
	if target == "continue" {
		delete(r.Meta, "alwaysApply")
		switch nativeGlobs.(type) {
		case []string, []any:
			r.Meta["globs"] = patterns
		default:
			if len(patterns) > 1 {
				r.Meta["globs"] = patterns
			}
		}
	}
	for _, k := range []string{"paths", "globs", "alwaysApply"} {
		if _, ok := r.Meta[k]; ok && !slices.Contains(r.MetaKeys, k) {
			r.MetaKeys = append(r.MetaKeys, k)
		}
	}
	return r
}

// checkCodebuddyInstructionConflicts rejects a natively activated rule whose
// scope already holds a plain scoped CODEBUDDY.md.
func checkCodebuddyInstructionConflicts(rules []spec.Entry, grouped map[string][]spec.Entry) error {
	for _, r := range rules {
		if ResolveMeta(r.Meta, "codebuddy")["instruction-file"] == nil {
			continue
		}
		scope, err := spec.RuleScope(r)
		if err != nil {
			return err
		}
		if path := filepath.Join(scope, "CODEBUDDY.md"); scope != "" && len(grouped[path]) > 0 {
			return fmt.Errorf("%s: codebuddy: native activation conflicts with plain scoped instructions in %s; keep one instruction policy for this file", r.Path, path)
		}
	}
	return nil
}

// scopedReviewSections keys the scoped review sections by the AGENTS.md
// path target writes them to. A target writes a review-only AGENTS.md
// when that file is its own scope document; a target that writes a
// shared AGENTS.md only for its rules, such as cursor, adds the section
// to those files alone.
func scopedReviewSections(cfg *config.Config, target string, reviews map[string]string, grouped map[string][]spec.Entry) (map[string]string, error) {
	owns := ScopeCapabilitiesFor(target).Document == "AGENTS.md" && !HasLegacyRulesFile(cfg, target)
	out := map[string]string{}
	for scope, section := range reviews {
		if scope == "" {
			continue
		}
		path := filepath.Join(scope, "AGENTS.md")
		if _, ok := grouped[path]; !ok && !owns {
			continue
		}
		if o := cfg.Outputs[target]; o.ProvenanceHeader != nil && !*o.ProvenanceHeader {
			return nil, fmt.Errorf("%s: %s: scoped review sections require provenance-header for safe ownership", path, target)
		}
		if err := CheckScopePath(scope); err != nil {
			return nil, fmt.Errorf("%s: %w", path, err)
		}
		out[path] = section
	}
	return out, nil
}

func emptySelectorList(value any) bool {
	switch list := value.(type) {
	case []string:
		return len(list) == 0
	case []any:
		return len(list) == 0
	default:
		return false
	}
}

func unsupportedScope(n *Notes, cfg *config.Config, skipped func(spec.Entry), target string, r spec.Entry, reason string) error {
	if skipped != nil {
		skipped(r)
	}
	message := fmt.Sprintf("%s: %s: scoped rule %q skipped (%s); use a supported target or simplify its selectors", r.Path, target, r.Name, reason)
	switch cfg.OnUnsupported {
	case OnUnsupportedError:
		return fmt.Errorf("%s", message)
	case OnUnsupportedSilent:
		return nil
	default:
		n.CoverageGap(target, spec.KindRule, 1, message)
		return nil
	}
}

// A scope adds its whole directory to the selector union.
func scopePatterns(r spec.Entry, scope string) ([]string, error) {
	var result []string
	if scope != "" {
		result = append(result, scope+"/**")
	}
	for _, key := range []string{"regex", "applyTo", "fileMatchPattern", "glob"} {
		if _, exists := r.Meta[key]; exists {
			return nil, fmt.Errorf("use portable paths or globs instead of %s with scope", key)
		}
	}
	for _, key := range []string{"paths", "globs"} {
		raw, exists := r.Meta[key]
		if !exists {
			continue
		}
		var patterns []string
		switch v := raw.(type) {
		case string:
			patterns = spec.GlobList(v)
		case []string:
			patterns = v
		case []any:
			for _, x := range v {
				p, ok := x.(string)
				if !ok {
					return nil, fmt.Errorf("%s must contain strings", key)
				}
				patterns = append(patterns, p)
			}
		default:
			return nil, fmt.Errorf("%s must be a string or string list", key)
		}
		if len(patterns) == 0 {
			continue
		}
		for _, p := range patterns {
			p = strings.TrimSpace(p)
			if p == "" {
				continue
			}
			if strings.HasPrefix(p, "/") || strings.HasPrefix(p, "!") || strings.ContainsAny(p, "\\:\r\n\x00") {
				return nil, fmt.Errorf("cannot combine %s %q with scope: use positive project-relative patterns", key, p)
			}
			if slices.Contains(strings.Split(p, "/"), "..") {
				return nil, fmt.Errorf("cannot combine %s %q with scope: parent traversal is not allowed", key, p)
			}
			p = path.Clean(p)
			if p == "**/*" {
				p = "**"
			}
			if strings.HasSuffix(p, "/**/*") {
				p = strings.TrimSuffix(p, "/*")
			}
			result = append(result, p)
		}
	}
	slices.Sort(result)
	unique := make([]string, 0, len(result))
	for _, p := range result {
		if len(unique) > 0 && unique[len(unique)-1] == p {
			continue
		}
		covered := false
		for _, other := range result {
			if other == p {
				continue
			}
			if selectorCovers(other, p) {
				covered = true
				break
			}
		}
		if !covered {
			unique = append(unique, p)
		}
	}
	return unique, nil
}

func targetScopePatterns(r spec.Entry, scope, target string) ([]string, error) {
	patterns, err := scopePatterns(r, scope)
	if err != nil {
		return nil, err
	}
	caps := ScopeCapabilitiesFor(target)
	if caps.Document != "" {
		if _, err := scopeDirectories(patterns); err != nil {
			return nil, err
		}
	} else if !caps.ListSelectors {
		for _, pattern := range patterns {
			if len(spec.GlobList(pattern)) != 1 {
				return nil, fmt.Errorf("native comma-separated selectors cannot preserve literal comma in %q; use brace patterns or a list-native target", pattern)
			}
		}
	}
	return patterns, nil
}

func selectorCovers(pattern, other string) bool {
	if pattern == "**" {
		return true
	}
	if !strings.HasSuffix(pattern, "/**") {
		return false
	}
	directory := strings.TrimSuffix(pattern, "/**")
	return !strings.ContainsAny(directory, "*?[]{}!,()") && strings.HasPrefix(other, directory+"/")
}

func scopeDirectories(patterns []string) ([]string, error) {
	directories := make([]string, 0, len(patterns))
	for _, pattern := range patterns {
		if !strings.HasSuffix(pattern, "/**") || strings.ContainsAny(strings.TrimSuffix(pattern, "/**"), "*?[]{}!,()") {
			return nil, fmt.Errorf("native directory instructions cannot preserve selector %q; use a complete directory pattern such as tests/a/**", pattern)
		}
		directory, err := spec.NormalizeScope(strings.TrimSuffix(pattern, "/**"))
		if err != nil || directory == "" {
			return nil, fmt.Errorf("native directory instructions cannot preserve selector %q: use a project subdirectory", pattern)
		}
		directories = append(directories, directory)
	}
	return directories, nil
}

// scopedDocument renders one scoped AGENTS.md: the rules block, then the
// review section. Either may be empty. A directory with one rule gets
// that rule's text as written, inside the sentinel markers: the file is
// the rule, so a "## Rules" and a "### <name>" heading would only add
// words to a hand-written file that import brought in whole.
func scopedDocument(cfg *config.Config, target, path string, rules []spec.Entry, reviewSection string) string {
	// A scope document can have other readers, so no single tool's
	// invocation phrase fits it, and a path variable expands only where
	// they all agree.
	vals, _ := SharedVars(cfg, ScopeDocumentReaders(cfg, target, scopeDocumentName(target, path)))
	rules = slices.Clone(rules)
	for i := range rules {
		rules[i].Body, _ = ExpandVars(rules[i].Body, vals)
		rules[i].Body, _ = ExpandRefs(rules[i].Body, nil)
	}
	sort.SliceStable(rules, func(i, j int) bool { return rules[i].Name < rules[j].Name })
	content := ""
	switch len(rules) {
	case 0:
	case 1:
		content = RulesStartMarker + "\n\n" + SourceComment(rules[0].Path)
		if d := rules[0].Description(); d != "" {
			content += "_" + d + "_\n\n"
		}
		content += rules[0].Body + "\n\n" + RulesEndMarker + "\n"
	default:
		var body strings.Builder
		for _, r := range rules {
			WriteSection(&body, r.Name, r)
		}
		content = wrapRulesBlock(body.String())
	}
	if reviewSection != "" {
		if content != "" {
			content += "\n"
		}
		content += reviewSection
	}
	return WithHeader(content, FormatMarkdown)
}

// EntryPointRules uses the same scope and target resolution as native emission.
func EntryPointRules(b spec.Bundle, target string, configs ...*config.Config) spec.Bundle {
	var cfg *config.Config
	if len(configs) > 0 {
		cfg = configs[0]
	}
	b = b.For(target)
	pathRuleEntryPoint := PathRuleEntryPointFor(target)
	rules := make([]spec.Entry, 0, len(b.Rules))
	for _, r := range b.Rules {
		nativeTargets := r.NativeRuleTargets()
		_, portableGlobs := r.Meta["globs"]
		_, portablePaths := r.Meta["paths"]
		if len(nativeTargets) > 0 && !slices.Contains(nativeTargets, target) && !portableGlobs && !portablePaths {
			continue
		}
		resolved := r
		resolved.Meta = DiscardNotes.ResolveMeta(r.Meta, target)
		if target == "codebuddy" {
			m := resolved.Meta
			if m["instruction-file"] != nil || m["enabled"] == false || m["alwaysApply"] == false || m["paths"] != nil || m["globs"] != nil {
				continue
			}
		}
		if PathRulePatterns(cfg, target, pathRuleEntryPoint, r) != nil {
			continue
		}
		scope, err := spec.RuleScope(resolved)
		if err == nil && scope == "" {
			if directories, _ := codexGlobDirectories(cfg, target, resolved); len(directories) > 0 {
				continue
			}
			// Several tools read one entry point, so no single tool's
			// invocation phrase fits there.
			r.Body, _ = ExpandRefs(r.Body, nil)
			rules = append(rules, r)
		}
	}
	b.Rules = rules
	return b
}

// CheckScopeReaders validates known cross-tool instruction discovery collisions.
// It considers configured readers even during a partial sync.
// reviews are the ReviewSectionsInto sections every AGENTS.md reader writes.
func CheckScopeReaders(bundles map[string]spec.Bundle, files map[string]CapturedFile, targets []string, reviews map[string]string, configs ...*config.Config) error {
	var cfg *config.Config
	if len(configs) > 0 {
		cfg = configs[0]
	}
	paths := slices.Sorted(maps.Keys(files))
	for _, path := range paths {
		file := files[path]
		if filepath.Base(path) == "AGENTS.md" && filepath.Base(filepath.Dir(path)) != ".kimi-code" {
			if _, exists := files[filepath.Join(filepath.Dir(path), ".goosehints")]; exists {
				return fmt.Errorf("%s: shared AGENTS.md and .goosehints would duplicate scoped context; remove the legacy Goose rules-file override", path)
			}
			scope := filepath.ToSlash(filepath.Dir(path))
			for _, target := range targets {
				if target == "kiro" {
					return fmt.Errorf("%s: scoped AGENTS.md conflicts with kiro, which includes nested AGENTS.md globally; use separate worktrees or remove an incompatible target", path)
				}
				if !readsScopeDocument(cfg, target, "AGENTS.md") {
					continue
				}
				expected, err := expectedScopeRules(cfg, bundles[target].Rules, target, path, scope)
				if err != nil {
					return err
				}
				section := reviews[scope]
				if len(expected) == 0 && section == "" || scopedDocument(cfg, target, path, expected, section) != file.Content {
					return fmt.Errorf("%s: shared instructions differ for %s; use the same target conditions and bodies or separate worktrees", path, target)
				}
			}
		}
	}
	return nil
}

// expectedScopeRules lists the rules target expects in the shared document
// at path, which sits in the directory scope.
func expectedScopeRules(cfg *config.Config, rules []spec.Entry, target, path, scope string) ([]spec.Entry, error) {
	var expected []spec.Entry
	for _, r := range rules {
		if slices.Contains(r.NativeRuleTargets(), target) {
			continue
		}
		r.Meta = DiscardNotes.ResolveMeta(r.Meta, target)
		s, err := spec.RuleScope(r)
		if err != nil {
			return nil, err
		}
		if s == "" {
			projection := target
			if ScopeCapabilitiesFor(target).Document != "AGENTS.md" {
				projection = "codex"
			}
			if directories, _ := codexGlobDirectories(cfg, projection, r); slices.Contains(directories, scope) {
				expected = append(expected, r)
			}
			continue
		}
		patterns, err := targetScopePatterns(r, s, target)
		if err != nil {
			continue
		}
		applies := s == scope
		for _, pattern := range patterns {
			applies = applies || pattern == "**" || strings.HasPrefix(pattern, scope+"/")
		}
		if !applies {
			continue
		}
		directories, err := scopeDirectories(patterns)
		if err != nil {
			return nil, fmt.Errorf("%s: shared instructions cannot preserve %s's file filters; use compatible selectors or separate worktrees", path, target)
		}
		if slices.Contains(directories, scope) {
			expected = append(expected, r)
		}
	}
	return expected, nil
}

// noteSharedDocumentRefs notes the rules whose references take the
// neutral phrase because they land in a scope document, for a target
// that otherwise renders its own form. A target with no forms is noted
// where its bundle is expanded.
func noteSharedDocumentRefs(n *Notes, cfg *config.Config, target, rulesDir string, forms map[string]string, grouped map[string][]spec.Entry) {
	if len(forms) == 0 || rulesDir == "" {
		return
	}
	counts := map[string]int{}
	seen := map[string]bool{}
	for path, rules := range grouped {
		if cfg.IsUnmanaged(path) {
			continue
		}
		for _, r := range rules {
			if seen[r.Name] {
				continue
			}
			seen[r.Name] = true
			keywords := map[string]bool{}
			for _, m := range RefPattern.FindAllStringSubmatch(r.Body, -1) {
				if forms[m[1]] != "" {
					keywords[m[1]] = true
				}
			}
			for k := range keywords {
				counts[k]++
			}
		}
	}
	for keyword, count := range counts {
		n.FieldNoOp(target, spec.KindRule, "{{$"+keyword+":<name>}}", count, SharedRefReason)
	}
}

// noteScopedDocumentVars notes the path variables the scope document at
// path keeps verbatim in rules, because its readers disagree on them.
func noteScopedDocumentVars(n *Notes, cfg *config.Config, target, path string, rules []spec.Entry) {
	if cfg.IsUnmanaged(path) {
		return
	}
	readers := ScopeDocumentReaders(cfg, target, scopeDocumentName(target, path))
	vals, contested := SharedVars(cfg, readers)
	bodies := make([]string, len(rules))
	for i, r := range rules {
		bodies[i] = r.Body
	}
	n.SharedVars(path, readers, spec.KindRule, bodies, vals, contested)
}

// SharedRefReason explains a reference that renders the neutral phrase.
const SharedRefReason = "the reference renders as a plain phrase: the target documents no invocation form, or reads the spec from a file other tools share"

func scopeDocumentName(target, path string) string {
	if target == "kimi" && filepath.Base(filepath.Dir(path)) == ".kimi-code" {
		return ".kimi-code/AGENTS.md"
	}
	return filepath.Base(path)
}

func configuredScopeDocument(cfg *config.Config, target string) string {
	if target == "kimi" && filepath.Clean(EntryPointPath(cfg, target)) == "AGENTS.md" {
		return "AGENTS.md"
	}
	return ScopeCapabilitiesFor(target).Document
}

func readsScopeDocument(cfg *config.Config, target, doc string) bool {
	return configuredScopeDocument(cfg, target) == doc ||
		doc == "AGENTS.md" && ScopeCapabilitiesFor(target).ReadsAgentsMD
}
