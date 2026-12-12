package adapters

import (
	"errors"
	"fmt"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/chemaclass/agnostic-ai/internal/adapters/internal/emit"
	"github.com/chemaclass/agnostic-ai/internal/adapters/pi"
	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/projectfs"
	"github.com/chemaclass/agnostic-ai/internal/spec"
)

// EntryPointRules is the root-context projection of the shared scope
// contract, with each path variable expanded where every tool reading
// target's entry point resolves it to the same path.
func EntryPointRules(b spec.Bundle, target string, configs ...*config.Config) spec.Bundle {
	var cfg *config.Config
	if len(configs) > 0 {
		cfg = configs[0]
	}
	out := emit.EntryPointRules(b, target, cfg)
	vals, _ := emit.EntryPointVars(cfg, target)
	rules := make([]spec.Entry, len(out.Rules))
	for i, r := range out.Rules {
		r.Body, _ = emit.ExpandVars(r.Body, vals)
		rules[i] = r
	}
	out.Rules = rules
	return out
}

// NoteEntryPointVars notes the path variables that the rules block in
// target's entry point keeps verbatim because the tools reading that
// file do not resolve them to one path.
func NoteEntryPointVars(cfg *config.Config, b spec.Bundle, target string, notes *Notes) {
	path := emit.EntryPointPath(cfg, target)
	if cfg.IsUnmanaged(path) {
		return
	}
	vals, contested := emit.EntryPointVars(cfg, target)
	rules := emit.EntryPointRules(b, target, cfg).Rules
	bodies := make([]string, len(rules))
	for i, r := range rules {
		bodies[i] = r.Body
	}
	notes.SharedVars(path, emit.EntryPointReaders(cfg, target), spec.KindRule, bodies, vals, contested)
}

// ScopedDocuments lists the files target writes inside a scope directory,
// relative to it.
func ScopedDocuments(cfg *config.Config, target string) []string {
	return emit.ScopedDocuments(cfg, target)
}

// ValidateScopedRules preflights scope output against all configured readers.
// Unlike byte collision policy, semantic scope conflicts cannot use last-wins.
func ValidateScopedRules(cfg *config.Config, b spec.Bundle, requested []string, prior PriorLedger) error {
	return ValidateScopedRulesWithAccess(cfg, b, requested, prior, projectfs.Access{})
}

func ValidateScopedRulesWithAccess(cfg *config.Config, b spec.Bundle, requested []string, prior PriorLedger, files projectfs.Access) error {
	hasScope := false
	for _, r := range b.Reviews {
		if r.EffectiveScope() != "" {
			hasScope = true
		}
	}
	for _, r := range b.Rules {
		if _, globs := r.Meta["globs"]; globs {
			hasScope = true
		}
		if _, paths := r.Meta["paths"]; paths {
			hasScope = true
		}
		if _, exists := r.Meta["scope"]; r.Scope != "" || exists {
			hasScope = true
			break
		}
		for k := range r.Meta {
			if strings.HasPrefix(k, "x-") {
				hasScope = true
			}
		}
	}
	if !hasScope {
		return nil
	}
	set := map[string]bool{}
	for _, t := range cfg.Targets {
		set[t] = true
	}
	for _, t := range requested {
		set[t] = true
	}
	targets := make([]string, 0, len(set))
	for t := range set {
		targets = append(targets, t)
	}
	slices.Sort(targets)
	cfg = cfg.WithAdditionalTargets(targets...)
	// Validation only: sync records each requested target's notes when it
	// emits it, so a target outside the run adds none here.
	reviews := reviewSections(emit.DiscardNotes, b, cfg, requested)
	shared := map[string]emit.CapturedFile{}
	resolved := make(map[string]spec.Bundle, len(targets))
	prepared := make(map[string]spec.Bundle, len(targets))
	planned := make(map[string][]emit.CapturedFile, len(targets))
	for _, target := range targets {
		resolved[target] = expandBundleVars(b.For(target), cfg, target, emit.DiscardNotes)
		p, files, err := emit.PrepareScopedDocumentsInto(emit.DiscardNotes, resolved[target], cfg, target, reviews, nil)
		if err != nil {
			return err
		}
		prepared[target], planned[target] = p, files
	}
	replaced := map[string]bool{}
	if set["claude"] {
		for _, p := range companionPaths(cfg, prepared["claude"].Rules) {
			replaced[p] = true
		}
	}
	for _, target := range targets {
		for _, f := range planned[target] {
			// sync never writes a user-owned path, so neither content
			// conflicts nor the reader checks on shared files apply to it.
			if cfg.IsUnmanaged(f.Path) {
				continue
			}
			if prior, ok := shared[f.Path]; ok && prior.Content != f.Content {
				return fmt.Errorf("%s: incompatible target-specific scoped instructions; use identical content or separate worktrees", f.Path)
			}
			if set["pi"] {
				if note := pi.InstructionOverride(f.Path, files); note != "" {
					return errors.New(note)
				}
			}
			shared[f.Path] = f
			if err := emit.CheckScopedDestination(f.Path, f.Content, replaced); err != nil {
				return err
			}
		}
		var scoped []spec.Entry
		for _, r := range prepared[target].Rules {
			if r.EffectiveScope() != "" {
				scoped = append(scoped, r)
			}
		}
		if len(scoped) == 0 {
			continue
		}
		if target == "cursor" && set["crush"] {
			return errors.New("scoped Cursor rules conflict with crush, which reads .cursor/rules unconditionally; use separate worktrees or remove an incompatible target")
		}
		a, ok := Get(target)
		if !ok {
			continue
		}
		sess := NewPredictingSession()
		sess.SetPriorLedger(prior)
		sess.SetProjectFileAccess(files)
		// User-owned destinations drop out of the capture, so sync never
		// writes them and the ownership check below never sees them.
		sess.SetUnmanaged(cfg.Sync.Unmanaged)
		sess.StartCapture()
		if err := a.Emit(sess, spec.Bundle{Rules: scoped}, cfg, false); err != nil {
			sess.StopCapture()
			return err
		}
		for _, f := range sess.StopCapture() {
			// Every scoped artifact must remain inside the project. Existing native
			// rule files also need ownership checks before replacing hand-written text.
			if err := emit.CheckScopePath(f.Path); err != nil {
				return err
			}
			ext := filepath.Ext(f.Path)
			if ext == ".md" || ext == ".mdc" {
				if err := emit.CheckScopedDestination(f.Path, f.Content, replaced); err != nil {
					return err
				}
			}
		}
	}
	return emit.CheckScopeReaders(resolved, shared, targets, reviews, cfg)
}

// ReviewSections returns the Codex code review section per review scope
// ("" for the root). Nil unless the project, or this run, syncs codex.
func ReviewSections(b spec.Bundle, cfg *config.Config, requested ...string) map[string]string {
	return reviewSections(DiscardNotes, b, cfg, requested)
}

// reviewSections is ReviewSections recording its notes into n.
func reviewSections(n *emit.Notes, b spec.Bundle, cfg *config.Config, requested []string, routes ...func(string, ...spec.Entry)) map[string]string {
	b = codexReviews(b)
	if len(routes) > 0 && slices.Contains(requested, "codex") {
		return emit.ReviewSectionsWithDestinations(n, b, cfg, requested, routes[0])
	}
	return emit.ReviewSectionsInto(n, b, cfg, requested...)
}

// noteReviewSections records into n the notes of the review sections
// for scopes alone.
func noteReviewSections(n *emit.Notes, b spec.Bundle, cfg *config.Config, scopes []string, requested ...string) {
	emit.NoteReviewSections(n, codexReviews(b), cfg, scopes, requested...)
}

// writtenReviewScopes lists the review scopes whose AGENTS.md is among
// files, the scope documents one target writes.
func writtenReviewScopes(reviews map[string]string, files []emit.CapturedFile) []string {
	var scopes []string
	for scope := range reviews {
		if scope == "" {
			continue
		}
		doc := filepath.Join(scope, "AGENTS.md")
		if slices.ContainsFunc(files, func(f emit.CapturedFile) bool { return filepath.Clean(f.Path) == doc }) {
			scopes = append(scopes, scope)
		}
	}
	return scopes
}

// codexReviews is b as codex sees it, with references in its reviews
// expanded.
func codexReviews(b spec.Bundle) spec.Bundle {
	b = b.For("codex")
	// The sections land in AGENTS.md, which other tools read too, so
	// references take the neutral phrase rather than codex's.
	b.Reviews = slices.Clone(b.Reviews)
	for i := range b.Reviews {
		b.Reviews[i].Body, _ = emit.ExpandRefs(b.Reviews[i].Body, nil)
	}
	return b
}

// AppendReviewSection returns body with the review section appended.
func AppendReviewSection(body, section string) string { return emit.AppendReviewSection(body, section) }

// StripReviewSection removes the marked review section from body.
func StripReviewSection(body string) string { return emit.StripReviewSection(body) }

// ReviewsStartMarker and ReviewsEndMarker mirror the emit-layer sentinels
// so import can find the review section.
const (
	ReviewsStartMarker = emit.ReviewsStartMarker
	ReviewsEndMarker   = emit.ReviewsEndMarker
)

// RootReviewSection returns the review section sync appends to target's
// root entry point, or "" when that file is not the one codex reads.
// render and the playground use it to mirror sync.
func RootReviewSection(cfg *config.Config, b spec.Bundle, target string) string {
	path := EntryPointPath(cfg, target)
	if path == "" || path != EntryPointPath(cfg, "codex") ||
		LegacyRulesFileOwnsEntryPoint(cfg, "codex") || LegacyRulesFileOwnsEntryPoint(cfg, target) {
		return ""
	}
	return RootReviewSectionFor(DiscardNotes, b, cfg, target)
}

// RootReviewSectionFor returns the review section of the root AGENTS.md,
// or "" when none, noting only what the root section raises. requested
// adds the targets a partial run names.
func RootReviewSectionFor(notes *Notes, b spec.Bundle, cfg *config.Config, requested ...string) string {
	return emit.RootReviewSectionInto(notes, codexReviews(b), cfg, requested...)
}

// AgentsCompanionPaths returns the nested CLAUDE.md companions sync
// removes when targets includes claude (see emit.AgentsCompanionDirs).
func AgentsCompanionPaths(cfg *config.Config, b spec.Bundle, targets []string) ([]string, error) {
	if !slices.Contains(targets, "claude") {
		return nil, nil
	}
	prepared, _, err := emit.PrepareScopedDocumentsInto(emit.DiscardNotes, expandBundleVars(b.For("claude"), cfg, "claude", emit.DiscardNotes), cfg, "claude", nil, nil)
	if err != nil {
		return nil, err
	}
	return companionPaths(cfg, prepared.Rules), nil
}

func companionPaths(cfg *config.Config, rules []spec.Entry) []string {
	dirs := emit.AgentsCompanionDirs(cfg, rules)
	paths := make([]string, 0, len(dirs))
	for _, dir := range dirs {
		paths = append(paths, path.Join(dir, emit.AgentsCompanionFile))
	}
	return paths
}

// NoteCodexGlobFallbacks records notes for rules Codex loads from the
// run's final file at CodexRuleDestination because their globs fit no
// directory.
func NoteCodexGlobFallbacks(notes *Notes, cfg *config.Config, b spec.Bundle, content string) {
	emit.NoteCodexGlobFallbacks(notes, b.For("codex"), cfg, content)
}

// CodexRuleDestination is the file codex loads its unscoped rules from:
// its rules-file when set, otherwise its instructions file.
func CodexRuleDestination(cfg *config.Config) string { return emit.CodexRuleDestination(cfg) }
